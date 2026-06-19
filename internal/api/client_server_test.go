package api_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
)

func TestClientInventoryUsesUnixSocket(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "agent.sock")
	listener, err := api.ListenUnix(socketPath)
	if err != nil {
		t.Fatalf("ListenUnix returned error: %v", err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/inventory" {
			t.Fatalf("path = %s, want /v1/inventory", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(api.InventoryResponse{Inventory: inventory.HostInventory{KVMAvailable: true}})
	})}
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
	})

	got, err := api.NewClient(socketPath).Inventory(t.Context())
	if err != nil {
		t.Fatalf("Inventory returned error: %v", err)
	}
	if !got.KVMAvailable {
		t.Fatalf("KVMAvailable = false, want true")
	}
}

func TestListenUnixRejectsAndPreservesRegularFile(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "agent.sock")
	contents := []byte("do not remove")
	if err := os.WriteFile(socketPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	listener, err := api.ListenUnix(socketPath)
	if err == nil {
		_ = listener.Close()
		t.Fatal("ListenUnix returned nil error for regular file")
	}
	got, readErr := os.ReadFile(socketPath)
	if readErr != nil {
		t.Fatalf("regular file was not preserved: %v", readErr)
	}
	if string(got) != string(contents) {
		t.Fatalf("regular file contents = %q, want %q", got, contents)
	}
}
