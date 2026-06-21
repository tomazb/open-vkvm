package console_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/console"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type lookup map[string]session.Metadata

type recordingAudit struct {
	events []audit.Event
	err    error
}

func (l lookup) LookupSession(id string) (session.Metadata, bool) {
	meta, ok := l[id]
	return meta, ok
}

func (r *recordingAudit) Write(event audit.Event) error {
	r.events = append(r.events, event)
	return r.err
}

func fixedNow() time.Time {
	return time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
}

func runningSession() session.Metadata {
	return session.Metadata{
		ID:        "sess-1",
		Status:    session.StatusRunning,
		CreatedAt: fixedNow().Add(-10 * time.Minute),
		ExpiresAt: fixedNow().Add(10 * time.Minute),
		VNC:       session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "vnc-password"},
		Web:       session.WebInfo{Token: "secret"},
	}
}

func TestProxyRejectsMissingToken(t *testing.T) {
	proxy := console.NewProxyWithOptions(lookup{"sess-1": runningSession()}, console.ProxyOptions{Now: fixedNow})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestProxyAcceptsValidToken(t *testing.T) {
	audits := &recordingAudit{}
	proxy := console.NewProxyWithOptions(lookup{"sess-1": runningSession()}, console.ProxyOptions{Now: fixedNow, Audit: audits})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() == "" {
		t.Fatalf("expected HTML body")
	}
	if len(audits.events) != 1 {
		t.Fatalf("audit events = %#v, want 1", audits.events)
	}
	if audits.events[0].Type != "console.token.use" {
		t.Fatalf("audit type = %q, want console.token.use", audits.events[0].Type)
	}
	if audits.events[0].SessionID != "sess-1" {
		t.Fatalf("audit session ID = %q, want sess-1", audits.events[0].SessionID)
	}
}

func TestProxyHTMLBootstrapsNoVNCRFBClient(t *testing.T) {
	proxy := console.NewProxyWithOptions(lookup{"sess-1": runningSession()}, console.ProxyOptions{Now: fixedNow})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	required := []string{
		`id="screen"`,
		`@novnc/novnc`,
		`RFB`,
		`new RFB(`,
		`/session/sess-1/ws?token=secret`,
		`credentials`,
		`vnc-password`,
	}
	for _, item := range required {
		if !strings.Contains(body, item) {
			t.Fatalf("HTML body does not contain %q:\n%s", item, body)
		}
	}
}

func TestProxyWebSocketBridgeRelaysBytes(t *testing.T) {
	tcpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpListener.Close()

	go func() {
		conn, err := tcpListener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(conn, conn)
	}()

	_, port, err := net.SplitHostPort(tcpListener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	meta := runningSession()
	meta.VNC.Host = "127.0.0.1"
	meta.VNC.Port = mustAtoi(t, port)
	server := httptest.NewServer(console.NewProxyWithOptions(lookup{"sess-1": meta}, console.ProxyOptions{Now: fixedNow}).Handler())
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/session/sess-1/ws?token=secret"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Dial returned error: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")

	if err := conn.Write(ctx, websocket.MessageBinary, []byte("ping")); err != nil {
		t.Fatalf("websocket write returned error: %v", err)
	}
	typ, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("websocket read returned error: %v", err)
	}
	if typ != websocket.MessageBinary || string(data) != "ping" {
		t.Fatalf("echo = (%v, %q), want binary ping", typ, data)
	}
}

func TestNewProxyAcceptsValidTokenWithMinimalMetadata(t *testing.T) {
	proxy := console.NewProxy(lookup{
		"sess-1": {
			ID:  "sess-1",
			Web: session.WebInfo{Token: "secret"},
		},
	})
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

func TestProxyRejectsStoppedSessionToken(t *testing.T) {
	meta := runningSession()
	meta.Status = session.StatusStopped
	proxy := console.NewProxyWithOptions(lookup{"sess-1": meta}, console.ProxyOptions{Now: fixedNow})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestProxyRejectsExpiredSessionToken(t *testing.T) {
	meta := runningSession()
	meta.ExpiresAt = fixedNow().Add(-time.Minute)
	proxy := console.NewProxyWithOptions(lookup{"sess-1": meta}, console.ProxyOptions{Now: fixedNow})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestProxyRejectsUnexpectedNestedPath(t *testing.T) {
	proxy := console.NewProxyWithOptions(lookup{"sess-1": runningSession()}, console.ProxyOptions{Now: fixedNow})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1/extra?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestProxyReturnsServerErrorWhenAuditWriteFails(t *testing.T) {
	audits := &recordingAudit{err: errors.New("audit failed")}
	proxy := console.NewProxyWithOptions(lookup{"sess-1": runningSession()}, console.ProxyOptions{Now: fixedNow, Audit: audits})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestNewProxyDefaultsAuditWriterAndClock(t *testing.T) {
	meta := runningSession()
	meta.ExpiresAt = time.Now().UTC().Add(time.Hour)
	proxy := console.NewProxy(lookup{"sess-1": meta})
	req := httptest.NewRequest(http.MethodGet, "/session/sess-1?token=secret", nil)
	rec := httptest.NewRecorder()

	proxy.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
}

func mustAtoi(t *testing.T, value string) int {
	t.Helper()
	var out int
	if _, err := fmt.Sscanf(value, "%d", &out); err != nil {
		t.Fatalf("parse port %q: %v", value, err)
	}
	return out
}
