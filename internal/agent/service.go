package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type InventoryCollector interface {
	Collect(context.Context) (inventory.HostInventory, error)
}

type SessionManager interface {
	Create(context.Context, inventory.HostInventory, session.Request) (session.Metadata, error)
	Inspect(string) (session.Metadata, error)
	Stop(context.Context, string) (session.Metadata, error)
}

type Service struct {
	inventory InventoryCollector
	sessions  SessionManager
	audit     audit.Writer
	now       func() time.Time
}

type ServiceOptions struct {
	Audit audit.Writer
	Now   func() time.Time
}

func NewService(inv InventoryCollector, sessions SessionManager) *Service {
	return NewServiceWithOptions(inv, sessions, ServiceOptions{})
}

func NewServiceWithOptions(inv InventoryCollector, sessions SessionManager, options ServiceOptions) *Service {
	if options.Audit == nil {
		options.Audit = audit.NewJSONWriter(io.Discard)
	}
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{inventory: inv, sessions: sessions, audit: options.Audit, now: options.Now}
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/inventory", s.handleInventory)
	mux.HandleFunc("/v1/sessions", s.handleSessions)
	mux.HandleFunc("/v1/sessions/", s.handleSessionByID)
	return mux
}

func (s *Service) handleInventory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	inv, err := s.inventory.Collect(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.auditInventoryRead(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, api.InventoryResponse{Inventory: inv})
}

func (s *Service) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req api.CreateSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}

	inv, err := s.inventory.Collect(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.auditInventoryRead(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	meta, err := s.sessions.Create(r.Context(), inv, req.Request)
	if err != nil {
		if auditErr := s.audit.Write(audit.Event{
			Time:    s.now(),
			Type:    "session.create.failure",
			Message: "session create failed",
			Fields: map[string]string{
				"reason": err.Error(),
			},
		}); auditErr != nil {
			writeError(w, http.StatusInternalServerError, auditErr.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, api.SessionResponse{Session: meta})
}

func (s *Service) handleSessionByID(w http.ResponseWriter, r *http.Request) {
	suffix := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
	if strings.HasSuffix(suffix, "/stop") {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}

		id := strings.TrimSuffix(suffix, "/stop")
		meta, err := s.sessions.Stop(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}

		writeJSON(w, http.StatusOK, api.SessionResponse{Session: meta})
		return
	}

	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	meta, err := s.sessions.Inspect(suffix)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, api.SessionResponse{Session: meta})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, api.ErrorResponse{Error: message})
}

func (s *Service) auditInventoryRead() error {
	return s.audit.Write(audit.Event{
		Time:    s.now(),
		Type:    "inventory.read",
		Message: "host inventory read",
	})
}
