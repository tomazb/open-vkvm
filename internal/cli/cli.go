package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type Client interface {
	Inventory(context.Context) (inventory.HostInventory, error)
	CreateSession(context.Context, session.Request) (session.Metadata, error)
	InspectSession(context.Context, string) (session.Metadata, error)
	StopSession(context.Context, string) (session.Metadata, error)
}

type App struct {
	client Client
	stdout io.Writer
	stderr io.Writer
}

func New(client Client, stdout io.Writer, stderr io.Writer) *App {
	return &App{client: client, stdout: stdout, stderr: stderr}
}

func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(a.stderr, "usage: open-vkvm inventory|session")
		return 2
	}

	switch args[1] {
	case "inventory":
		return a.inventory(ctx)
	case "session":
		return a.session(ctx, args[2:])
	default:
		fmt.Fprintf(a.stderr, "unknown command %q\n", args[1])
		return 2
	}
}

func (a *App) inventory(ctx context.Context) int {
	inv, err := a.client.Inventory(ctx)
	if err != nil {
		fmt.Fprintln(a.stderr, err)
		return 1
	}

	fmt.Fprintf(a.stdout, "KVM available: %v\n", inv.KVMAvailable)
	for _, disk := range inv.Disks {
		printDisk(a.stdout, disk, "")
	}
	return 0
}

func (a *App) session(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(a.stderr, "usage: open-vkvm session create|inspect|stop")
		return 2
	}

	switch args[0] {
	case "create":
		return a.create(ctx, args[1:])
	case "inspect":
		if len(args) != 2 {
			fmt.Fprintln(a.stderr, "usage: open-vkvm session inspect <id>")
			return 2
		}
		meta, err := a.client.InspectSession(ctx, args[1])
		if err != nil {
			fmt.Fprintln(a.stderr, err)
			return 1
		}
		fmt.Fprintf(a.stdout, "%s %s\n", meta.ID, meta.Status)
		return 0
	case "stop":
		if len(args) != 2 {
			fmt.Fprintln(a.stderr, "usage: open-vkvm session stop <id>")
			return 2
		}
		meta, err := a.client.StopSession(ctx, args[1])
		if err != nil {
			fmt.Fprintln(a.stderr, err)
			return 1
		}
		fmt.Fprintf(a.stdout, "%s %s\n", meta.ID, meta.Status)
		return 0
	default:
		fmt.Fprintf(a.stderr, "unknown session command %q\n", args[0])
		return 2
	}
}

func (a *App) create(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("create", flag.ContinueOnError)
	fs.SetOutput(a.stderr)

	rescueImage := fs.String("rescue-image", "", "rescue ISO path")
	ttl := fs.Int("ttl", 3600, "session TTL seconds")
	var readOnlyDisks diskFlags
	var writableDisks diskFlags
	fs.Var(&readOnlyDisks, "disk", "disk path; repeat for multiple disks")
	fs.Var(&writableDisks, "writable-disk", "writable disk path; repeat for multiple disks")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(a.stderr, "unexpected trailing arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}

	req := session.Request{
		RescueImage: *rescueImage,
		TTLSeconds:  *ttl,
		Console:     session.ConsoleBoth,
		Network:     session.NetworkUser,
	}
	for _, disk := range readOnlyDisks {
		req.Disks = append(req.Disks, session.DiskRequest{Path: disk, Mode: session.DiskReadOnly})
	}
	for _, disk := range writableDisks {
		req.Disks = append(req.Disks, session.DiskRequest{Path: disk, Mode: session.DiskWritable})
	}

	meta, err := a.client.CreateSession(ctx, req)
	if err != nil {
		fmt.Fprintln(a.stderr, err)
		return 1
	}

	fmt.Fprintf(a.stdout, "Session: %s\nVNC: %s:%d\nVNC password: %s\nBrowser: %s\n", meta.ID, meta.VNC.Host, meta.VNC.Port, meta.VNC.Password, meta.Web.URL)
	return 0
}

type diskFlags []string

func (d *diskFlags) String() string {
	return strings.Join(*d, ",")
}

func (d *diskFlags) Set(value string) error {
	*d = append(*d, value)
	return nil
}

func printDisk(out io.Writer, disk inventory.Disk, indent string) {
	fmt.Fprintf(out, "%s%s %s mounted=%q root=%v\n", indent, disk.Path, disk.Type, disk.Mountpoint, disk.IsRoot)
	for _, child := range disk.Children {
		printDisk(out, child, indent+"  ")
	}
}
