package console_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/open-vkvm/open-vkvm/internal/console"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type lookup map[string]session.Metadata

func (l lookup) LookupSession(id string) (session.Metadata, bool) {
	meta, ok := l[id]
	return meta, ok
}

func TestProxyRejectsMissingToken(t *testing.T) {
	proxy := console.NewProxy(lookup{"sess-1": {ID: "sess-1", Web: session.WebInfo{Token: "secret"}}})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestProxyAcceptsValidToken(t *testing.T) {
	proxy := console.NewProxy(lookup{"sess-1": {ID: "sess-1", Web: session.WebInfo{Token: "secret"}}})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() == "" {
		t.Fatalf("expected HTML body")
	}
}
