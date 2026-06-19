package console

import (
	"context"
	"encoding/json"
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
	Now            func() time.Time
	Audit          audit.Writer
	NoVNCModuleURL string
}

type Proxy struct {
	lookup TokenLookup
	now    func() time.Time
	audit  audit.Writer
	module string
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
	if options.NoVNCModuleURL == "" {
		options.NoVNCModuleURL = "https://cdn.jsdelivr.net/npm/@novnc/novnc/core/rfb.js"
	}
	return &Proxy{lookup: lookup, now: options.Now, audit: options.Audit, module: options.NoVNCModuleURL}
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
	wsPath := fmt.Sprintf("/session/%s/ws?token=%s", id, meta.Web.Token)
	fmt.Fprintf(w, `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>open-vKVM %s</title>
<style>
html, body { height: 100%%; margin: 0; background: #111; color: #eee; font-family: system-ui, sans-serif; }
#screen { height: calc(100%% - 2rem); }
#status { height: 2rem; line-height: 2rem; padding: 0 .75rem; background: #202020; font-size: .875rem; }
</style>
</head>
<body>
<div id="screen"></div>
<div id="status">Connecting...</div>
<script type="module">
const status = document.getElementById("status");
const screen = document.getElementById("screen");
const moduleURL = %s;
const wsPath = %s;
const password = %s;
const wsURL = (location.protocol === "https:" ? "wss:" : "ws:") + "//" + location.host + wsPath;
try {
  const module = await import(moduleURL);
  const RFB = module.default || module.RFB;
  const rfb = new RFB(screen, wsURL, { credentials: { password } });
  rfb.addEventListener("connect", () => { status.textContent = "Connected"; });
  rfb.addEventListener("disconnect", event => {
    status.textContent = event.detail && event.detail.clean ? "Disconnected" : "Connection lost";
  });
  rfb.addEventListener("credentialsrequired", () => { status.textContent = "Credentials required"; });
} catch (err) {
  status.textContent = "Console load failed: " + (err.message || err);
}
</script>
</body>
</html>`, id, jsString(p.module), jsString(wsPath), jsString(meta.VNC.Password))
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

func jsString(value string) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(raw)
}
