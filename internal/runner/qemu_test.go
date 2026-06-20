package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/runner"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

func TestBuildQEMUArgsUsesReadOnlyDiskPassthrough(t *testing.T) {
	secretPath := filepath.Join(t.TempDir(), "vnc.secret")
	spec := session.Spec{
		ID:          "sess-1",
		RescueImage: "/images/rescue.iso",
		Disks:       []session.ValidatedDisk{{Path: "/dev/sdb", Mode: session.DiskReadOnly}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
		CreatedAt:   time.Now(),
		ExpiresAt:   time.Now().Add(time.Hour),
	}

	args, err := runner.BuildQEMUArgs(spec, secretPath)
	if err != nil {
		t.Fatalf("BuildQEMUArgs returned error: %v", err)
	}
	joined := strings.Join(args, " ")
	required := []string{
		"-enable-kvm",
		"-cdrom /images/rescue.iso",
		"file=/dev/sdb,if=none,id=drive0,format=raw,readonly=on",
		"secret,id=vnc0,file=" + secretPath,
		"-vnc 127.0.0.1:1,password-secret=vnc0",
		"restrict=on",
	}
	for _, item := range required {
		if !strings.Contains(joined, item) {
			t.Fatalf("args %q do not contain %q", joined, item)
		}
	}
	if strings.Contains(joined, "data=pw") || strings.Contains(joined, " pw ") {
		t.Fatalf("args expose VNC password: %q", joined)
	}
}

func TestBuildQEMUArgsUsesWritableOnlyWhenValidated(t *testing.T) {
	spec := session.Spec{
		ID:          "sess-1",
		RescueImage: "/images/rescue.iso",
		Disks:       []session.ValidatedDisk{{Path: "/dev/sdb", Mode: session.DiskWritable}},
		Console:     session.ConsoleVNC,
		Network:     session.NetworkUser,
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5902, Password: "pw"},
	}

	args, err := runner.BuildQEMUArgs(spec, filepath.Join(t.TempDir(), "vnc.secret"))
	if err != nil {
		t.Fatalf("BuildQEMUArgs returned error: %v", err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "readonly=on") {
		t.Fatalf("writable disk args unexpectedly contain readonly=on: %q", joined)
	}
}

func TestBuildQEMUArgsRejectsEmptyVNCPassword(t *testing.T) {
	spec := session.Spec{
		ID:          "sess-1",
		RescueImage: "/images/rescue.iso",
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901},
	}

	if _, err := runner.BuildQEMUArgs(spec, filepath.Join(t.TempDir(), "vnc.secret")); err == nil {
		t.Fatal("BuildQEMUArgs returned nil error for empty VNC password")
	}
}

func TestBuildQEMUArgsRejectsEmptySecretPath(t *testing.T) {
	spec := session.Spec{
		ID:          "sess-1",
		RescueImage: "/images/rescue.iso",
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
	}

	if _, err := runner.BuildQEMUArgs(spec, ""); err == nil {
		t.Fatal("BuildQEMUArgs returned nil error for empty secret path")
	}
}

func TestCmdlineMatchesSessionRejectsMismatchedSessionID(t *testing.T) {
	cmdline := []byte("qemu-system-x86_64\x00-name\x00sess-other\x00")

	if runner.CmdlineMatchesSession("qemu-system-x86_64", cmdline, "sess-expected") {
		t.Fatal("CmdlineMatchesSession accepted mismatched session ID")
	}
	if !runner.CmdlineMatchesSession("/usr/bin/qemu-system-x86_64", []byte("qemu-system-x86_64\x00-name\x00sess-expected\x00"), "sess-expected") {
		t.Fatal("CmdlineMatchesSession rejected matching qemu basename and session ID")
	}
}

func TestQEMURunnerDoesNotReportExitForIntentionalStop(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "fake-qemu")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	qemu := runner.NewQEMURunner(executable)
	spec := session.Spec{
		ID:          "sess-stop",
		RescueImage: "/images/rescue.iso",
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
		LogPath:     filepath.Join(t.TempDir(), "qemu.log"),
	}

	handle, err := qemu.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	if err := qemu.StopSession(context.Background(), session.Metadata{ID: spec.ID, PID: handle.PID}); err != nil {
		t.Fatalf("StopSession returned error: %v", err)
	}

	select {
	case event := <-qemu.Events():
		t.Fatalf("received unexpected exit event after intentional stop: %#v", event)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestQEMURunnerDoesNotTieProcessLifetimeToStartContext(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "fake-qemu")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	qemu := runner.NewQEMURunner(executable)
	spec := session.Spec{
		ID:          "sess-context",
		RescueImage: "/images/rescue.iso",
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
		LogPath:     filepath.Join(t.TempDir(), "qemu.log"),
		PIDPath:     filepath.Join(t.TempDir(), "qemu.pid"),
	}
	ctx, cancel := context.WithCancel(context.Background())

	handle, err := qemu.Start(ctx, spec)
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = qemu.StopSession(context.Background(), session.Metadata{ID: spec.ID, PID: handle.PID, PIDPath: spec.PIDPath})
	})
	cancel()
	time.Sleep(150 * time.Millisecond)

	if err := syscall.Kill(handle.PID, 0); err != nil {
		t.Fatalf("started qemu pid %d is not alive after start context cancellation: %v", handle.PID, err)
	}
}

func TestQEMURunnerWritesPIDFileAndStopsPersistedPID(t *testing.T) {
	tmp := t.TempDir()
	executable := filepath.Join(tmp, "fake-qemu")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	qemu := runner.NewQEMURunner(executable)
	spec := session.Spec{
		ID:          "sess-pidfile",
		RescueImage: "/images/rescue.iso",
		VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
		LogPath:     filepath.Join(tmp, "qemu.log"),
		PIDPath:     filepath.Join(tmp, "qemu.pid"),
	}

	handle, err := qemu.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = qemu.StopSession(context.Background(), session.Metadata{ID: spec.ID, PID: handle.PID, PIDPath: spec.PIDPath})
	})

	raw, err := os.ReadFile(spec.PIDPath)
	if err != nil {
		t.Fatalf("ReadFile PIDPath returned error: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("pidfile contents = %q, want integer: %v", raw, err)
	}
	if pid != handle.PID {
		t.Fatalf("pidfile pid = %d, want %d", pid, handle.PID)
	}

	restartedRunner := runner.NewQEMURunner(executable)
	if err := restartedRunner.StopSession(context.Background(), session.Metadata{ID: spec.ID, PIDPath: spec.PIDPath}); err != nil {
		t.Fatalf("StopSession returned error: %v", err)
	}
	if _, err := os.Stat(spec.PIDPath); !os.IsNotExist(err) {
		t.Fatalf("pidfile stat error = %v, want not exist", err)
	}
}
