package console

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type TokenLookup interface {
	LookupSession(id string) (session.Metadata, bool)
}

type ProxyOptions struct {
	Now   func() time.Time
	Audit audit.Writer
}

type Proxy struct {
	lookup TokenLookup
	now    func() time.Time
	audit  audit.Writer
}

func NewProxy(lookup TokenLookup) *Proxy {
	return NewProxyWithOptions(lookup, ProxyOptions{})
}

func NewProxyWithOptions(lookup TokenLookup, options ProxyOptions) *Proxy {
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	if options.Audit == nil {
		options.Audit = audit.NewJSONWriter(io.Discard)
	}
	return &Proxy{lookup: lookup, now: options.Now, audit: options.Audit}
}

func (p *Proxy) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/session/", p.handleSession)
	return mux
}

func (p *Proxy) handleSession(w http.ResponseWriter, r *http.Request) {
	id, isWebsocket, ok := parseSessionPath(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}

	meta, ok := p.lookup.LookupSession(id)
	if !ok || !p.authorized(meta, r.URL.Query().Get("token")) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := p.audit.Write(audit.Event{
		Time:      p.now(),
		Type:      "console.token.use",
		SessionID: id,
		Message:   "console token accepted",
		Fields: map[string]string{
			"path": r.URL.Path,
		},
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if isWebsocket {
		p.bridgeVNC(w, r, meta)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html>
<html>
<head><meta charset="utf-8"><title>open-vKVM %s</title></head>
<body>
<div id="screen">open-vKVM browser console for %s</div>
<script>
window.OPEN_VKVM_SESSION = %q;
window.OPEN_VKVM_WS = "/session/%s/ws?token=%s";
</script>
</body>
</html>`, id, id, id, id, meta.Web.Token)
}

func (p *Proxy) authorized(meta session.Metadata, token string) bool {
	if token == "" || token != meta.Web.Token {
		return false
	}
	if meta.Status != "" && meta.Status != session.StatusRunning {
		return false
	}
	if !meta.ExpiresAt.IsZero() && !meta.ExpiresAt.After(p.now()) {
		return false
	}
	return true
}

func parseSessionPath(path string) (id string, isWebsocket bool, ok bool) {
	if !strings.HasPrefix(path, "/session/") {
		return "", false, false
	}
	trimmed := strings.TrimPrefix(path, "/session/")
	if trimmed == "" {
		return "", false, false
	}
	parts := strings.Split(trimmed, "/")
	switch len(parts) {
	case 1:
		if parts[0] == "" {
			return "", false, false
		}
		return parts[0], false, true
	case 2:
		if parts[0] == "" || parts[1] != "ws" {
			return "", false, false
		}
		return parts[0], true, true
	default:
		return "", false, false
	}
}

func (p *Proxy) bridgeVNC(w http.ResponseWriter, r *http.Request, meta session.Metadata) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closed")

	tcp, err := net.Dial("tcp", fmt.Sprintf("%s:%d", meta.VNC.Host, meta.VNC.Port))
	if err != nil {
		conn.Close(websocket.StatusInternalError, err.Error())
		return
	}
	defer tcp.Close()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	done := make(chan struct{}, 2)
	go func() {
		_ = copyWebSocketToTCP(ctx, conn, tcp)
		cancel()
		done <- struct{}{}
	}()
	go func() {
		_ = copyTCPToWebSocket(ctx, conn, tcp)
		cancel()
		done <- struct{}{}
	}()
	<-done
}

func copyWebSocketToTCP(ctx context.Context, conn *websocket.Conn, tcp net.Conn) error {
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		if typ != websocket.MessageBinary && typ != websocket.MessageText {
			continue
		}
		if _, err := tcp.Write(data); err != nil {
			return err
		}
	}
}

func copyTCPToWebSocket(ctx context.Context, conn *websocket.Conn, tcp net.Conn) error {
	buf := make([]byte, 32*1024)
	for {
		n, err := tcp.Read(buf)
		if n > 0 {
			if writeErr := conn.Write(ctx, websocket.MessageBinary, buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
