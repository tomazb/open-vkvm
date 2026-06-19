package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/open-vkvm/open-vkvm/internal/agent"
	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeInventory struct {
	inv inventory.HostInventory
}

func (f fakeInventory) Collect(ctx context.Context) (inventory.HostInventory, error) {
	return f.inv, nil
}

func TestServiceReturnsInventory(t *testing.T) {
	svc := agent.NewService(fakeInventory{inv: inventory.HostInventory{KVMAvailable: true}}, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/inventory", nil)
	rec := httptest.NewRecorder()

	svc.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	var resp api.InventoryResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Inventory.KVMAvailable {
		t.Fatalf("KVMAvailable = false, want true")
	}
}

func TestServiceCreatesSession(t *testing.T) {
	manager := &fakeManager{meta: session.Metadata{ID: "sess-1", Status: session.StatusRunning}}
	svc := agent.NewService(fakeInventory{inv: inventory.HostInventory{}}, manager)
	body, _ := json.Marshal(api.CreateSessionRequest{Request: session.Request{RescueImage: "/tmp/rescue.iso", TTLSeconds: 60}})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	svc.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body %s", rec.Code, rec.Body.String())
	}
}

type fakeManager struct {
	meta session.Metadata
}

func (m *fakeManager) Create(ctx context.Context, inv inventory.HostInventory, req session.Request) (session.Metadata, error) {
	return m.meta, nil
}

func (m *fakeManager) Inspect(id string) (session.Metadata, error) {
	return m.meta, nil
}

func (m *fakeManager) Stop(ctx context.Context, id string) (session.Metadata, error) {
	m.meta.Status = session.StatusStopped
	return m.meta, nil
}
