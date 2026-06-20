package session_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeRunner struct {
	started     []session.Spec
	stopped     []string
	startErr    error
	stopErr     error
	stopErrByID map[string]error
}

type metadataStopRunner struct {
	fakeRunner
	stoppedMeta []session.Metadata
}

type failingSaveStore struct {
	session.Store
	err       error
	failCall  int
	saveCalls int
}

type recordingStore struct {
	session.Store
	saved []session.Metadata
}

type recordingAudit struct {
	events []audit.Event
	err    error
}

func (r *recordingAudit) Write(event audit.Event) error {
	r.events = append(r.events, event)
	return r.err
}

func (r *fakeRunner) Start(ctx context.Context, spec session.Spec) (session.RunHandle, error) {
	r.started = append(r.started, spec)
	if r.startErr != nil {
		return session.RunHandle{}, r.startErr
	}
	return session.RunHandle{SessionID: spec.ID, PID: 42}, nil
}

func (r *fakeRunner) Stop(ctx context.Context, id string) error {
	r.stopped = append(r.stopped, id)
	if r.stopErrByID != nil {
		if err, ok := r.stopErrByID[id]; ok {
			return err
		}
	}
	return r.stopErr
}

func (r *metadataStopRunner) StopSession(ctx context.Context, meta session.Metadata) error {
	r.stoppedMeta = append(r.stoppedMeta, meta)
	return r.fakeRunner.Stop(ctx, meta.ID)
}

func (s *failingSaveStore) Save(meta session.Metadata) error {
	s.saveCalls++
	if s.failCall != 0 && s.saveCalls != s.failCall {
		return s.Store.Save(meta)
	}
	return s.err
}

func (s *recordingStore) Save(meta session.Metadata) error {
	s.saved = append(s.saved, meta)
	return s.Store.Save(meta)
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

func TestManagerCreateRejectsUnsupportedConsoleMode(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{KVMAvailable: true, Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleMode("serial"),
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if err == nil {
		t.Fatal("Create error = nil, want unsupported console mode")
	}
	if !errors.Is(err, session.ErrInvalidRequest) {
		t.Fatalf("Create error = %v, want invalid request", err)
	}
	if len(runner.started) != 0 {
		t.Fatalf("runner started = %#v, want no start", runner.started)
	}
}

func TestManagerCreateRejectsUnsupportedNetworkMode(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{KVMAvailable: true, Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkMode("bridge"),
		TTLSeconds:  900,
	})
	if err == nil {
		t.Fatal("Create error = nil, want unsupported network mode")
	}
	if !errors.Is(err, session.ErrInvalidRequest) {
		t.Fatalf("Create error = %v, want invalid request", err)
	}
	if len(runner.started) != 0 {
		t.Fatalf("runner started = %#v, want no start", runner.started)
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

func TestManagerExpireStopsExpiredStartingSessions(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &metadataStopRunner{}
	audits := &recordingAudit{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, Audit: audits})
	expired := session.Metadata{
		ID:        "sess-starting",
		Status:    session.StatusStarting,
		PIDPath:   "/run/open-vkvm/logs/sess-starting.pid",
		CreatedAt: fixedNow().Add(-2 * time.Hour),
		ExpiresAt: fixedNow().Add(-1 * time.Hour),
	}
	if err := store.Save(expired); err != nil {
		t.Fatal(err)
	}

	if err := manager.Expire(context.Background()); err != nil {
		t.Fatalf("Expire returned error: %v", err)
	}
	got, err := store.Load("sess-starting")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != session.StatusExpired {
		t.Fatalf("status = %s, want expired", got.Status)
	}
	if len(runner.stoppedMeta) != 1 {
		t.Fatalf("metadata stops = %#v, want one stop", runner.stoppedMeta)
	}
	if runner.stoppedMeta[0].Status != session.StatusStarting || runner.stoppedMeta[0].PIDPath != expired.PIDPath {
		t.Fatalf("metadata stop = %#v, want starting metadata with pid path", runner.stoppedMeta[0])
	}
	if len(audits.events) != 1 || audits.events[0].Type != "session.expire" {
		t.Fatalf("audit events = %#v, want one session.expire", audits.events)
	}
}

func TestManagerExpireUsesMetadataAwareStopper(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &metadataStopRunner{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow})
	expired := session.Metadata{
		ID:        "sess-expired",
		Status:    session.StatusRunning,
		PID:       12345,
		CreatedAt: fixedNow().Add(-2 * time.Hour),
		ExpiresAt: fixedNow().Add(-1 * time.Hour),
	}
	if err := store.Save(expired); err != nil {
		t.Fatal(err)
	}

	if err := manager.Expire(context.Background()); err != nil {
		t.Fatalf("Expire returned error: %v", err)
	}
	if len(runner.stoppedMeta) != 1 {
		t.Fatalf("metadata stops = %#v, want one stop", runner.stoppedMeta)
	}
	if runner.stoppedMeta[0].ID != expired.ID || runner.stoppedMeta[0].PID != expired.PID {
		t.Fatalf("metadata stop = %#v, want expired metadata", runner.stoppedMeta[0])
	}
}

func TestManagerExpireReturnsStopErrorAndKeepsRunningState(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	stopErr := errors.New("stop failed")
	runner := &fakeRunner{stopErr: stopErr}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow})
	expired := session.Metadata{
		ID:        "sess-expired",
		Status:    session.StatusRunning,
		CreatedAt: fixedNow().Add(-2 * time.Hour),
		ExpiresAt: fixedNow().Add(-1 * time.Hour),
	}
	if err := store.Save(expired); err != nil {
		t.Fatal(err)
	}

	err := manager.Expire(context.Background())
	if !errors.Is(err, stopErr) {
		t.Fatalf("Expire error = %v, want stop failed", err)
	}
	got, loadErr := store.Load("sess-expired")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if got.Status != session.StatusRunning {
		t.Fatalf("status = %s, want running", got.Status)
	}
}

func TestManagerCreateIgnoresStartAuditFailureAfterPersistingRunningState(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	audits := &recordingAudit{err: errors.New("audit failed")}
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
		t.Fatalf("Create returned error after durable start: %v", err)
	}
	if meta.ID == "" {
		t.Fatalf("Create returned empty metadata: %#v", meta)
	}
	saved, loadErr := store.Load(meta.ID)
	if loadErr != nil {
		t.Fatalf("Load returned error: %v", loadErr)
	}
	if saved.Status != session.StatusRunning {
		t.Fatalf("saved status = %s, want running", saved.Status)
	}
}

func TestManagerCreatePersistsStartingBeforeRunnerStartThenRunning(t *testing.T) {
	baseStore := session.NewFileStore(t.TempDir())
	store := &recordingStore{Store: baseStore}
	runner := &fakeRunner{}
	manager := session.NewManager(store, runner, session.ManagerConfig{
		Now:              fixedNow,
		Audit:            &recordingAudit{},
		CheckRescueImage: checkRescueOK,
		LogDir:           "/tmp/open-vkvm-logs",
	})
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
	if len(store.saved) < 2 {
		t.Fatalf("saved metadata = %#v, want starting and running saves", store.saved)
	}
	starting := store.saved[0]
	if starting.Status != session.StatusStarting {
		t.Fatalf("first saved status = %s, want starting", starting.Status)
	}
	if starting.PID != 0 {
		t.Fatalf("starting PID = %d, want 0", starting.PID)
	}
	if starting.PIDPath == "" || starting.Spec.PIDPath != starting.PIDPath {
		t.Fatalf("starting PIDPath = metadata %q spec %q, want both populated", starting.PIDPath, starting.Spec.PIDPath)
	}
	running := store.saved[len(store.saved)-1]
	if running.Status != session.StatusRunning || running.PID != 42 {
		t.Fatalf("last saved metadata = %#v, want running pid 42", running)
	}
	if meta.Status != session.StatusRunning || meta.PIDPath == "" {
		t.Fatalf("returned metadata = %#v, want running with pid path", meta)
	}
}

func TestManagerCreateAuditsRejectedWritableRequest(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	audits := &recordingAudit{}
	manager := session.NewManager(store, &fakeRunner{}, session.ManagerConfig{Now: fixedNow, Audit: audits, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{
		KVMAvailable: true,
		QEMUPath:     "/usr/bin/qemu-system-x86_64",
		Disks:        []inventory.Disk{{Path: "/dev/sda", Type: "disk", IsRoot: true}},
	}

	_, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sda", Mode: session.DiskWritable}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if err == nil {
		t.Fatal("Create error = nil, want writable safety rejection")
	}
	if len(audits.events) != 1 {
		t.Fatalf("audit events = %#v, want one rejection event", audits.events)
	}
	if audits.events[0].Type != "session.create.reject" {
		t.Fatalf("audit type = %q, want session.create.reject", audits.events[0].Type)
	}
	if audits.events[0].Fields["reason"] == "" {
		t.Fatalf("audit fields = %#v, want reason", audits.events[0].Fields)
	}
}

func TestManagerCreateAuditsRunnerStartFailure(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	audits := &recordingAudit{}
	startErr := errors.New("qemu start failed")
	manager := session.NewManager(store, &fakeRunner{startErr: startErr}, session.ManagerConfig{Now: fixedNow, Audit: audits, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{KVMAvailable: true, QEMUPath: "/usr/bin/qemu-system-x86_64", Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if !errors.Is(err, startErr) {
		t.Fatalf("Create error = %v, want qemu start failed", err)
	}
	if len(audits.events) != 1 {
		t.Fatalf("audit events = %#v, want one failure event", audits.events)
	}
	if audits.events[0].Type != "session.create.failure" {
		t.Fatalf("audit type = %q, want session.create.failure", audits.events[0].Type)
	}
	if audits.events[0].SessionID == "" {
		t.Fatalf("audit event missing generated session ID: %#v", audits.events[0])
	}
	saved, loadErr := store.Load(audits.events[0].SessionID)
	if loadErr != nil {
		t.Fatalf("Load returned error: %v", loadErr)
	}
	if saved.Status != session.StatusFailed {
		t.Fatalf("saved status = %s, want failed", saved.Status)
	}
}

func TestManagerCreateReturnsSaveAndStopFailures(t *testing.T) {
	baseStore := session.NewFileStore(t.TempDir())
	store := &failingSaveStore{Store: baseStore, err: errors.New("save failed"), failCall: 2}
	runner := &fakeRunner{stopErr: errors.New("stop failed")}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{KVMAvailable: true, QEMUPath: "/usr/bin/qemu-system-x86_64", Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if err == nil {
		t.Fatal("Create error = nil, want combined save and stop failure")
	}
	if !errors.Is(err, store.err) {
		t.Fatalf("Create error = %v, want save failure", err)
	}
	if !errors.Is(err, runner.stopErr) {
		t.Fatalf("Create error = %v, want stop failure", err)
	}
	if len(runner.stopped) != 1 {
		t.Fatalf("runner stopped = %#v, want one cleanup stop", runner.stopped)
	}
}

func TestManagerCreateReturnsStartingSaveFailureWithoutStartingRunner(t *testing.T) {
	baseStore := session.NewFileStore(t.TempDir())
	store := &failingSaveStore{Store: baseStore, err: errors.New("save starting failed"), failCall: 1}
	runner := &fakeRunner{}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, CheckRescueImage: checkRescueOK})
	inv := inventory.HostInventory{KVMAvailable: true, QEMUPath: "/usr/bin/qemu-system-x86_64", Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if !errors.Is(err, store.err) {
		t.Fatalf("Create error = %v, want starting save failure", err)
	}
	if len(runner.started) != 0 {
		t.Fatalf("runner started = %#v, want no start after starting save failure", runner.started)
	}
}

func TestManagerStopReturnsAuditFailureAfterPersistingState(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	audits := &recordingAudit{err: errors.New("audit failed")}
	manager := session.NewManager(store, &fakeRunner{}, session.ManagerConfig{Now: fixedNow, Audit: audits})
	meta := session.Metadata{ID: "sess-stop", Status: session.StatusRunning}
	if err := store.Save(meta); err != nil {
		t.Fatal(err)
	}

	got, err := manager.Stop(context.Background(), "sess-stop")
	if err == nil || err.Error() != "audit failed" {
		t.Fatalf("Stop error = %v, want audit failed", err)
	}
	if got.Status != session.StatusStopped {
		t.Fatalf("returned status = %s, want stopped", got.Status)
	}
	saved, loadErr := store.Load("sess-stop")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if saved.Status != session.StatusStopped {
		t.Fatalf("saved status = %s, want stopped", saved.Status)
	}
}

func TestManagerExpireReturnsAuditFailureAfterPersistingState(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	auditErr := errors.New("audit failed")
	audits := &recordingAudit{err: auditErr}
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

	err := manager.Expire(context.Background())
	if !errors.Is(err, auditErr) {
		t.Fatalf("Expire error = %v, want audit failed", err)
	}
	saved, loadErr := store.Load("sess-expired")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if saved.Status != session.StatusExpired {
		t.Fatalf("saved status = %s, want expired", saved.Status)
	}
}

func TestManagerExpireContinuesAfterFailureAndReturnsAggregateError(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	stopErr := errors.New("stop failed")
	runner := &fakeRunner{stopErrByID: map[string]error{"sess-expired-1": stopErr}}
	manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow})
	first := session.Metadata{
		ID:        "sess-expired-1",
		Status:    session.StatusRunning,
		CreatedAt: fixedNow().Add(-3 * time.Hour),
		ExpiresAt: fixedNow().Add(-2 * time.Hour),
	}
	second := session.Metadata{
		ID:        "sess-expired-2",
		Status:    session.StatusRunning,
		CreatedAt: fixedNow().Add(-2 * time.Hour),
		ExpiresAt: fixedNow().Add(-1 * time.Hour),
	}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(second); err != nil {
		t.Fatal(err)
	}

	err := manager.Expire(context.Background())
	if err == nil {
		t.Fatal("Expire error = nil, want aggregated failure")
	}
	if !errors.Is(err, stopErr) {
		t.Fatalf("Expire error = %v, want stop failure", err)
	}
	gotFirst, loadErr := store.Load(first.ID)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if gotFirst.Status != session.StatusRunning {
		t.Fatalf("first status = %s, want running", gotFirst.Status)
	}
	gotSecond, loadErr := store.Load(second.ID)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if gotSecond.Status != session.StatusExpired {
		t.Fatalf("second status = %s, want expired", gotSecond.Status)
	}
}

func TestManagerCreateReturnsRandomReadFailure(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	runner := &fakeRunner{}
	manager := session.NewManager(store, runner, session.ManagerConfig{
		Now:              fixedNow,
		CheckRescueImage: checkRescueOK,
		RandomReader:     failingReader{err: errors.New("rng failed")},
	})
	inv := inventory.HostInventory{KVMAvailable: true, QEMUPath: "/usr/bin/qemu-system-x86_64", Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	meta, err := manager.Create(context.Background(), inv, session.Request{
		RescueImage: "/tmp/rescue.iso",
		Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
		TTLSeconds:  900,
	})
	if err == nil || err.Error() != "generate session id: rng failed" {
		t.Fatalf("Create error = %v, want generate session id: rng failed", err)
	}
	if meta.ID != "" || meta.Status != "" || meta.PID != 0 {
		t.Fatalf("Create metadata = %#v, want zero value", meta)
	}
}

func TestManagerRecordExitMarksMatchingRunningSessionFailed(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	audits := &recordingAudit{}
	manager := session.NewManager(store, &fakeRunner{}, session.ManagerConfig{Now: fixedNow, Audit: audits})
	meta := session.Metadata{
		ID:        "sess-exit",
		Status:    session.StatusRunning,
		PID:       1234,
		CreatedAt: fixedNow().Add(-time.Hour),
		ExpiresAt: fixedNow().Add(time.Hour),
	}
	if err := store.Save(meta); err != nil {
		t.Fatal(err)
	}

	if err := manager.RecordExit(session.ExitEvent{SessionID: "sess-exit", PID: 1234, Err: errors.New("exit status 1")}); err != nil {
		t.Fatalf("RecordExit returned error: %v", err)
	}
	got, err := store.Load("sess-exit")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != session.StatusFailed {
		t.Fatalf("status = %s, want failed", got.Status)
	}
	if len(audits.events) != 1 || audits.events[0].Type != "session.failure" {
		t.Fatalf("audit events = %#v, want session.failure", audits.events)
	}
}

func TestManagerRecordExitDoesNotOverwriteStoppedSession(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	manager := session.NewManager(store, &fakeRunner{}, session.ManagerConfig{Now: fixedNow})
	meta := session.Metadata{ID: "sess-exit", Status: session.StatusStopped, PID: 1234}
	if err := store.Save(meta); err != nil {
		t.Fatal(err)
	}

	if err := manager.RecordExit(session.ExitEvent{SessionID: "sess-exit", PID: 1234, Err: errors.New("exit status 1")}); err != nil {
		t.Fatalf("RecordExit returned error: %v", err)
	}
	got, err := store.Load("sess-exit")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != session.StatusStopped {
		t.Fatalf("status = %s, want stopped", got.Status)
	}
}

type failingReader struct {
	err error
}

func (r failingReader) Read(p []byte) (int, error) {
	return 0, r.err
}

var _ io.Reader = failingReader{}

func fixedNow() time.Time {
	return time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
}

func checkRescueOK(path string) error {
	return nil
}
