package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/open-vkvm/open-vkvm/internal/session"
)

type trackedCommand struct {
	cmd         *exec.Cmd
	secretPath  string
	intentional bool
}

type QEMURunner struct {
	QEMUPath string
	mu       sync.Mutex
	commands map[string]*trackedCommand
	events   chan session.ExitEvent
}

func NewQEMURunner(qemuPath string) *QEMURunner {
	if qemuPath == "" {
		qemuPath = "qemu-system-x86_64"
	}
	return &QEMURunner{
		QEMUPath: qemuPath,
		commands: map[string]*trackedCommand{},
		events:   make(chan session.ExitEvent, 64),
	}
}

func (r *QEMURunner) Start(ctx context.Context, spec session.Spec) (session.RunHandle, error) {
	secretPath, err := writeVNCSecret(spec)
	if err != nil {
		return session.RunHandle{}, err
	}
	args, err := BuildQEMUArgs(spec, secretPath)
	if err != nil {
		_ = os.Remove(secretPath)
		return session.RunHandle{}, err
	}

	logFile, err := openLog(spec.LogPath)
	if err != nil {
		_ = os.Remove(secretPath)
		return session.RunHandle{}, err
	}

	cmd := exec.CommandContext(ctx, r.QEMUPath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		_ = os.Remove(secretPath)
		return session.RunHandle{}, err
	}

	tracked := &trackedCommand{cmd: cmd, secretPath: secretPath}
	r.mu.Lock()
	r.commands[spec.ID] = tracked
	r.mu.Unlock()

	go func() {
		waitErr := cmd.Wait()
		if logFile != nil {
			_ = logFile.Close()
		}
		_ = os.Remove(secretPath)
		r.mu.Lock()
		intentional := tracked.intentional
		if r.commands[spec.ID] == tracked {
			delete(r.commands, spec.ID)
		}
		r.mu.Unlock()
		if !intentional {
			r.reportExit(session.ExitEvent{SessionID: spec.ID, PID: cmd.Process.Pid, Err: waitErr})
		}
	}()

	return session.RunHandle{SessionID: spec.ID, PID: cmd.Process.Pid}, nil
}

func (r *QEMURunner) Events() <-chan session.ExitEvent {
	return r.events
}

func (r *QEMURunner) Stop(ctx context.Context, id string) error {
	return r.StopSession(ctx, session.Metadata{ID: id})
}

func (r *QEMURunner) StopSession(_ context.Context, meta session.Metadata) error {
	r.mu.Lock()
	tracked := r.commands[meta.ID]
	if tracked != nil {
		tracked.intentional = true
		delete(r.commands, meta.ID)
	}
	r.mu.Unlock()

	if tracked != nil && tracked.cmd != nil && tracked.cmd.Process != nil {
		return killProcessTree(tracked.cmd.Process.Pid)
	}
	if meta.PID == 0 {
		return nil
	}
	return r.stopPersistedPID(meta)
}

func BuildQEMUArgs(spec session.Spec, secretPath string) ([]string, error) {
	if spec.RescueImage == "" {
		return nil, fmt.Errorf("rescue image is required")
	}
	if spec.VNC.Password == "" {
		return nil, fmt.Errorf("vnc password is required")
	}
	if secretPath == "" {
		return nil, fmt.Errorf("vnc secret path is required")
	}

	display := spec.VNC.Port - 5900
	if display < 0 {
		return nil, fmt.Errorf("vnc port %d is below 5900", spec.VNC.Port)
	}

	serialTarget := "stdio"
	if spec.LogPath != "" {
		serialTarget = "file:" + spec.LogPath
	}

	args := []string{
		"-machine", "accel=kvm:tcg",
		"-enable-kvm",
		"-m", "1024",
		"-name", spec.ID,
		"-boot", "d",
		"-cdrom", spec.RescueImage,
		"-object", "secret,id=vnc0,file=" + secretPath,
		"-vnc", spec.VNC.Host + ":" + strconv.Itoa(display) + ",password-secret=vnc0",
		"-monitor", "none",
		"-serial", serialTarget,
		"-netdev", "user,id=net0,restrict=on",
		"-device", "virtio-net-pci,netdev=net0",
	}

	for i, disk := range spec.Disks {
		opts := fmt.Sprintf("file=%s,if=none,id=drive%d,format=raw", disk.Path, i)
		if disk.Mode == session.DiskReadOnly {
			opts += ",readonly=on"
		}
		args = append(args, "-drive", opts, "-device", fmt.Sprintf("virtio-blk-pci,drive=drive%d", i))
	}

	return args, nil
}

func (r *QEMURunner) stopPersistedPID(meta session.Metadata) error {
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(meta.PID), "cmdline"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !CmdlineMatchesSession(r.QEMUPath, cmdline, meta.ID) {
		return fmt.Errorf("refusing to stop pid %d: cmdline does not match qemu session %s", meta.PID, meta.ID)
	}
	return killProcessTree(meta.PID)
}

func CmdlineMatchesSession(qemuPath string, cmdline []byte, sessionID string) bool {
	qemuBase := filepath.Base(qemuPath)
	if qemuBase == "" || sessionID == "" {
		return false
	}
	args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	hasQEMU := false
	hasSession := false
	for _, arg := range args {
		if filepath.Base(arg) == qemuBase {
			hasQEMU = true
		}
		if strings.Contains(arg, sessionID) {
			hasSession = true
		}
	}
	return hasQEMU && hasSession
}

func killProcessTree(pid int) error {
	if pid <= 0 {
		return nil
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err == nil {
		return nil
	}
	if killErr := syscall.Kill(pid, syscall.SIGKILL); killErr != nil && killErr != syscall.ESRCH {
		return killErr
	}
	return nil
}

func (r *QEMURunner) reportExit(event session.ExitEvent) {
	select {
	case r.events <- event:
	default:
	}
}

func writeVNCSecret(spec session.Spec) (string, error) {
	if spec.VNC.Password == "" {
		return "", fmt.Errorf("vnc password is required")
	}
	dir := os.TempDir()
	if spec.LogPath != "" {
		dir = filepath.Dir(spec.LogPath)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	file, err := os.CreateTemp(dir, spec.ID+"-vnc-*.secret")
	if err != nil {
		return "", err
	}
	path := file.Name()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", err
	}
	if _, err := file.WriteString(spec.VNC.Password); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func openLog(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}
