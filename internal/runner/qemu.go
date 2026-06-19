package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/open-vkvm/open-vkvm/internal/session"
)

type QEMURunner struct {
	QEMUPath string
	mu       sync.Mutex
	commands map[string]*exec.Cmd
}

func NewQEMURunner(qemuPath string) *QEMURunner {
	if qemuPath == "" {
		qemuPath = "qemu-system-x86_64"
	}
	return &QEMURunner{
		QEMUPath: qemuPath,
		commands: map[string]*exec.Cmd{},
	}
}

func (r *QEMURunner) Start(ctx context.Context, spec session.Spec) (session.RunHandle, error) {
	args, err := BuildQEMUArgs(spec)
	if err != nil {
		return session.RunHandle{}, err
	}

	logFile, err := openLog(spec.LogPath)
	if err != nil {
		return session.RunHandle{}, err
	}

	cmd := exec.CommandContext(ctx, r.QEMUPath, args...)
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return session.RunHandle{}, err
	}

	r.mu.Lock()
	r.commands[spec.ID] = cmd
	r.mu.Unlock()

	go func() {
		_ = cmd.Wait()
		if logFile != nil {
			_ = logFile.Close()
		}
		r.mu.Lock()
		delete(r.commands, spec.ID)
		r.mu.Unlock()
	}()

	return session.RunHandle{SessionID: spec.ID, PID: cmd.Process.Pid}, nil
}

func (r *QEMURunner) Stop(_ context.Context, id string) error {
	r.mu.Lock()
	cmd := r.commands[id]
	delete(r.commands, id)
	r.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

func BuildQEMUArgs(spec session.Spec) ([]string, error) {
	if spec.RescueImage == "" {
		return nil, fmt.Errorf("rescue image is required")
	}
	if spec.VNC.Password == "" {
		return nil, fmt.Errorf("vnc password is required")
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
		"-object", "secret,id=vnc0,data=" + spec.VNC.Password,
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

func openLog(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}
