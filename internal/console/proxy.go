package console

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/coder/websocket"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type TokenLookup interface {
	LookupSession(id string) (session.Metadata, bool)
}

type Proxy struct {
	lookup TokenLookup
}

func NewProxy(lookup TokenLookup) *Proxy {
	return &Proxy{lookup: lookup}
}

func (p *Proxy) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/session/", p.handleSession)
	return mux
}

func (p *Proxy) handleSession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/session/")
	id = strings.TrimSuffix(id, "/ws")
	meta, ok := p.lookup.LookupSession(id)
	if !ok || r.URL.Query().Get("token") == "" || r.URL.Query().Get("token") != meta.Web.Token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/ws") {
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
