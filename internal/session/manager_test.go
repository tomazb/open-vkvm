package session_test

import (
	"context"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeRunner struct {
	started []session.Spec
	stopped []string
}

type recordingAudit struct {
	events []audit.Event
}

func (r *recordingAudit) Write(event audit.Event) error {
	r.events = append(r.events, event)
	return nil
}

func (r *fakeRunner) Start(ctx context.Context, spec session.Spec) (session.RunHandle, error) {
	r.started = append(r.started, spec)
	return session.RunHandle{SessionID: spec.ID, PID: 42}, nil
}

func (r *fakeRunner) Stop(ctx context.Context, id string) error {
	r.stopped = append(r.stopped, id)
	return nil
}

func TestManagerCreateDefaultsReadOnlyAndGeneratesCredentials(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	audits := &recordingAudit{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, Audit: audits, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{KVMAvailable: true, QEMUPath: "/usr/bin/qemu-system-x86_64", Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	meta, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if meta.VNC.Password == "" || meta.Web.Token == "" {
		t.Fatalf("missing generated credentials: %#v", meta)
	}
	if runner.started[0].Disks[0].Mode != session.DiskReadOnly {
		t.Fatalf("disk mode = %s, want read-only", runner.started[0].Disks[0].Mode)
	}
	if len(audits.events) != 1 || audits.events[0].Type != "session.start" {
		t.Fatalf("audit events = %#v, want one session.start", audits.events)
	}
}

func TestManagerExpireStopsExpiredSessions(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	audits := &recordingAudit{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, Audit: audits})
	expired := session.Metadata{
		ID:        "sess-expired",
		Status:    session.StatusRunning,
		CreatedAt: fixedNow().Add(-2 * time.Hour),
		ExpiresAt: fixedNow().Add(-1 * time.Hour),
	}
	if err := store.Save(expired); err != nil {
		t.Fatal(err)
	}

	if err := manager.Expire(context.Background()); err != nil {
		t.Fatalf("Expire returned error: %v", err)
	}
	got, err := store.Load("sess-expired")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != session.StatusExpired {
		t.Fatalf("status = %s, want expired", got.Status)
	}
	if len(runner.stopped) != 1 || runner.stopped[0] != "sess-expired" {
		t.Fatalf("stopped = %#v, want sess-expired", runner.stopped)
	}
	if len(audits.events) != 1 || audits.events[0].Type != "session.expire" {
		t.Fatalf("audit events = %#v, want one session.expire", audits.events)
	}
}

func fixedNow() time.Time {
	return time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
}

func checkRescueOK(path string) error {
	return nil
}
