package main

import (
	"context"
	"flag"
	"os"

	"github.com/open-vkvm/open-vkvm/internal/api"
	"github.com/open-vkvm/open-vkvm/internal/cli"
)

func main() {
	socketPath := flag.String("socket", "/run/open-vkvm/agent.sock", "agent Unix socket")
	flag.Parse()

	client := api.NewClient(*socketPath)
	app := cli.New(client, os.Stdout, os.Stderr)
	args := append([]string{os.Args[0]}, flag.Args()...)
	os.Exit(app.Run(context.Background(), args))
}
