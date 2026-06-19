package session_test

import (
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/session"
)

func TestFileStoreSavesAndLoadsMetadata(t *testing.T) {
	store := session.NewFileStore(t.TempDir())
	meta := session.Metadata{
		ID:        "sess-1",
		Status:    session.StatusRunning,
		CreatedAt: time.Date(2026, 6, 19, 10, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2026, 6, 19, 11, 0, 0, 0, time.UTC),
		VNC:       session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "secret"},
	}
	if err := store.Save(meta); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}
	got, err := store.Load("sess-1")
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if got.ID != "sess-1" || got.VNC.Port != 5901 {
		t.Fatalf("loaded metadata = %#v", got)
	}
}
