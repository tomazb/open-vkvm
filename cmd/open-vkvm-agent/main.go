package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/agent"
	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/console"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/runner"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

func main() {
	socketPath := flag.String("socket", "/run/open-vkvm/agent.sock", "Unix socket path")
	stateDir := flag.String("state-dir", "/run/open-vkvm/sessions", "session state directory")
	expireInterval := flag.Duration("expire-interval", 30*time.Second, "session expiry sweep interval")
	consoleAddr := flag.String("console-addr", "127.0.0.1:6080", "browser console TCP listen address")
	webBase := flag.String("web-base", "http://127.0.0.1:6080", "browser console base URL advertised to clients")
	noVNCModule := flag.String("novnc-module", "https://cdn.jsdelivr.net/npm/@novnc/novnc/core/rfb.js", "noVNC RFB ES module URL")
	flag.Parse()

	listener, err := api.ListenUnix(*socketPath)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	consoleListener, err := net.Listen("tcp", *consoleAddr)
	if err != nil {
		log.Fatal(err)
	}
	defer consoleListener.Close()

	auditWriter := audit.NewJSONWriter(os.Stdout)
	store := session.NewFileStore(*stateDir)
	qemu := runner.NewQEMURunner("qemu-system-x86_64")
	manager := session.NewManager(store, qemu, session.ManagerConfig{Audit: auditWriter, WebBase: *webBase})
	svc := agent.NewServiceWithOptions(inventory.NewCollector(), manager, agent.ServiceOptions{Audit: auditWriter})
	consoleProxy := console.NewProxyWithOptions(manager, console.ProxyOptions{Audit: auditWriter, NoVNCModuleURL: *noVNCModule})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agent.RunExpiryLoop(ctx, manager, *expireInterval, log.Default())
	go agent.RunExitLoop(ctx, manager, qemu.Events(), log.Default())

	apiServer := &http.Server{
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	consoleServer := &http.Server{
		Handler:           consoleProxy.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 2)
	go func() {
		errCh <- apiServer.Serve(listener)
	}()
	go func() {
		errCh <- consoleServer.Serve(consoleListener)
	}()

	fmt.Printf("open-vkvm-agent listening on %s\n", *socketPath)
	fmt.Printf("open-vKVM browser console listening on http://%s\n", *consoleAddr)
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	cancel()
	_ = apiServer.Shutdown(context.Background())
	_ = consoleServer.Shutdown(context.Background())
}
