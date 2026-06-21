package cli_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/cli"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeClient struct {
	createReq   session.Request
	createErr   error
	inspectMeta session.Metadata
	inspectErr  error
	stopMeta    session.Metadata
	stopErr     error
}

func (fakeClient) Inventory(ctx context.Context) (inventory.HostInventory, error) {
	return inventory.HostInventory{KVMAvailable: true, Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}, nil
}

func (c *fakeClient) CreateSession(ctx context.Context, req session.Request) (session.Metadata, error) {
	c.createReq = req
	if c.createErr != nil {
		return session.Metadata{}, c.createErr
	}
	return session.Metadata{
		ID:        "sess-1",
		Status:    session.StatusRunning,
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(time.Hour),
		VNC:       session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
		Web:       session.WebInfo{URL: "http://127.0.0.1:6080/session/sess-1?token=tok"},
	}, nil
}

func (c *fakeClient) InspectSession(ctx context.Context, id string) (session.Metadata, error) {
	if c.inspectErr != nil {
		return session.Metadata{}, c.inspectErr
	}
	if c.inspectMeta.ID != "" {
		return c.inspectMeta, nil
	}
	return session.Metadata{ID: id, Status: session.StatusRunning}, nil
}

func (c *fakeClient) StopSession(ctx context.Context, id string) (session.Metadata, error) {
	if c.stopErr != nil {
		return session.Metadata{}, c.stopErr
	}
	if c.stopMeta.ID != "" {
		return c.stopMeta, nil
	}
	return session.Metadata{ID: id, Status: session.StatusStopped}, nil
}

func TestInventoryCommandPrintsDisks(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(&fakeClient{}, &out, &out)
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
	client := &fakeClient{}
	app := cli.New(client, &out, &out)
	code := app.Run(context.Background(), []string{"open-vkvm", "session", "create", "--rescue-image", "/tmp/rescue.iso", "--disk", "/dev/sdb"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output %s", code, out.String())
	}
	if len(client.createReq.Disks) != 1 || client.createReq.Disks[0].Mode != session.DiskReadOnly {
		t.Fatalf("CreateSession disks = %#v, want one read-only disk", client.createReq.Disks)
	}
	output := out.String()
	if !strings.Contains(output, "127.0.0.1:5901") || !strings.Contains(output, "http://127.0.0.1:6080/session/sess-1") {
		t.Fatalf("output %q missing console details", output)
	}
}

func TestCreateCommandMapsWritableDiskFlagToWritableMode(t *testing.T) {
	var out bytes.Buffer
	client := &fakeClient{}
	app := cli.New(client, &out, &out)

	code := app.Run(context.Background(), []string{
		"open-vkvm", "session", "create",
		"--rescue-image", "/tmp/rescue.iso",
		"--disk", "/dev/sdb",
		"--writable-disk", "/dev/sdc",
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output %s", code, out.String())
	}
	if len(client.createReq.Disks) != 2 {
		t.Fatalf("CreateSession disks = %#v, want two disks", client.createReq.Disks)
	}
	if got := client.createReq.Disks[0]; got.Path != "/dev/sdb" || got.Mode != session.DiskReadOnly {
		t.Fatalf("first disk = %#v, want /dev/sdb read-only", got)
	}
	if got := client.createReq.Disks[1]; got.Path != "/dev/sdc" || got.Mode != session.DiskWritable {
		t.Fatalf("second disk = %#v, want /dev/sdc writable", got)
	}
}

func TestCreateCommandRejectsTrailingPositionalArgs(t *testing.T) {
	var out bytes.Buffer
	client := &fakeClient{}
	app := cli.New(client, &out, &out)

	code := app.Run(context.Background(), []string{
		"open-vkvm", "session", "create",
		"--rescue-image", "/tmp/rescue.iso",
		"--disk", "/dev/sdb",
		"unexpected",
	})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2; output %s", code, out.String())
	}
	if !strings.Contains(out.String(), "unexpected trailing arguments") {
		t.Fatalf("output %q missing trailing-argument error", out.String())
	}
}

func TestCreateCommandReturnsUsageForFlagParseError(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(&fakeClient{}, &out, &out)

	code := app.Run(context.Background(), []string{"open-vkvm", "session", "create", "--ttl", "bad"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2; output %s", code, out.String())
	}
	if !strings.Contains(out.String(), "invalid value") {
		t.Fatalf("output %q missing parse error", out.String())
	}
}

func TestCreateCommandReturnsClientError(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(&fakeClient{createErr: errors.New("create failed")}, &out, &out)

	code := app.Run(context.Background(), []string{"open-vkvm", "session", "create", "--rescue-image", "/tmp/rescue.iso"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output %s", code, out.String())
	}
	if !strings.Contains(out.String(), "create failed") {
		t.Fatalf("output %q missing client error", out.String())
	}
}

func TestInspectCommandPrintsSessionStatus(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(&fakeClient{}, &out, &out)

	code := app.Run(context.Background(), []string{"open-vkvm", "session", "inspect", "sess-9"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output %s", code, out.String())
	}
	if got := out.String(); !strings.Contains(got, "sess-9 running") {
		t.Fatalf("output %q missing inspect result", got)
	}
}

func TestStopCommandPrintsSessionStatus(t *testing.T) {
	var out bytes.Buffer
	app := cli.New(&fakeClient{}, &out, &out)

	code := app.Run(context.Background(), []string{"open-vkvm", "session", "stop", "sess-9"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output %s", code, out.String())
	}
	if got := out.String(); !strings.Contains(got, "sess-9 stopped") {
		t.Fatalf("output %q missing stop result", got)
	}
}
