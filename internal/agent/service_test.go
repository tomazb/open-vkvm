package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/open-vkvm/open-vkvm/internal/agent"
	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeInventory struct {
	inv inventory.HostInventory
}

type recordingAudit struct {
	events []audit.Event
	err    error
}

func (f fakeInventory) Collect(ctx context.Context) (inventory.HostInventory, error) {
	return f.inv, nil
}

func (r *recordingAudit) Write(event audit.Event) error {
	r.events = append(r.events, event)
	return r.err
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

func TestServiceAuditsInventoryRead(t *testing.T) {
	audits := &recordingAudit{}
	svc := agent.NewServiceWithOptions(fakeInventory{inv: inventory.HostInventory{KVMAvailable: true}}, nil, agent.ServiceOptions{Audit: audits})
	req := httptest.NewRequest(http.MethodGet, "/v1/inventory", nil)
	rec := httptest.NewRecorder()

	svc.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	if len(audits.events) != 1 {
		t.Fatalf("audit events = %#v, want one inventory read", audits.events)
	}
	if !hasAuditType(audits.events, "inventory.read") {
		t.Fatalf("audit events = %#v, want inventory.read", audits.events)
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

func TestServiceAuditsCreateFailure(t *testing.T) {
	audits := &recordingAudit{}
	manager := &fakeManager{err: errors.New("rejected")}
	svc := agent.NewServiceWithOptions(fakeInventory{inv: inventory.HostInventory{}}, manager, agent.ServiceOptions{Audit: audits})
	body, _ := json.Marshal(api.CreateSessionRequest{Request: session.Request{RescueImage: "/tmp/rescue.iso", TTLSeconds: 60}})
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	svc.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body %s", rec.Code, rec.Body.String())
	}
	if !hasAuditType(audits.events, "inventory.read") {
		t.Fatalf("audit events = %#v, want inventory.read", audits.events)
	}
	if !hasAuditType(audits.events, "session.create.failure") {
		t.Fatalf("audit events = %#v, want session.create.failure", audits.events)
	}
}

type fakeManager struct {
	meta session.Metadata
	err  error
}

func (m *fakeManager) Create(ctx context.Context, inv inventory.HostInventory, req session.Request) (session.Metadata, error) {
	if m.err != nil {
		return session.Metadata{}, m.err
	}
	return m.meta, nil
}

func (m *fakeManager) Inspect(id string) (session.Metadata, error) {
	return m.meta, nil
}

func (m *fakeManager) Stop(ctx context.Context, id string) (session.Metadata, error) {
	m.meta.Status = session.StatusStopped
	return m.meta, nil
}

func hasAuditType(events []audit.Event, eventType string) bool {
	for _, event := range events {
		if event.Type == eventType {
			return true
		}
	}
	return false
}
