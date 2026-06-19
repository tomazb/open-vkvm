package runner_test

import (
	"strings"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/runner"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

func TestBuildQEMUArgsUsesReadOnlyDiskPassthrough(t *testing.T) {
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

	args, err := runner.BuildQEMUArgs(spec)
	if err != nil {
		t.Fatalf("BuildQEMUArgs returned error: %v", err)
	}
	joined := strings.Join(args, " ")
	required := []string{
		"-enable-kvm",
		"-cdrom /images/rescue.iso",
		"file=/dev/sdb,if=none,id=drive0,format=raw,readonly=on",
		"secret,id=vnc0,data=pw",
		"-vnc 127.0.0.1:1,password-secret=vnc0",
		"restrict=on",
	}
	for _, item := range required {
		if !strings.Contains(joined, item) {
			t.Fatalf("args %q do not contain %q", joined, item)
		}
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

	args, err := runner.BuildQEMUArgs(spec)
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

	if _, err := runner.BuildQEMUArgs(spec); err == nil {
		t.Fatal("BuildQEMUArgs returned nil error for empty VNC password")
	}
}
