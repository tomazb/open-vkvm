package session_test

import (
	"os"
	"path/filepath"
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

func TestFileStoreRejectsUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	store := session.NewFileStore(root)
	meta := session.Metadata{ID: "../escape", Status: session.StatusRunning}

	if err := store.Save(meta); err == nil {
		t.Fatal("Save with traversal ID succeeded, want error")
	}
	if _, err := store.Load("../escape"); err == nil {
		t.Fatal("Load with traversal ID succeeded, want error")
	}
	if err := store.Delete("../escape"); err == nil {
		t.Fatal("Delete with traversal ID succeeded, want error")
	}

	absoluteID := "/tmp/escape"
	meta.ID = absoluteID
	if err := store.Save(meta); err == nil {
		t.Fatal("Save with absolute ID succeeded, want error")
	}
	if _, err := store.Load(absoluteID); err == nil {
		t.Fatal("Load with absolute ID succeeded, want error")
	}
	if err := store.Delete(absoluteID); err == nil {
		t.Fatal("Delete with absolute ID succeeded, want error")
	}

	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected escaped file state: %v", err)
	}
	if _, err := os.Stat("/tmp/escape.json"); !os.IsNotExist(err) {
		t.Fatalf("unexpected absolute escaped file state: %v", err)
	}
}
