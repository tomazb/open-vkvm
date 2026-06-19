package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/agent"
	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/audit"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/runner"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

func main() {
	socketPath := flag.String("socket", "/run/open-vkvm/agent.sock", "Unix socket path")
	stateDir := flag.String("state-dir", "/run/open-vkvm/sessions", "session state directory")
	expireInterval := flag.Duration("expire-interval", 30*time.Second, "session expiry sweep interval")
	flag.Parse()

	listener, err := api.ListenUnix(*socketPath)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	store := session.NewFileStore(*stateDir)
	qemu := runner.NewQEMURunner("qemu-system-x86_64")
	manager := session.NewManager(store, qemu, session.ManagerConfig{Audit: audit.NewJSONWriter(os.Stdout)})
	svc := agent.NewService(inventory.NewCollector(), manager)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agent.RunExpiryLoop(ctx, manager, *expireInterval, log.Default())

	server := &http.Server{
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	fmt.Printf("open-vkvm-agent listening on %s\n", *socketPath)
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	cancel()
	_ = server.Shutdown(context.Background())
}
