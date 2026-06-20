package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/policy"
)

type Runner interface {
	Start(context.Context, Spec) (RunHandle, error)
	Stop(context.Context, string) error
}

type MetadataStopper interface {
	StopSession(context.Context, Metadata) error
}

type ManagerConfig struct {
	Now              func() time.Time
	VNCHost          string
	VNCPort          int
	WebBase          string
	Audit            audit.Writer
	CheckRescueImage func(string) error
	LogDir           string
	RandomReader     io.Reader
}

type Manager struct {
	store  Store
	runner Runner
	config ManagerConfig
}

func NewManager(store Store, runner Runner, config ManagerConfig) *Manager {
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	if config.VNCHost == "" {
		config.VNCHost = "127.0.0.1"
	}
	if config.VNCPort == 0 {
		config.VNCPort = 5901
	}
	if config.WebBase == "" {
		config.WebBase = "http://127.0.0.1:6080"
	}
	if config.Audit == nil {
		config.Audit = audit.NewJSONWriter(io.Discard)
	}
	if config.CheckRescueImage == nil {
		config.CheckRescueImage = func(path string) error {
			_, err := os.Stat(path)
			return err
		}
	}
	if config.LogDir == "" {
		config.LogDir = "/run/open-vkvm/logs"
	}
	if config.RandomReader == nil {
		config.RandomReader = rand.Reader
	}
	return &Manager{store: store, runner: runner, config: config}
}

func (m *Manager) Create(ctx context.Context, inv inventory.HostInventory, req Request) (Metadata, error) {
	now := m.config.Now()
	if req.RescueImage == "" {
		err := fmt.Errorf("rescue image is required")
		return Metadata{}, m.auditCreate("session.create.reject", "", "session create rejected", err)
	}
	if err := m.config.CheckRescueImage(req.RescueImage); err != nil {
		createErr := fmt.Errorf("rescue image %s is not readable: %w", req.RescueImage, err)
		return Metadata{}, m.auditCreate("session.create.reject", "", "session create rejected", createErr)
	}
	if !inv.KVMAvailable {
		err := fmt.Errorf("KVM is not available on this host")
		return Metadata{}, m.auditCreate("session.create.reject", "", "session create rejected", err)
	}
	if req.TTLSeconds <= 0 {
		req.TTLSeconds = 3600
	}
	if req.Console == "" {
		req.Console = ConsoleBoth
	}
	if req.Network == "" {
		req.Network = NetworkUser
	}
	if err := validateModes(req); err != nil {
		return Metadata{}, m.auditCreate("session.create.reject", "", "session create rejected", err)
	}
	disks, err := policy.ValidateDiskRequests(inv, req.Disks)
	if err != nil {
		return Metadata{}, m.auditCreate("session.create.reject", "", "session create rejected", err)
	}
	idSuffix, err := randomHex(m.config.RandomReader, 8)
	if err != nil {
		createErr := fmt.Errorf("generate session id: %w", err)
		return Metadata{}, m.auditCreate("session.create.failure", "", "session create failed", createErr)
	}
	id := "sess-" + idSuffix
	vncPassword, err := randomHex(m.config.RandomReader, 12)
	if err != nil {
		createErr := fmt.Errorf("generate VNC password: %w", err)
		return Metadata{}, m.auditCreate("session.create.failure", id, "session create failed", createErr)
	}
	webToken, err := randomHex(m.config.RandomReader, 24)
	if err != nil {
		createErr := fmt.Errorf("generate web token: %w", err)
		return Metadata{}, m.auditCreate("session.create.failure", id, "session create failed", createErr)
	}
	spec := Spec{
		ID:          id,
		RescueImage: req.RescueImage,
		Disks:       disks,
		Console:     req.Console,
		Network:     req.Network,
		VNC:         VNCInfo{Host: m.config.VNCHost, Port: m.config.VNCPort, Password: vncPassword},
		Web:         WebInfo{URL: fmt.Sprintf("%s/session/%s?token=%s", m.config.WebBase, id, webToken), Token: webToken},
		LogPath:     filepath.Join(m.config.LogDir, id+".log"),
		PIDPath:     filepath.Join(m.config.LogDir, id+".pid"),
		CreatedAt:   now,
		ExpiresAt:   now.Add(time.Duration(req.TTLSeconds) * time.Second),
	}
	meta := Metadata{
		ID:        id,
		Status:    StatusStarting,
		CreatedAt: spec.CreatedAt,
		ExpiresAt: spec.ExpiresAt,
		LogPath:   spec.LogPath,
		PIDPath:   spec.PIDPath,
		VNC:       spec.VNC,
		Web:       spec.Web,
		Spec:      spec,
	}
	if err := m.store.Save(meta); err != nil {
		saveErr := fmt.Errorf("save starting session metadata: %w", err)
		return Metadata{}, m.auditCreate("session.create.failure", id, "session create failed", saveErr)
	}
	handle, err := m.runner.Start(ctx, spec)
	if err != nil {
		meta.Status = StatusFailed
		if saveErr := m.store.Save(meta); saveErr != nil {
			err = errors.Join(err, fmt.Errorf("save failed session metadata: %w", saveErr))
		}
		return Metadata{}, m.auditCreate("session.create.failure", id, "session create failed", err)
	}
	meta.Status = StatusRunning
	meta.PID = handle.PID
	if err := m.store.Save(meta); err != nil {
		saveErr := fmt.Errorf("save session metadata: %w", err)
		if stopErr := m.stopSession(ctx, meta); stopErr != nil {
			return Metadata{}, errors.Join(
				saveErr,
				fmt.Errorf("stop started session after save failure: %w", stopErr),
			)
		}
		return Metadata{}, saveErr
	}
	if err := m.config.Audit.Write(audit.Event{
		Time:      now,
		Type:      "session.start",
		SessionID: id,
		Message:   "session started",
		Fields: map[string]string{
			"rescueImage": req.RescueImage,
			"console":     string(req.Console),
			"network":     string(req.Network),
		},
	}); err != nil {
		return meta, nil
	}
	return meta, nil
}

func (m *Manager) Inspect(id string) (Metadata, error) {
	return m.store.Load(id)
}

func (m *Manager) LookupSession(id string) (Metadata, bool) {
	meta, err := m.store.Load(id)
	return meta, err == nil
}

func (m *Manager) Stop(ctx context.Context, id string) (Metadata, error) {
	meta, err := m.store.Load(id)
	if err != nil {
		return Metadata{}, err
	}
	if err := m.stopSession(ctx, meta); err != nil {
		return Metadata{}, err
	}
	meta.Status = StatusStopped
	if err := m.store.Save(meta); err != nil {
		return Metadata{}, err
	}
	if err := m.config.Audit.Write(audit.Event{
		Time:      m.config.Now(),
		Type:      "session.stop",
		SessionID: id,
		Message:   "session stopped",
	}); err != nil {
		return meta, err
	}
	return meta, nil
}

func (m *Manager) Expire(ctx context.Context) error {
	sessions, err := m.store.List()
	if err != nil {
		return err
	}
	now := m.config.Now()
	var errs []error
	for _, meta := range sessions {
		if (meta.Status == StatusRunning || meta.Status == StatusStarting) && !meta.ExpiresAt.After(now) {
			if err := m.stopSession(ctx, meta); err != nil {
				errs = append(errs, fmt.Errorf("expire session %s: stop runner: %w", meta.ID, err))
				continue
			}
			meta.Status = StatusExpired
			if err := m.store.Save(meta); err != nil {
				errs = append(errs, fmt.Errorf("expire session %s: save metadata: %w", meta.ID, err))
				continue
			}
			if err := m.config.Audit.Write(audit.Event{
				Time:      now,
				Type:      "session.expire",
				SessionID: meta.ID,
				Message:   "session expired",
			}); err != nil {
				errs = append(errs, fmt.Errorf("expire session %s: write audit event: %w", meta.ID, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) RecordExit(event ExitEvent) error {
	if event.SessionID == "" {
		return nil
	}
	meta, err := m.store.Load(event.SessionID)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if meta.Status != StatusRunning {
		return nil
	}
	if meta.PID != 0 && event.PID != 0 && meta.PID != event.PID {
		return nil
	}
	meta.Status = StatusFailed
	if err := m.store.Save(meta); err != nil {
		return err
	}
	fields := map[string]string{}
	if event.PID != 0 {
		fields["pid"] = fmt.Sprintf("%d", event.PID)
	}
	if event.Err != nil {
		fields["error"] = event.Err.Error()
	}
	if err := m.config.Audit.Write(audit.Event{
		Time:      m.config.Now(),
		Type:      "session.failure",
		SessionID: event.SessionID,
		Message:   "session process exited unexpectedly",
		Fields:    fields,
	}); err != nil {
		return err
	}
	return nil
}

func (m *Manager) stopSession(ctx context.Context, meta Metadata) error {
	if stopper, ok := m.runner.(MetadataStopper); ok {
		return stopper.StopSession(ctx, meta)
	}
	return m.runner.Stop(ctx, meta.ID)
}

func (m *Manager) auditCreate(eventType, sessionID, message string, cause error) error {
	fields := map[string]string{}
	if cause != nil {
		fields["reason"] = cause.Error()
	}
	auditErr := m.config.Audit.Write(audit.Event{
		Time:      m.config.Now(),
		Type:      eventType,
		SessionID: sessionID,
		Message:   message,
		Fields:    fields,
	})
	if auditErr != nil {
		return errors.Join(cause, fmt.Errorf("write audit event: %w", auditErr))
	}
	return cause
}

func validateModes(req Request) error {
	switch req.Console {
	case ConsoleVNC, ConsoleWeb, ConsoleBoth:
	default:
		return fmt.Errorf("%w: unsupported console mode %q", ErrInvalidRequest, req.Console)
	}
	switch req.Network {
	case NetworkUser:
	default:
		return fmt.Errorf("%w: unsupported network mode %q", ErrInvalidRequest, req.Network)
	}
	return nil
}

func randomHex(reader io.Reader, bytesLen int) (string, error) {
	b := make([]byte, bytesLen)
	if _, err := io.ReadFull(reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
