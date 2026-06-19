package cli_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/cli"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeClient struct{}

func (fakeClient) Inventory(ctx context.Context) (inventory.HostInventory, error) {
	return inventory.HostInventory{KVMAvailable: true, Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}, nil
}

func (fakeClient) CreateSession(ctx context.Context, req session.Request) (session.Metadata, error) {
	return session.Metadata{
		ID:        "sess-1",
		Status:    session.StatusRunning,
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(time.Hour),
		VNC:       session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
		Web:       session.WebInfo{URL: "http://127.0.0.1:6080/session/sess-1?token=tok"},
	}, nil
}

func (fakeClient) InspectSession(ctx context.Context, id string) (session.Metadata, error) {
	return session.Metadata{ID: id, Status: session.StatusRunning}, nil
}

func (fakeClient) StopSession(ctx context.Context, id string) (session.Metadata, error) {
	return session.Metadata{ID: id, Status: session.StatusStopped}, nil
}

func TestInventoryCommandPrintsDisks(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(fakeClient{}, &out, &out)
	code := app.Run(context.Background(), []string{"open-vkvm", "inventory"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output %s", code, out.String())
	}
	if !strings.Contains(out.String(), "/dev/sdb") {
		t.Fatalf("output %q does not contain /dev/sdb", out.String())
	}
}

func TestCreateCommandPrintsVNCAndWebDetails(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(fakeClient{}, &out, &out)
	code := app.Run(context.Background(), []string{"open-vkvm", "session", "create", "--rescue-image", "/tmp/rescue.iso", "--disk", "/dev/sdb"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output %s", code, out.String())
	}
	output := out.String()
	if !strings.Contains(output, "127.0.0.1:5901") || !strings.Contains(output, "http://127.0.0.1:6080/session/sess-1") {
		t.Fatalf("output %q missing console details", output)
	}
}
