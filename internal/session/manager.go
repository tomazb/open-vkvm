package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

type ManagerConfig struct {
	Now              func() time.Time
	VNCHost          string
	VNCPort          int
	WebBase          string
	Audit            audit.Writer
	CheckRescueImage func(string) error
	LogDir           string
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
	return &Manager{store: store, runner: runner, config: config}
}

func (m *Manager) Create(ctx context.Context, inv inventory.HostInventory, req Request) (Metadata, error) {
	if req.RescueImage == "" {
		return Metadata{}, fmt.Errorf("rescue image is required")
	}
	if err := m.config.CheckRescueImage(req.RescueImage); err != nil {
		return Metadata{}, fmt.Errorf("rescue image %s is not readable: %w", req.RescueImage, err)
	}
	if !inv.KVMAvailable {
		return Metadata{}, fmt.Errorf("KVM is not available on this host")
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
	disks, err := policy.ValidateDiskRequests(inv, req.Disks)
	if err != nil {
		return Metadata{}, err
	}
	now := m.config.Now()
	id := "sess-" + randomHex(8)
	vncPassword := randomHex(12)
	webToken := randomHex(24)
	spec := Spec{
		ID:          id,
		RescueImage: req.RescueImage,
		Disks:       disks,
		Console:     req.Console,
		Network:     req.Network,
		VNC:         VNCInfo{Host: m.config.VNCHost, Port: m.config.VNCPort, Password: vncPassword},
		Web:         WebInfo{URL: fmt.Sprintf("%s/session/%s?token=%s", m.config.WebBase, id, webToken), Token: webToken},
		LogPath:     filepath.Join(m.config.LogDir, id+".log"),
		CreatedAt:   now,
		ExpiresAt:   now.Add(time.Duration(req.TTLSeconds) * time.Second),
	}
	handle, err := m.runner.Start(ctx, spec)
	if err != nil {
		return Metadata{}, err
	}
	meta := Metadata{ID: id, Status: StatusRunning, CreatedAt: spec.CreatedAt, ExpiresAt: spec.ExpiresAt, PID: handle.PID, LogPath: spec.LogPath, VNC: spec.VNC, Web: spec.Web, Spec: spec}
	if err := m.store.Save(meta); err != nil {
		_ = m.runner.Stop(ctx, id)
		return Metadata{}, err
	}
	_ = m.config.Audit.Write(audit.Event{
		Time:      now,
		Type:      "session.start",
		SessionID: id,
		Message:   "session started",
		Fields: map[string]string{
			"rescueImage": req.RescueImage,
			"console":     string(req.Console),
			"network":     string(req.Network),
		},
	})
	return meta, nil
}

func (m *Manager) Inspect(id string) (Metadata, error) {
	return m.store.Load(id)
}

func (m *Manager) Stop(ctx context.Context, id string) (Metadata, error) {
	meta, err := m.store.Load(id)
	if err != nil {
		return Metadata{}, err
	}
	if err := m.runner.Stop(ctx, id); err != nil {
		return Metadata{}, err
	}
	meta.Status = StatusStopped
	if err := m.store.Save(meta); err != nil {
		return Metadata{}, err
	}
	_ = m.config.Audit.Write(audit.Event{
		Time:      m.config.Now(),
		Type:      "session.stop",
		SessionID: id,
		Message:   "session stopped",
	})
	return meta, nil
}

func (m *Manager) Expire(ctx context.Context) error {
	sessions, err := m.store.List()
	if err != nil {
		return err
	}
	now := m.config.Now()
	for _, meta := range sessions {
		if meta.Status == StatusRunning && !meta.ExpiresAt.After(now) {
			_ = m.runner.Stop(ctx, meta.ID)
			meta.Status = StatusExpired
			if err := m.store.Save(meta); err != nil {
				return err
			}
			_ = m.config.Audit.Write(audit.Event{
				Time:      now,
				Type:      "session.expire",
				SessionID: meta.ID,
				Message:   "session expired",
			})
		}
	}
	return nil
}

func randomHex(bytesLen int) string {
	b := make([]byte, bytesLen)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
