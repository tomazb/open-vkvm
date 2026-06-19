# open-vKVM Local MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Stage 1 local MVP: a Go CLI and privileged host agent that create, inspect, and stop local QEMU rescue sessions with read-only disk passthrough by default, generated console credentials, TTL cleanup, browser console access, and structured audit logs.

**Architecture:** The local host agent owns inventory, policy validation, session state, QEMU lifecycle, console credentials, and cleanup. The CLI talks to the agent over an HTTP API on a Unix socket. Direct QEMU process management is hidden behind a runner interface so a second backend can be added without changing the CLI or agent API.

**Tech Stack:** Go 1.24 or newer, Linux, QEMU/KVM, standard library for CLI/API/process/state handling, `github.com/coder/websocket` for the browser console WebSocket bridge.

## Global Constraints

- The initial implementation uses Go.
- Expected binaries: `open-vkvm` and `open-vkvm-agent`.
- `open-vkvm-control-plane` is out of scope for this plan.
- The target host platform is Linux with QEMU/KVM.
- The first implementation uses direct QEMU process management and Linux host inventory sources.
- Cross-platform support is out of scope.
- Local mode talks to the agent over a Unix socket with root/admin access.
- Disk passthrough is read-only by default.
- Writable disk passthrough requires explicit opt-in and active-host safety checks.
- Writable repair of a live mounted root/system disk from the active host OS is out of scope.
- Mandatory NIC passthrough is out of scope for the first release.
- A libvirt dependency is out of scope for the first implementation.
- Native VNC and browser console access must use generated credentials.
- Sessions must have enforced TTL cleanup.
- Audit output must be structured JSON lines.

---

## Scope Check

The approved design covers multiple staged systems: local MVP, provider control plane, rescue takeover, overlay mode, libvirt backend, and NIC passthrough. This plan covers only Stage 1 local MVP. Provider-mode APIs, rescue takeover, overlay commit workflows, libvirt, and NIC passthrough need separate plans after this plan lands.

## File Structure

- Create `go.mod`: module definition and dependency declarations.
- Create `cmd/open-vkvm/main.go`: CLI binary entrypoint.
- Create `cmd/open-vkvm-agent/main.go`: agent binary entrypoint.
- Create `internal/cli/cli.go`: argument parsing and command dispatch for `inventory`, `session create`, `session inspect`, and `session stop`.
- Create `internal/api/types.go`: JSON API request/response types shared by CLI and agent.
- Create `internal/api/client.go`: Unix-socket HTTP client used by CLI.
- Create `internal/api/server.go`: Unix-socket listener helper used by agent and tests.
- Create `internal/audit/audit.go`: structured JSON audit writer.
- Create `internal/inventory/types.go`: host inventory data model.
- Create `internal/inventory/lsblk.go`: `lsblk --json` parser.
- Create `internal/inventory/mounts.go`: mount table parser.
- Create `internal/inventory/collector.go`: Linux inventory collector using command and filesystem adapters.
- Create `internal/policy/disk_policy.go`: disk write-mode validator.
- Create `internal/session/types.go`: session request, spec, metadata, status, and token types.
- Create `internal/session/store.go`: JSON-backed session store.
- Create `internal/session/manager.go`: session validation, start, stop, inspect, TTL cleanup, and audit orchestration.
- Create `internal/runner/runner.go`: runner interface and process handle types.
- Create `internal/runner/qemu.go`: direct QEMU command builder and process runner.
- Create `internal/console/proxy.go`: token-aware browser console proxy and VNC WebSocket bridge.
- Create `internal/agent/service.go`: agent service composition and HTTP handler methods.
- Create `internal/inventory/testdata/lsblk/basic.json`: block inventory fixture.
- Create `internal/inventory/testdata/lsblk/holders.json`: holder/mounted-root fixture.
- Create `README.md`: local MVP usage and safety notes.
- Create `docs/dev/local-mvp.md`: developer smoke-test procedure.

## Interfaces To Preserve Across Tasks

```go
package inventory

type Disk struct {
    Name       string   `json:"name"`
    Path       string   `json:"path"`
    Type       string   `json:"type"`
    SizeBytes  uint64   `json:"sizeBytes"`
    ReadOnly   bool     `json:"readOnly"`
    Removable  bool     `json:"removable"`
    Mountpoint string   `json:"mountpoint,omitempty"`
    FSType     string   `json:"fsType,omitempty"`
    UUID       string   `json:"uuid,omitempty"`
    Label      string   `json:"label,omitempty"`
    Parent     string   `json:"parent,omitempty"`
    Children   []Disk   `json:"children,omitempty"`
    Holders    []string `json:"holders,omitempty"`
    IsRoot     bool     `json:"isRoot"`
    IsSwap     bool     `json:"isSwap"`
}

type HostInventory struct {
    Disks        []Disk `json:"disks"`
    KVMAvailable bool   `json:"kvmAvailable"`
    QEMUPath     string `json:"qemuPath,omitempty"`
}
```

```go
package session

type DiskMode string

const (
    DiskReadOnly DiskMode = "read-only"
    DiskWritable DiskMode = "writable"
)

type Request struct {
    RescueImage string        `json:"rescueImage"`
    Disks       []DiskRequest `json:"disks"`
    Console     ConsoleMode   `json:"console"`
    Network     NetworkMode   `json:"network"`
    TTLSeconds  int           `json:"ttlSeconds"`
}

type DiskRequest struct {
    Path string   `json:"path"`
    Mode DiskMode `json:"mode"`
}

type ConsoleMode string

const (
    ConsoleVNC  ConsoleMode = "vnc"
    ConsoleWeb  ConsoleMode = "web"
    ConsoleBoth ConsoleMode = "both"
)

type NetworkMode string

const (
    NetworkUser NetworkMode = "user"
)
```

```go
package runner

type Runner interface {
    Start(ctx context.Context, spec session.Spec) (session.RunHandle, error)
    Stop(ctx context.Context, id string) error
}
```

## Task 1: Go Module And Audit Writer

**Files:**
- Create: `go.mod`
- Create: `internal/audit/audit.go`
- Test: `internal/audit/audit_test.go`

**Interfaces:**
- Produces: `audit.Writer`, `audit.Event`, `audit.NewJSONWriter(io.Writer)`

- [ ] **Step 1: Write the failing audit test**

Create `internal/audit/audit_test.go`:

```go
package audit_test

import (
    "bytes"
    "encoding/json"
    "testing"
    "time"

    "github.com/open-vkvm/open-vkvm/internal/audit"
)

func TestJSONWriterWritesStructuredEvent(t *testing.T) {
    var buf bytes.Buffer
    writer := audit.NewJSONWriter(&buf)
    at := time.Date(2026, 6, 19, 10, 30, 0, 0, time.UTC)

    err := writer.Write(audit.Event{
        Time:      at,
        Type:      "session.start",
        SessionID: "sess-123",
        Message:   "session started",
        Fields: map[string]string{
            "disk": "/dev/sda",
            "mode": "read-only",
        },
    })
    if err != nil {
        t.Fatalf("Write returned error: %v", err)
    }

    var got map[string]any
    if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
        t.Fatalf("audit output is not JSON: %v", err)
    }
    if got["type"] != "session.start" {
        t.Fatalf("type = %v, want session.start", got["type"])
    }
    if got["sessionId"] != "sess-123" {
        t.Fatalf("sessionId = %v, want sess-123", got["sessionId"])
    }
    fields := got["fields"].(map[string]any)
    if fields["mode"] != "read-only" {
        t.Fatalf("fields.mode = %v, want read-only", fields["mode"])
    }
}
```

- [ ] **Step 2: Run the failing test**

Run: `go test ./internal/audit`

Expected: FAIL with an import or undefined package error because `internal/audit` does not exist.

- [ ] **Step 3: Add module and shared API/audit code**

Create `go.mod`:

```go
module github.com/open-vkvm/open-vkvm

go 1.24

require github.com/coder/websocket v1.8.14
```

Create `internal/audit/audit.go`:

```go
package audit

import (
    "encoding/json"
    "io"
    "sync"
    "time"
)

type Event struct {
    Time      time.Time         `json:"time"`
    Type      string            `json:"type"`
    SessionID string            `json:"sessionId,omitempty"`
    Message   string            `json:"message"`
    Fields    map[string]string `json:"fields,omitempty"`
}

type Writer interface {
    Write(Event) error
}

type JSONWriter struct {
    mu  sync.Mutex
    out io.Writer
}

func NewJSONWriter(out io.Writer) *JSONWriter {
    return &JSONWriter{out: out}
}

func (w *JSONWriter) Write(event Event) error {
    w.mu.Lock()
    defer w.mu.Unlock()
    if event.Time.IsZero() {
        event.Time = time.Now().UTC()
    }
    encoded, err := json.Marshal(event)
    if err != nil {
        return err
    }
    encoded = append(encoded, '\n')
    _, err = w.out.Write(encoded)
    return err
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/audit`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add go.mod internal/audit/audit.go internal/audit/audit_test.go
git commit -m "feat: add audit primitives"
```

## Task 2: Inventory Model, lsblk Parser, Mount Parser, And Linux Collector

**Files:**
- Create: `internal/inventory/types.go`
- Create: `internal/inventory/lsblk.go`
- Create: `internal/inventory/mounts.go`
- Create: `internal/inventory/collector.go`
- Create: `internal/inventory/lsblk_test.go`
- Create: `internal/inventory/mounts_test.go`
- Create: `internal/inventory/testdata/lsblk/basic.json`
- Create: `internal/inventory/testdata/lsblk/holders.json`

**Interfaces:**
- Produces: `inventory.HostInventory`, `inventory.Disk`
- Produces: `inventory.ParseLSBLKJSON([]byte) ([]inventory.Disk, error)`
- Produces: `inventory.ParseMountInfo(io.Reader) (map[string]string, error)`
- Produces: `inventory.Collector.Collect(context.Context) (inventory.HostInventory, error)`

- [ ] **Step 1: Write failing parser tests and fixtures**

Create `internal/inventory/testdata/lsblk/basic.json`:

```json
{
  "blockdevices": [
    {
      "name": "sda",
      "path": "/dev/sda",
      "type": "disk",
      "size": 10737418240,
      "ro": false,
      "rm": false,
      "children": [
        {
          "name": "sda1",
          "path": "/dev/sda1",
          "type": "part",
          "size": 10736369664,
          "ro": false,
          "rm": false,
          "mountpoint": "/",
          "fstype": "ext4",
          "uuid": "root-uuid",
          "label": "rootfs"
        }
      ]
    }
  ]
}
```

Create `internal/inventory/testdata/lsblk/holders.json`:

```json
{
  "blockdevices": [
    {
      "name": "nvme0n1",
      "path": "/dev/nvme0n1",
      "type": "disk",
      "size": 21474836480,
      "ro": false,
      "rm": false,
      "children": [
        {
          "name": "nvme0n1p2",
          "path": "/dev/nvme0n1p2",
          "type": "part",
          "size": 21473787904,
          "ro": false,
          "rm": false,
          "children": [
            {
              "name": "cryptroot",
              "path": "/dev/mapper/cryptroot",
              "type": "crypt",
              "size": 21472739328,
              "ro": false,
              "rm": false,
              "mountpoint": "/"
            }
          ]
        }
      ]
    }
  ]
}
```

Create `internal/inventory/lsblk_test.go`:

```go
package inventory_test

import (
    "os"
    "testing"

    "github.com/open-vkvm/open-vkvm/internal/inventory"
)

func TestParseLSBLKJSONMarksRootChild(t *testing.T) {
    raw, err := os.ReadFile("testdata/lsblk/basic.json")
    if err != nil {
        t.Fatal(err)
    }

    disks, err := inventory.ParseLSBLKJSON(raw)
    if err != nil {
        t.Fatalf("ParseLSBLKJSON returned error: %v", err)
    }
    if len(disks) != 1 {
        t.Fatalf("len(disks) = %d, want 1", len(disks))
    }
    child := disks[0].Children[0]
    if child.Path != "/dev/sda1" {
        t.Fatalf("child path = %s, want /dev/sda1", child.Path)
    }
    if !child.IsRoot {
        t.Fatalf("child IsRoot = false, want true")
    }
}

func TestParseLSBLKJSONTracksHolderRelationship(t *testing.T) {
    raw, err := os.ReadFile("testdata/lsblk/holders.json")
    if err != nil {
        t.Fatal(err)
    }

    disks, err := inventory.ParseLSBLKJSON(raw)
    if err != nil {
        t.Fatalf("ParseLSBLKJSON returned error: %v", err)
    }
    part := disks[0].Children[0]
    if len(part.Holders) != 1 || part.Holders[0] != "/dev/mapper/cryptroot" {
        t.Fatalf("holders = %#v, want /dev/mapper/cryptroot", part.Holders)
    }
}
```

Create `internal/inventory/mounts_test.go`:

```go
package inventory_test

import (
    "strings"
    "testing"

    "github.com/open-vkvm/open-vkvm/internal/inventory"
)

func TestParseMountInfoReturnsDeviceToMountpoint(t *testing.T) {
    input := "34 23 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n" +
        "35 23 0:27 / /run rw,nosuid,nodev - tmpfs tmpfs rw\n"

    mounts, err := inventory.ParseMountInfo(strings.NewReader(input))
    if err != nil {
        t.Fatalf("ParseMountInfo returned error: %v", err)
    }
    if mounts["/dev/sda1"] != "/" {
        t.Fatalf("mount for /dev/sda1 = %q, want /", mounts["/dev/sda1"])
    }
}
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/inventory`

Expected: FAIL with undefined package, type, or function errors.

- [ ] **Step 3: Add inventory implementation**

Create `internal/inventory/types.go`:

```go
package inventory

type Disk struct {
    Name       string   `json:"name"`
    Path       string   `json:"path"`
    Type       string   `json:"type"`
    SizeBytes  uint64   `json:"sizeBytes"`
    ReadOnly   bool     `json:"readOnly"`
    Removable  bool     `json:"removable"`
    Mountpoint string   `json:"mountpoint,omitempty"`
    FSType     string   `json:"fsType,omitempty"`
    UUID       string   `json:"uuid,omitempty"`
    Label      string   `json:"label,omitempty"`
    Parent     string   `json:"parent,omitempty"`
    Children   []Disk   `json:"children,omitempty"`
    Holders    []string `json:"holders,omitempty"`
    IsRoot     bool     `json:"isRoot"`
    IsSwap     bool     `json:"isSwap"`
}

type HostInventory struct {
    Disks        []Disk `json:"disks"`
    KVMAvailable bool   `json:"kvmAvailable"`
    QEMUPath     string `json:"qemuPath,omitempty"`
}
```

Create `internal/inventory/lsblk.go`:

```go
package inventory

import "encoding/json"

type lsblkDocument struct {
    BlockDevices []lsblkDevice `json:"blockdevices"`
}

type lsblkDevice struct {
    Name       string        `json:"name"`
    Path       string        `json:"path"`
    Type       string        `json:"type"`
    Size       uint64        `json:"size"`
    ReadOnly   bool          `json:"ro"`
    Removable  bool          `json:"rm"`
    Mountpoint string        `json:"mountpoint"`
    FSType     string        `json:"fstype"`
    UUID       string        `json:"uuid"`
    Label      string        `json:"label"`
    Children   []lsblkDevice `json:"children"`
}

func ParseLSBLKJSON(raw []byte) ([]Disk, error) {
    var doc lsblkDocument
    if err := json.Unmarshal(raw, &doc); err != nil {
        return nil, err
    }
    disks := make([]Disk, 0, len(doc.BlockDevices))
    for _, dev := range doc.BlockDevices {
        disks = append(disks, convertDevice(dev, ""))
    }
    return disks, nil
}

func convertDevice(dev lsblkDevice, parent string) Disk {
    disk := Disk{
        Name:       dev.Name,
        Path:       dev.Path,
        Type:       dev.Type,
        SizeBytes:  dev.Size,
        ReadOnly:   dev.ReadOnly,
        Removable:  dev.Removable,
        Mountpoint: dev.Mountpoint,
        FSType:     dev.FSType,
        UUID:       dev.UUID,
        Label:      dev.Label,
        Parent:     parent,
        IsRoot:     dev.Mountpoint == "/",
        IsSwap:     dev.FSType == "swap",
    }
    for _, child := range dev.Children {
        converted := convertDevice(child, dev.Path)
        disk.Children = append(disk.Children, converted)
        disk.Holders = append(disk.Holders, converted.Path)
    }
    return disk
}
```

Create `internal/inventory/mounts.go`:

```go
package inventory

import (
    "bufio"
    "io"
    "strings"
)

func ParseMountInfo(r io.Reader) (map[string]string, error) {
    mounts := map[string]string{}
    scanner := bufio.NewScanner(r)
    for scanner.Scan() {
        fields := strings.Fields(scanner.Text())
        separator := -1
        for i, field := range fields {
            if field == "-" {
                separator = i
                break
            }
        }
        if separator < 0 || separator+2 >= len(fields) || len(fields) < 5 {
            continue
        }
        mountpoint := fields[4]
        source := fields[separator+2]
        if strings.HasPrefix(source, "/dev/") {
            mounts[source] = mountpoint
        }
    }
    return mounts, scanner.Err()
}
```

Create `internal/inventory/collector.go`:

```go
package inventory

import (
    "context"
    "os"
    "os/exec"
)

type Collector struct {
    LSBLKPath string
    QEMUPath  string
    KVMPath   string
}

func NewCollector() Collector {
    return Collector{
        LSBLKPath: "lsblk",
        QEMUPath:  "qemu-system-x86_64",
        KVMPath:   "/dev/kvm",
    }
}

func (c Collector) Collect(ctx context.Context) (HostInventory, error) {
    lsblkPath := c.LSBLKPath
    if lsblkPath == "" {
        lsblkPath = "lsblk"
    }
    raw, err := exec.CommandContext(ctx, lsblkPath, "--json", "--bytes", "--output", "NAME,PATH,TYPE,SIZE,RO,RM,MOUNTPOINT,FSTYPE,UUID,LABEL").Output()
    if err != nil {
        return HostInventory{}, err
    }
    disks, err := ParseLSBLKJSON(raw)
    if err != nil {
        return HostInventory{}, err
    }
    qemuPath, _ := exec.LookPath(defaultString(c.QEMUPath, "qemu-system-x86_64"))
    _, kvmErr := os.Stat(defaultString(c.KVMPath, "/dev/kvm"))
    return HostInventory{
        Disks:        disks,
        KVMAvailable: kvmErr == nil,
        QEMUPath:     qemuPath,
    }, nil
}

func defaultString(value string, fallback string) string {
    if value == "" {
        return fallback
    }
    return value
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/inventory`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/inventory
git commit -m "feat: add Linux inventory parsing"
```

## Task 3: Disk Write Policy Validator

**Files:**
- Create: `internal/policy/disk_policy.go`
- Test: `internal/policy/disk_policy_test.go`

**Interfaces:**
- Consumes: `inventory.HostInventory`, `inventory.Disk`
- Consumes: `session.DiskMode`, `session.DiskRequest`
- Produces: `policy.ValidateDiskRequests(inv inventory.HostInventory, reqs []session.DiskRequest) ([]session.ValidatedDisk, error)`

- [ ] **Step 1: Write failing policy tests**

Create `internal/policy/disk_policy_test.go`:

```go
package policy_test

import (
    "strings"
    "testing"

    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/policy"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

func TestValidateDiskRequestsDefaultsEmptyModeToReadOnly(t *testing.T) {
    inv := inventory.HostInventory{Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}
    disks, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sdb"}})
    if err != nil {
        t.Fatalf("ValidateDiskRequests returned error: %v", err)
    }
    if disks[0].Mode != session.DiskReadOnly {
        t.Fatalf("mode = %s, want read-only", disks[0].Mode)
    }
}

func TestValidateDiskRequestsRejectsWritableMountedRoot(t *testing.T) {
    inv := inventory.HostInventory{Disks: []inventory.Disk{
        {Path: "/dev/sda", Type: "disk", Children: []inventory.Disk{
            {Path: "/dev/sda1", Type: "part", Mountpoint: "/", IsRoot: true},
        }},
    }}

    _, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sda1", Mode: session.DiskWritable}})
    if err == nil {
        t.Fatalf("expected error for writable mounted root")
    }
    if !strings.Contains(err.Error(), "rescue takeover") {
        t.Fatalf("error = %q, want rescue takeover guidance", err.Error())
    }
}

func TestValidateDiskRequestsAllowsWritableUnmountedNonRoot(t *testing.T) {
    inv := inventory.HostInventory{Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}
    disks, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sdb", Mode: session.DiskWritable}})
    if err != nil {
        t.Fatalf("ValidateDiskRequests returned error: %v", err)
    }
    if disks[0].Mode != session.DiskWritable {
        t.Fatalf("mode = %s, want writable", disks[0].Mode)
    }
}
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/policy`

Expected: FAIL with undefined package or undefined `session.DiskRequest`.

- [ ] **Step 3: Add session disk types and policy implementation**

Create `internal/session/types.go` with the session disk subset:

```go
package session

type DiskMode string

const (
    DiskReadOnly DiskMode = "read-only"
    DiskWritable DiskMode = "writable"
)

type DiskRequest struct {
    Path string   `json:"path"`
    Mode DiskMode `json:"mode"`
}

type ValidatedDisk struct {
    Path string   `json:"path"`
    Mode DiskMode `json:"mode"`
}
```

Create `internal/policy/disk_policy.go`:

```go
package policy

import (
    "fmt"

    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

func ValidateDiskRequests(inv inventory.HostInventory, reqs []session.DiskRequest) ([]session.ValidatedDisk, error) {
    disksByPath := map[string]inventory.Disk{}
    for _, disk := range inv.Disks {
        flattenDisk(disksByPath, disk)
    }

    validated := make([]session.ValidatedDisk, 0, len(reqs))
    for _, req := range reqs {
        disk, ok := disksByPath[req.Path]
        if !ok {
            return nil, fmt.Errorf("disk %s was not found in host inventory", req.Path)
        }
        mode := req.Mode
        if mode == "" {
            mode = session.DiskReadOnly
        }
        if mode != session.DiskReadOnly && mode != session.DiskWritable {
            return nil, fmt.Errorf("disk %s requested unsupported mode %q", req.Path, req.Mode)
        }
        if mode == session.DiskWritable {
            if err := validateWritable(disk); err != nil {
                return nil, err
            }
        }
        validated = append(validated, session.ValidatedDisk{Path: disk.Path, Mode: mode})
    }
    return validated, nil
}

func flattenDisk(out map[string]inventory.Disk, disk inventory.Disk) {
    out[disk.Path] = disk
    for _, child := range disk.Children {
        flattenDisk(out, child)
    }
}

func validateWritable(disk inventory.Disk) error {
    if disk.IsRoot || disk.Mountpoint == "/" {
        return fmt.Errorf("disk %s is the active root disk; use rescue takeover for writable root-disk repair", disk.Path)
    }
    if disk.Mountpoint != "" {
        return fmt.Errorf("disk %s is mounted at %s and cannot be attached writable", disk.Path, disk.Mountpoint)
    }
    if disk.IsSwap || disk.FSType == "swap" {
        return fmt.Errorf("disk %s is active swap and cannot be attached writable", disk.Path)
    }
    if len(disk.Holders) > 0 {
        return fmt.Errorf("disk %s has active holders %v and cannot be attached writable", disk.Path, disk.Holders)
    }
    return nil
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/policy`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/session/types.go internal/policy/disk_policy.go internal/policy/disk_policy_test.go
git commit -m "feat: enforce disk write safety policy"
```

## Task 4: Session Types, Token Generation, JSON Store, And TTL Cleanup

**Files:**
- Modify: `internal/session/types.go`
- Create: `internal/session/store.go`
- Create: `internal/session/manager.go`
- Test: `internal/session/store_test.go`
- Test: `internal/session/manager_test.go`

**Interfaces:**
- Consumes: `policy.ValidateDiskRequests`
- Produces: `session.Request`, `session.Spec`, `session.Metadata`, `session.Store`
- Produces: `session.Manager.Create`, `session.Manager.Inspect`, `session.Manager.Stop`, `session.Manager.Expire`

- [ ] **Step 1: Write failing session store and TTL tests**

Create `internal/session/store_test.go`:

```go
package session_test

import (
    "testing"
    "time"

    "github.com/open-vkvm/open-vkvm/internal/session"
)

func TestFileStoreSavesAndLoadsMetadata(t *testing.T) {
    store := session.NewFileStore(t.TempDir())
    meta := session.Metadata{
        ID:        "sess-1",
        Status:    session.StatusRunning,
        CreatedAt: time.Date(2026, 6, 19, 10, 0, 0, 0, time.UTC),
        ExpiresAt: time.Date(2026, 6, 19, 11, 0, 0, 0, time.UTC),
        VNC:       session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "secret"},
    }
    if err := store.Save(meta); err != nil {
        t.Fatalf("Save returned error: %v", err)
    }
    got, err := store.Load("sess-1")
    if err != nil {
        t.Fatalf("Load returned error: %v", err)
    }
    if got.ID != "sess-1" || got.VNC.Port != 5901 {
        t.Fatalf("loaded metadata = %#v", got)
    }
}
```

Create `internal/session/manager_test.go`:

```go
package session_test

import (
    "context"
    "testing"
    "time"

    "github.com/open-vkvm/open-vkvm/internal/audit"
    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeRunner struct {
    started []session.Spec
    stopped []string
}

type recordingAudit struct {
    events []audit.Event
}

func (r *recordingAudit) Write(event audit.Event) error {
    r.events = append(r.events, event)
    return nil
}

func (r *fakeRunner) Start(ctx context.Context, spec session.Spec) (session.RunHandle, error) {
    r.started = append(r.started, spec)
    return session.RunHandle{SessionID: spec.ID, PID: 42}, nil
}

func (r *fakeRunner) Stop(ctx context.Context, id string) error {
    r.stopped = append(r.stopped, id)
    return nil
}

func TestManagerCreateDefaultsReadOnlyAndGeneratesCredentials(t *testing.T) {
    store := session.NewFileStore(t.TempDir())
    runner := &fakeRunner{}
    audits := &recordingAudit{}
    manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, Audit: audits, CheckRescueImage: checkRescueOK})
    inv := inventory.HostInventory{KVMAvailable: true, QEMUPath: "/usr/bin/qemu-system-x86_64", Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

    meta, err := manager.Create(context.Background(), inv, session.Request{
        RescueImage: "/tmp/rescue.iso",
        Disks:       []session.DiskRequest{{Path: "/dev/sdb"}},
        Console:     session.ConsoleBoth,
        Network:     session.NetworkUser,
        TTLSeconds:  900,
    })
    if err != nil {
        t.Fatalf("Create returned error: %v", err)
    }
    if meta.VNC.Password == "" || meta.Web.Token == "" {
        t.Fatalf("missing generated credentials: %#v", meta)
    }
    if runner.started[0].Disks[0].Mode != session.DiskReadOnly {
        t.Fatalf("disk mode = %s, want read-only", runner.started[0].Disks[0].Mode)
    }
    if len(audits.events) != 1 || audits.events[0].Type != "session.start" {
        t.Fatalf("audit events = %#v, want one session.start", audits.events)
    }
}

func TestManagerExpireStopsExpiredSessions(t *testing.T) {
    store := session.NewFileStore(t.TempDir())
    runner := &fakeRunner{}
    audits := &recordingAudit{}
    manager := session.NewManager(store, runner, session.ManagerConfig{Now: fixedNow, Audit: audits})
    expired := session.Metadata{
        ID:        "sess-expired",
        Status:    session.StatusRunning,
        CreatedAt: fixedNow().Add(-2 * time.Hour),
        ExpiresAt: fixedNow().Add(-1 * time.Hour),
    }
    if err := store.Save(expired); err != nil {
        t.Fatal(err)
    }

    if err := manager.Expire(context.Background()); err != nil {
        t.Fatalf("Expire returned error: %v", err)
    }
    got, err := store.Load("sess-expired")
    if err != nil {
        t.Fatal(err)
    }
    if got.Status != session.StatusExpired {
        t.Fatalf("status = %s, want expired", got.Status)
    }
    if len(runner.stopped) != 1 || runner.stopped[0] != "sess-expired" {
        t.Fatalf("stopped = %#v, want sess-expired", runner.stopped)
    }
    if len(audits.events) != 1 || audits.events[0].Type != "session.expire" {
        t.Fatalf("audit events = %#v, want one session.expire", audits.events)
    }
}

func fixedNow() time.Time {
    return time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
}

func checkRescueOK(path string) error {
    return nil
}
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/session`

Expected: FAIL with undefined `NewFileStore`, `NewManager`, and related types.

- [ ] **Step 3: Expand session implementation**

Replace `internal/session/types.go` with:

```go
package session

import "time"

type DiskMode string

const (
    DiskReadOnly DiskMode = "read-only"
    DiskWritable DiskMode = "writable"
)

type DiskRequest struct {
    Path string   `json:"path"`
    Mode DiskMode `json:"mode"`
}

type ValidatedDisk struct {
    Path string   `json:"path"`
    Mode DiskMode `json:"mode"`
}

type ConsoleMode string

const (
    ConsoleVNC  ConsoleMode = "vnc"
    ConsoleWeb  ConsoleMode = "web"
    ConsoleBoth ConsoleMode = "both"
)

type NetworkMode string

const (
    NetworkUser NetworkMode = "user"
)

type Request struct {
    RescueImage string        `json:"rescueImage"`
    Disks       []DiskRequest `json:"disks"`
    Console     ConsoleMode   `json:"console"`
    Network     NetworkMode   `json:"network"`
    TTLSeconds  int           `json:"ttlSeconds"`
}

type Spec struct {
    ID          string          `json:"id"`
    RescueImage string          `json:"rescueImage"`
    Disks       []ValidatedDisk `json:"disks"`
    Console     ConsoleMode     `json:"console"`
    Network     NetworkMode     `json:"network"`
    VNC         VNCInfo         `json:"vnc"`
    Web         WebInfo         `json:"web"`
    LogPath     string          `json:"logPath"`
    CreatedAt   time.Time       `json:"createdAt"`
    ExpiresAt   time.Time       `json:"expiresAt"`
}

type Status string

const (
    StatusStarting Status = "starting"
    StatusRunning  Status = "running"
    StatusStopped  Status = "stopped"
    StatusExpired  Status = "expired"
    StatusFailed   Status = "failed"
)

type Metadata struct {
    ID        string    `json:"id"`
    Status    Status    `json:"status"`
    CreatedAt time.Time `json:"createdAt"`
    ExpiresAt time.Time `json:"expiresAt"`
    PID       int       `json:"pid,omitempty"`
    LogPath   string    `json:"logPath,omitempty"`
    VNC       VNCInfo   `json:"vnc"`
    Web       WebInfo   `json:"web"`
    Spec      Spec      `json:"spec"`
}

type VNCInfo struct {
    Host     string `json:"host"`
    Port     int    `json:"port"`
    Password string `json:"password,omitempty"`
}

type WebInfo struct {
    URL   string `json:"url"`
    Token string `json:"token,omitempty"`
}

type RunHandle struct {
    SessionID string
    PID       int
}
```

Create `internal/session/store.go`:

```go
package session

import (
    "encoding/json"
    "fmt"
    "os"
    "path/filepath"
)

type Store interface {
    Save(Metadata) error
    Load(id string) (Metadata, error)
    List() ([]Metadata, error)
    Delete(id string) error
}

type FileStore struct {
    root string
}

func NewFileStore(root string) *FileStore {
    return &FileStore{root: root}
}

func (s *FileStore) Save(meta Metadata) error {
    if err := os.MkdirAll(s.root, 0o700); err != nil {
        return err
    }
    raw, err := json.MarshalIndent(meta, "", "  ")
    if err != nil {
        return err
    }
    return os.WriteFile(s.path(meta.ID), raw, 0o600)
}

func (s *FileStore) Load(id string) (Metadata, error) {
    raw, err := os.ReadFile(s.path(id))
    if err != nil {
        return Metadata{}, err
    }
    var meta Metadata
    if err := json.Unmarshal(raw, &meta); err != nil {
        return Metadata{}, err
    }
    return meta, nil
}

func (s *FileStore) List() ([]Metadata, error) {
    entries, err := os.ReadDir(s.root)
    if os.IsNotExist(err) {
        return nil, nil
    }
    if err != nil {
        return nil, err
    }
    var out []Metadata
    for _, entry := range entries {
        if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
            continue
        }
        id := entry.Name()[:len(entry.Name())-len(".json")]
        meta, err := s.Load(id)
        if err != nil {
            return nil, err
        }
        out = append(out, meta)
    }
    return out, nil
}

func (s *FileStore) Delete(id string) error {
    err := os.Remove(s.path(id))
    if os.IsNotExist(err) {
        return nil
    }
    return err
}

func (s *FileStore) path(id string) string {
    return filepath.Join(s.root, fmt.Sprintf("%s.json", id))
}
```

Create `internal/session/manager.go`:

```go
package session

import (
    "context"
    "crypto/rand"
    "encoding/hex"
    "fmt"
    "io"
    "os"
    "path/filepath"
    "time"

    "github.com/open-vkvm/open-vkvm/internal/audit"
    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/policy"
)

type Runner interface {
    Start(context.Context, Spec) (RunHandle, error)
    Stop(context.Context, string) error
}

type ManagerConfig struct {
    Now     func() time.Time
    VNCHost string
    VNCPort int
    WebBase string
    Audit   audit.Writer
    CheckRescueImage func(string) error
    LogDir  string
}

type Manager struct {
    store  Store
    runner Runner
    config ManagerConfig
}

func NewManager(store Store, runner Runner, config ManagerConfig) *Manager {
    if config.Now == nil {
        config.Now = func() time.Time { return time.Now().UTC() }
    }
    if config.VNCHost == "" {
        config.VNCHost = "127.0.0.1"
    }
    if config.VNCPort == 0 {
        config.VNCPort = 5901
    }
    if config.WebBase == "" {
        config.WebBase = "http://127.0.0.1:6080"
    }
    if config.Audit == nil {
        config.Audit = audit.NewJSONWriter(io.Discard)
    }
    if config.CheckRescueImage == nil {
        config.CheckRescueImage = func(path string) error {
            _, err := os.Stat(path)
            return err
        }
    }
    if config.LogDir == "" {
        config.LogDir = "/run/open-vkvm/logs"
    }
    return &Manager{store: store, runner: runner, config: config}
}

func (m *Manager) Create(ctx context.Context, inv inventory.HostInventory, req Request) (Metadata, error) {
    if req.RescueImage == "" {
        return Metadata{}, fmt.Errorf("rescue image is required")
    }
    if err := m.config.CheckRescueImage(req.RescueImage); err != nil {
        return Metadata{}, fmt.Errorf("rescue image %s is not readable: %w", req.RescueImage, err)
    }
    if !inv.KVMAvailable {
        return Metadata{}, fmt.Errorf("KVM is not available on this host")
    }
    if req.TTLSeconds <= 0 {
        req.TTLSeconds = 3600
    }
    if req.Console == "" {
        req.Console = ConsoleBoth
    }
    if req.Network == "" {
        req.Network = NetworkUser
    }
    disks, err := policy.ValidateDiskRequests(inv, req.Disks)
    if err != nil {
        return Metadata{}, err
    }
    now := m.config.Now()
    id := "sess-" + randomHex(8)
    vncPassword := randomHex(12)
    webToken := randomHex(24)
    spec := Spec{
        ID:          id,
        RescueImage: req.RescueImage,
        Disks:       disks,
        Console:     req.Console,
        Network:     req.Network,
        VNC:         VNCInfo{Host: m.config.VNCHost, Port: m.config.VNCPort, Password: vncPassword},
        Web:         WebInfo{URL: fmt.Sprintf("%s/session/%s?token=%s", m.config.WebBase, id, webToken), Token: webToken},
        LogPath:     filepath.Join(m.config.LogDir, id+".log"),
        CreatedAt:   now,
        ExpiresAt:   now.Add(time.Duration(req.TTLSeconds) * time.Second),
    }
    handle, err := m.runner.Start(ctx, spec)
    if err != nil {
        return Metadata{}, err
    }
    meta := Metadata{ID: id, Status: StatusRunning, CreatedAt: spec.CreatedAt, ExpiresAt: spec.ExpiresAt, PID: handle.PID, LogPath: spec.LogPath, VNC: spec.VNC, Web: spec.Web, Spec: spec}
    if err := m.store.Save(meta); err != nil {
        _ = m.runner.Stop(ctx, id)
        return Metadata{}, err
    }
    _ = m.config.Audit.Write(audit.Event{
        Time:      now,
        Type:      "session.start",
        SessionID: id,
        Message:   "session started",
        Fields: map[string]string{
            "rescueImage": req.RescueImage,
            "console":     string(req.Console),
            "network":     string(req.Network),
        },
    })
    return meta, nil
}

func (m *Manager) Inspect(id string) (Metadata, error) {
    return m.store.Load(id)
}

func (m *Manager) Stop(ctx context.Context, id string) (Metadata, error) {
    meta, err := m.store.Load(id)
    if err != nil {
        return Metadata{}, err
    }
    if err := m.runner.Stop(ctx, id); err != nil {
        return Metadata{}, err
    }
    meta.Status = StatusStopped
    if err := m.store.Save(meta); err != nil {
        return Metadata{}, err
    }
    _ = m.config.Audit.Write(audit.Event{
        Time:      m.config.Now(),
        Type:      "session.stop",
        SessionID: id,
        Message:   "session stopped",
    })
    return meta, nil
}

func (m *Manager) Expire(ctx context.Context) error {
    sessions, err := m.store.List()
    if err != nil {
        return err
    }
    now := m.config.Now()
    for _, meta := range sessions {
        if meta.Status == StatusRunning && !meta.ExpiresAt.After(now) {
            _ = m.runner.Stop(ctx, meta.ID)
            meta.Status = StatusExpired
            if err := m.store.Save(meta); err != nil {
                return err
            }
            _ = m.config.Audit.Write(audit.Event{
                Time:      now,
                Type:      "session.expire",
                SessionID: meta.ID,
                Message:   "session expired",
            })
        }
    }
    return nil
}

func randomHex(bytesLen int) string {
    b := make([]byte, bytesLen)
    if _, err := rand.Read(b); err != nil {
        panic(err)
    }
    return hex.EncodeToString(b)
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/session`

Expected: PASS.

- [ ] **Step 5: Run affected package tests**

Run: `go test ./internal/policy ./internal/session`

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/session
git commit -m "feat: add session state and TTL lifecycle"
```

## Task 5: Direct QEMU Command Builder And Runner Interface

**Files:**
- Create: `internal/runner/runner.go`
- Create: `internal/runner/qemu.go`
- Test: `internal/runner/qemu_test.go`

**Interfaces:**
- Consumes: `session.Spec`
- Produces: `runner.Runner`, `runner.QEMURunner`, `runner.BuildQEMUArgs(spec session.Spec) ([]string, error)`
- Produces: adapter so `runner.QEMURunner` satisfies `session.Runner`

- [ ] **Step 1: Write failing QEMU argument tests**

Create `internal/runner/qemu_test.go`:

```go
package runner_test

import (
    "strings"
    "testing"
    "time"

    "github.com/open-vkvm/open-vkvm/internal/runner"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

func TestBuildQEMUArgsUsesReadOnlyDiskPassthrough(t *testing.T) {
    spec := session.Spec{
        ID:          "sess-1",
        RescueImage: "/images/rescue.iso",
        Disks:       []session.ValidatedDisk{{Path: "/dev/sdb", Mode: session.DiskReadOnly}},
        Console:     session.ConsoleBoth,
        Network:     session.NetworkUser,
        VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5901, Password: "pw"},
        CreatedAt:   time.Now(),
        ExpiresAt:   time.Now().Add(time.Hour),
    }

    args, err := runner.BuildQEMUArgs(spec)
    if err != nil {
        t.Fatalf("BuildQEMUArgs returned error: %v", err)
    }
    joined := strings.Join(args, " ")
    required := []string{
        "-enable-kvm",
        "-cdrom /images/rescue.iso",
        "file=/dev/sdb,if=none,id=drive0,format=raw,readonly=on",
        "secret,id=vnc0,data=pw",
        "-vnc 127.0.0.1:1,password-secret=vnc0",
        "restrict=on",
    }
    for _, item := range required {
        if !strings.Contains(joined, item) {
            t.Fatalf("args %q do not contain %q", joined, item)
        }
    }
}

func TestBuildQEMUArgsUsesWritableOnlyWhenValidated(t *testing.T) {
    spec := session.Spec{
        ID:          "sess-1",
        RescueImage: "/images/rescue.iso",
        Disks:       []session.ValidatedDisk{{Path: "/dev/sdb", Mode: session.DiskWritable}},
        Console:     session.ConsoleVNC,
        Network:     session.NetworkUser,
        VNC:         session.VNCInfo{Host: "127.0.0.1", Port: 5902, Password: "pw"},
    }

    args, err := runner.BuildQEMUArgs(spec)
    if err != nil {
        t.Fatalf("BuildQEMUArgs returned error: %v", err)
    }
    joined := strings.Join(args, " ")
    if strings.Contains(joined, "readonly=on") {
        t.Fatalf("writable disk args unexpectedly contain readonly=on: %q", joined)
    }
}
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/runner`

Expected: FAIL with undefined package or function errors.

- [ ] **Step 3: Add runner implementation**

Create `internal/runner/runner.go`:

```go
package runner

import (
    "context"

    "github.com/open-vkvm/open-vkvm/internal/session"
)

type Runner interface {
    Start(context.Context, session.Spec) (session.RunHandle, error)
    Stop(context.Context, string) error
}
```

Create `internal/runner/qemu.go`:

```go
package runner

import (
    "context"
    "fmt"
    "os"
    "os/exec"
    "path/filepath"
    "strconv"
    "sync"

    "github.com/open-vkvm/open-vkvm/internal/session"
)

type QEMURunner struct {
    QEMUPath string
    mu       sync.Mutex
    commands map[string]*exec.Cmd
}

func NewQEMURunner(qemuPath string) *QEMURunner {
    if qemuPath == "" {
        qemuPath = "qemu-system-x86_64"
    }
    return &QEMURunner{QEMUPath: qemuPath, commands: map[string]*exec.Cmd{}}
}

func (r *QEMURunner) Start(ctx context.Context, spec session.Spec) (session.RunHandle, error) {
    args, err := BuildQEMUArgs(spec)
    if err != nil {
        return session.RunHandle{}, err
    }
    logFile, err := openLog(spec.LogPath)
    if err != nil {
        return session.RunHandle{}, err
    }
    cmd := exec.CommandContext(ctx, r.QEMUPath, args...)
    if logFile != nil {
        cmd.Stdout = logFile
        cmd.Stderr = logFile
    }
    if err := cmd.Start(); err != nil {
        if logFile != nil {
            _ = logFile.Close()
        }
        return session.RunHandle{}, err
    }
    go func() {
        _ = cmd.Wait()
        if logFile != nil {
            _ = logFile.Close()
        }
    }()
    r.mu.Lock()
    r.commands[spec.ID] = cmd
    r.mu.Unlock()
    return session.RunHandle{SessionID: spec.ID, PID: cmd.Process.Pid}, nil
}

func (r *QEMURunner) Stop(ctx context.Context, id string) error {
    r.mu.Lock()
    cmd := r.commands[id]
    delete(r.commands, id)
    r.mu.Unlock()
    if cmd == nil || cmd.Process == nil {
        return nil
    }
    return cmd.Process.Kill()
}

func BuildQEMUArgs(spec session.Spec) ([]string, error) {
    if spec.RescueImage == "" {
        return nil, fmt.Errorf("rescue image is required")
    }
    display := spec.VNC.Port - 5900
    if display < 0 {
        return nil, fmt.Errorf("vnc port %d is below 5900", spec.VNC.Port)
    }
    serialTarget := "stdio"
    if spec.LogPath != "" {
        serialTarget = "file:" + spec.LogPath
    }
    args := []string{
        "-machine", "accel=kvm:tcg",
        "-enable-kvm",
        "-m", "1024",
        "-name", spec.ID,
        "-boot", "d",
        "-cdrom", spec.RescueImage,
        "-object", "secret,id=vnc0,data=" + spec.VNC.Password,
        "-vnc", spec.VNC.Host + ":" + strconv.Itoa(display) + ",password-secret=vnc0",
        "-monitor", "none",
        "-serial", serialTarget,
        "-netdev", "user,id=net0,restrict=on",
        "-device", "virtio-net-pci,netdev=net0",
    }
    for i, disk := range spec.Disks {
        opts := fmt.Sprintf("file=%s,if=none,id=drive%d,format=raw", disk.Path, i)
        if disk.Mode == session.DiskReadOnly {
            opts += ",readonly=on"
        }
        args = append(args, "-drive", opts, "-device", fmt.Sprintf("virtio-blk-pci,drive=drive%d", i))
    }
    return args, nil
}

func openLog(path string) (*os.File, error) {
    if path == "" {
        return nil, nil
    }
    if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
        return nil, err
    }
    return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/runner`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/runner
git commit -m "feat: add direct QEMU runner"
```

## Task 6: Agent Service And Unix-Socket HTTP API

**Files:**
- Create: `internal/api/types.go`
- Create: `internal/api/server.go`
- Create: `internal/api/client.go`
- Create: `internal/agent/service.go`
- Create: `cmd/open-vkvm-agent/main.go`
- Test: `internal/agent/service_test.go`
- Test: `internal/api/client_server_test.go`

**Interfaces:**
- Consumes: `inventory.Collector`, `session.Manager`
- Produces: API routes `GET /v1/inventory`, `POST /v1/sessions`, `GET /v1/sessions/{id}`, `POST /v1/sessions/{id}/stop`
- Produces: `api.Client.Inventory`, `api.Client.CreateSession`, `api.Client.InspectSession`, `api.Client.StopSession`

- [ ] **Step 1: Write failing API tests**

Create `internal/agent/service_test.go`:

```go
package agent_test

import (
    "bytes"
    "context"
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "testing"

    "github.com/open-vkvm/open-vkvm/internal/agent"
    "github.com/open-vkvm/open-vkvm/internal/api"
    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeInventory struct {
    inv inventory.HostInventory
}

func (f fakeInventory) Collect(ctx context.Context) (inventory.HostInventory, error) {
    return f.inv, nil
}

func TestServiceReturnsInventory(t *testing.T) {
    svc := agent.NewService(fakeInventory{inv: inventory.HostInventory{KVMAvailable: true}}, nil)
    req := httptest.NewRequest(http.MethodGet, "/v1/inventory", nil)
    rec := httptest.NewRecorder()

    svc.Handler().ServeHTTP(rec, req)

    if rec.Code != http.StatusOK {
        t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
    }
    var resp api.InventoryResponse
    if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
        t.Fatal(err)
    }
    if !resp.Inventory.KVMAvailable {
        t.Fatalf("KVMAvailable = false, want true")
    }
}

func TestServiceCreatesSession(t *testing.T) {
    manager := &fakeManager{meta: session.Metadata{ID: "sess-1", Status: session.StatusRunning}}
    svc := agent.NewService(fakeInventory{inv: inventory.HostInventory{}}, manager)
    body, _ := json.Marshal(api.CreateSessionRequest{Request: session.Request{RescueImage: "/tmp/rescue.iso", TTLSeconds: 60}})
    req := httptest.NewRequest(http.MethodPost, "/v1/sessions", bytes.NewReader(body))
    rec := httptest.NewRecorder()

    svc.Handler().ServeHTTP(rec, req)

    if rec.Code != http.StatusCreated {
        t.Fatalf("status = %d, want 201, body %s", rec.Code, rec.Body.String())
    }
}

type fakeManager struct {
    meta session.Metadata
}

func (m *fakeManager) Create(ctx context.Context, inv inventory.HostInventory, req session.Request) (session.Metadata, error) {
    return m.meta, nil
}

func (m *fakeManager) Inspect(id string) (session.Metadata, error) {
    return m.meta, nil
}

func (m *fakeManager) Stop(ctx context.Context, id string) (session.Metadata, error) {
    m.meta.Status = session.StatusStopped
    return m.meta, nil
}
```

Create `internal/api/client_server_test.go`:

```go
package api_test

import (
    "encoding/json"
    "net/http"
    "path/filepath"
    "testing"

    "github.com/open-vkvm/open-vkvm/internal/api"
    "github.com/open-vkvm/open-vkvm/internal/inventory"
)

func TestClientInventoryUsesUnixSocket(t *testing.T) {
    socketPath := filepath.Join(t.TempDir(), "agent.sock")
    listener, err := api.ListenUnix(socketPath)
    if err != nil {
        t.Fatalf("ListenUnix returned error: %v", err)
    }
    server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/v1/inventory" {
            t.Fatalf("path = %s, want /v1/inventory", r.URL.Path)
        }
        _ = json.NewEncoder(w).Encode(api.InventoryResponse{Inventory: inventory.HostInventory{KVMAvailable: true}})
    })}
    go func() {
        _ = server.Serve(listener)
    }()
    t.Cleanup(func() {
        _ = server.Close()
    })

    got, err := api.NewClient(socketPath).Inventory(t.Context())
    if err != nil {
        t.Fatalf("Inventory returned error: %v", err)
    }
    if !got.KVMAvailable {
        t.Fatalf("KVMAvailable = false, want true")
    }
}
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/agent ./internal/api`

Expected: FAIL with undefined package or symbols.

- [ ] **Step 3: Add API server, client, service, and agent main**

Create `internal/agent/service.go`:

```go
package agent

import (
    "context"
    "encoding/json"
    "net/http"
    "strings"

    "github.com/open-vkvm/open-vkvm/internal/api"
    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

type InventoryCollector interface {
    Collect(context.Context) (inventory.HostInventory, error)
}

type SessionManager interface {
    Create(context.Context, inventory.HostInventory, session.Request) (session.Metadata, error)
    Inspect(string) (session.Metadata, error)
    Stop(context.Context, string) (session.Metadata, error)
}

type Service struct {
    inventory InventoryCollector
    sessions  SessionManager
}

func NewService(inv InventoryCollector, sessions SessionManager) *Service {
    return &Service{inventory: inv, sessions: sessions}
}

func (s *Service) Handler() http.Handler {
    mux := http.NewServeMux()
    mux.HandleFunc("/v1/inventory", s.handleInventory)
    mux.HandleFunc("/v1/sessions", s.handleSessions)
    mux.HandleFunc("/v1/sessions/", s.handleSessionByID)
    return mux
}

func (s *Service) handleInventory(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        writeError(w, http.StatusMethodNotAllowed, "method not allowed")
        return
    }
    inv, err := s.inventory.Collect(r.Context())
    if err != nil {
        writeError(w, http.StatusInternalServerError, err.Error())
        return
    }
    writeJSON(w, http.StatusOK, api.InventoryResponse{Inventory: inv})
}

func (s *Service) handleSessions(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodPost {
        writeError(w, http.StatusMethodNotAllowed, "method not allowed")
        return
    }
    var req api.CreateSessionRequest
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        writeError(w, http.StatusBadRequest, "invalid JSON request")
        return
    }
    inv, err := s.inventory.Collect(r.Context())
    if err != nil {
        writeError(w, http.StatusInternalServerError, err.Error())
        return
    }
    meta, err := s.sessions.Create(r.Context(), inv, req.Request)
    if err != nil {
        writeError(w, http.StatusBadRequest, err.Error())
        return
    }
    writeJSON(w, http.StatusCreated, api.SessionResponse{Session: meta})
}

func (s *Service) handleSessionByID(w http.ResponseWriter, r *http.Request) {
    suffix := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
    if strings.HasSuffix(suffix, "/stop") {
        if r.Method != http.MethodPost {
            writeError(w, http.StatusMethodNotAllowed, "method not allowed")
            return
        }
        id := strings.TrimSuffix(suffix, "/stop")
        meta, err := s.sessions.Stop(r.Context(), id)
        if err != nil {
            writeError(w, http.StatusNotFound, err.Error())
            return
        }
        writeJSON(w, http.StatusOK, api.SessionResponse{Session: meta})
        return
    }
    if r.Method != http.MethodGet {
        writeError(w, http.StatusMethodNotAllowed, "method not allowed")
        return
    }
    meta, err := s.sessions.Inspect(suffix)
    if err != nil {
        writeError(w, http.StatusNotFound, err.Error())
        return
    }
    writeJSON(w, http.StatusOK, api.SessionResponse{Session: meta})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(code)
    _ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, message string) {
    writeJSON(w, code, api.ErrorResponse{Error: message})
}
```

Create `internal/api/types.go`:

```go
package api

import (
    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

type ErrorResponse struct {
    Error string `json:"error"`
}

type InventoryResponse struct {
    Inventory inventory.HostInventory `json:"inventory"`
}

type CreateSessionRequest struct {
    Request session.Request `json:"request"`
}

type SessionResponse struct {
    Session session.Metadata `json:"session"`
}

type StopSessionResponse struct {
    ID      string `json:"id"`
    Stopped bool   `json:"stopped"`
}
```

Create `internal/api/server.go`:

```go
package api

import (
    "net"
    "os"
    "path/filepath"
)

func ListenUnix(socketPath string) (net.Listener, error) {
    if err := os.MkdirAll(filepath.Dir(socketPath), 0o700); err != nil {
        return nil, err
    }
    if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
        return nil, err
    }
    listener, err := net.Listen("unix", socketPath)
    if err != nil {
        return nil, err
    }
    if err := os.Chmod(socketPath, 0o600); err != nil {
        _ = listener.Close()
        return nil, err
    }
    return listener, nil
}
```

Create `internal/api/client.go`:

```go
package api

import (
    "bytes"
    "context"
    "encoding/json"
    "errors"
    "io"
    "net"
    "net/http"

    "github.com/open-vkvm/open-vkvm/internal/inventory"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

type Client struct {
    baseURL    string
    httpClient *http.Client
}

func NewClient(socketPath string) *Client {
    transport := &http.Transport{
        DialContext: func(ctx context.Context, network string, addr string) (net.Conn, error) {
            dialer := &net.Dialer{}
            return dialer.DialContext(ctx, "unix", socketPath)
        },
    }
    return &Client{baseURL: "http://open-vkvm", httpClient: &http.Client{Transport: transport}}
}

func (c *Client) Inventory(ctx context.Context) (inventory.HostInventory, error) {
    var resp InventoryResponse
    if err := c.do(ctx, http.MethodGet, "/v1/inventory", nil, &resp); err != nil {
        return inventory.HostInventory{}, err
    }
    return resp.Inventory, nil
}

func (c *Client) CreateSession(ctx context.Context, req session.Request) (session.Metadata, error) {
    var resp SessionResponse
    if err := c.do(ctx, http.MethodPost, "/v1/sessions", CreateSessionRequest{Request: req}, &resp); err != nil {
        return session.Metadata{}, err
    }
    return resp.Session, nil
}

func (c *Client) InspectSession(ctx context.Context, id string) (session.Metadata, error) {
    var resp SessionResponse
    if err := c.do(ctx, http.MethodGet, "/v1/sessions/"+id, nil, &resp); err != nil {
        return session.Metadata{}, err
    }
    return resp.Session, nil
}

func (c *Client) StopSession(ctx context.Context, id string) (session.Metadata, error) {
    var resp SessionResponse
    if err := c.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/stop", nil, &resp); err != nil {
        return session.Metadata{}, err
    }
    return resp.Session, nil
}

func (c *Client) do(ctx context.Context, method string, path string, body any, out any) error {
    var reader io.Reader
    if body != nil {
        raw, err := json.Marshal(body)
        if err != nil {
            return err
        }
        reader = bytes.NewReader(raw)
    }
    req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
    if err != nil {
        return err
    }
    if body != nil {
        req.Header.Set("Content-Type", "application/json")
    }
    resp, err := c.httpClient.Do(req)
    if err != nil {
        return err
    }
    defer resp.Body.Close()
    if resp.StatusCode >= 400 {
        var apiErr ErrorResponse
        _ = json.NewDecoder(resp.Body).Decode(&apiErr)
        if apiErr.Error == "" {
            apiErr.Error = resp.Status
        }
        return errors.New(apiErr.Error)
    }
    return json.NewDecoder(resp.Body).Decode(out)
}
```

Create `cmd/open-vkvm-agent/main.go`:

```go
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

    server := &http.Server{Handler: svc.Handler(), ReadHeaderTimeout: 5 * time.Second}
    fmt.Printf("open-vkvm-agent listening on %s\n", *socketPath)
    if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
        log.Fatal(err)
    }
    _ = server.Shutdown(context.Background())
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/agent ./internal/api`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/api internal/agent cmd/open-vkvm-agent
git commit -m "feat: expose local agent API"
```

## Task 7: Browser Console Proxy

**Files:**
- Create: `internal/console/proxy.go`
- Test: `internal/console/proxy_test.go`

**Interfaces:**
- Consumes: `session.Metadata`
- Produces: `console.Proxy`, `console.TokenLookup`, `console.NewProxy(lookup TokenLookup)`
- Provides: HTTP route `/session/{id}` for token validation and route `/session/{id}/ws` for VNC WebSocket bridge

- [ ] **Step 1: Write failing token validation test**

Create `internal/console/proxy_test.go`:

```go
package console_test

import (
    "net/http"
    "net/http/httptest"
    "testing"

    "github.com/open-vkvm/open-vkvm/internal/console"
    "github.com/open-vkvm/open-vkvm/internal/session"
)

type lookup map[string]session.Metadata

func (l lookup) LookupSession(id string) (session.Metadata, bool) {
    meta, ok := l[id]
    return meta, ok
}

func TestProxyRejectsMissingToken(t *testing.T) {
    proxy := console.NewProxy(lookup{"sess-1": {ID: "sess-1", Web: session.WebInfo{Token: "secret"}}})
    req := httptest.NewRequest(http.MethodGet, "/session/sess-1", nil)
    rec := httptest.NewRecorder()

    proxy.Handler().ServeHTTP(rec, req)

    if rec.Code != http.StatusUnauthorized {
        t.Fatalf("status = %d, want 401", rec.Code)
    }
}

func TestProxyAcceptsValidToken(t *testing.T) {
    proxy := console.NewProxy(lookup{"sess-1": {ID: "sess-1", Web: session.WebInfo{Token: "secret"}}})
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
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/console`

Expected: FAIL with undefined package or symbols.

- [ ] **Step 3: Add console proxy**

Create `internal/console/proxy.go`:

```go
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
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/console`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/console
git commit -m "feat: add tokenized browser console proxy"
```

## Task 8: CLI Commands And Local Workflow

**Files:**
- Create: `internal/cli/cli.go`
- Create: `cmd/open-vkvm/main.go`
- Test: `internal/cli/cli_test.go`

**Interfaces:**
- Consumes: `api.Client`
- Produces: commands `inventory`, `session create`, `session inspect`, `session stop`

- [ ] **Step 1: Write failing CLI tests**

Create `internal/cli/cli_test.go`:

```go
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
```

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/cli`

Expected: FAIL with undefined package or symbols.

- [ ] **Step 3: Add CLI implementation**

Create `internal/cli/cli.go`:

```go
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
    var disks diskFlags
    fs.Var(&disks, "disk", "disk path; repeat for multiple disks")
    if err := fs.Parse(args); err != nil {
        return 2
    }
    req := session.Request{RescueImage: *rescueImage, TTLSeconds: *ttl, Console: session.ConsoleBoth, Network: session.NetworkUser}
    for _, disk := range disks {
        req.Disks = append(req.Disks, session.DiskRequest{Path: disk, Mode: session.DiskReadOnly})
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
```

Create `cmd/open-vkvm/main.go`:

```go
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
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/cli`

Expected: PASS.

- [ ] **Step 5: Run full unit suite**

Run: `go test ./...`

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/cli cmd/open-vkvm
git commit -m "feat: add local CLI workflow"
```

## Task 9: Documentation, Build Check, And Local Smoke Procedure

**Files:**
- Create: `README.md`
- Create: `docs/dev/local-mvp.md`
- Modify: `docs/superpowers/specs/2026-06-19-open-vkvm-design.md` only if implementation names differ from the approved spec

**Interfaces:**
- Consumes: implemented binaries and commands
- Produces: user-facing local MVP usage docs and developer smoke-test procedure

- [ ] **Step 1: Write README content**

Create `README.md`:

```markdown
# open-vKVM

open-vKVM is a local-first virtual KVM and rescue tool for bare-metal Linux hosts.

The Stage 1 local MVP runs a privileged host agent, starts temporary QEMU/KVM rescue sessions, attaches selected disks read-only by default, and prints native VNC plus browser console access details.

## Safety Defaults

- Disk passthrough is read-only unless writable mode is explicitly requested.
- Writable mode is rejected for mounted disks, active swap, active root/system disks, and devices with unsafe holder relationships.
- Root disk repair from an active host OS is not supported by the local MVP.
- NIC passthrough is not part of the local MVP.

## Build

```bash
go test ./...
go build ./cmd/open-vkvm ./cmd/open-vkvm-agent
```

## Local Use

Start the agent:

```bash
sudo ./open-vkvm-agent --socket /run/open-vkvm/agent.sock --state-dir /run/open-vkvm/sessions
```

List inventory:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock inventory
```

Create a read-only rescue session:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session create --rescue-image /path/to/rescue.iso --disk /dev/sdb --ttl 3600
```

Stop a session:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session stop sess-example
```
```

- [ ] **Step 2: Write smoke-test procedure**

Create `docs/dev/local-mvp.md`:

```markdown
# Local MVP Smoke Test

This procedure validates the local MVP without touching a real host disk.

## Prerequisites

- Linux host
- Go 1.24 or newer
- QEMU installed
- Root access for the agent socket and QEMU disk attachment

## Test Disk

Create a temporary loop-backed block device:

```bash
truncate -s 128M /tmp/open-vkvm-test-disk.raw
sudo losetup --find --show /tmp/open-vkvm-test-disk.raw
```

Save the printed loop device path, such as `/dev/loop7`, for the session command.

## Build

```bash
go test ./...
go build ./cmd/open-vkvm ./cmd/open-vkvm-agent
```

## Agent

```bash
sudo ./open-vkvm-agent --socket /run/open-vkvm/agent.sock --state-dir /run/open-vkvm/sessions
```

## Inventory

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock inventory
```

## Session

Use a known local rescue ISO path:

```bash
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session create --rescue-image /path/to/rescue.iso --disk /dev/loop7 --ttl 300
```

Expected result:

- The CLI prints a session ID.
- The CLI prints a VNC endpoint and password.
- The CLI prints a browser console URL.
- The session metadata appears under `/run/open-vkvm/sessions`.
- The session log path in metadata points to a file under `/run/open-vkvm/logs`.

## Cleanup

```bash
SESSION_ID=sess-example
sudo ./open-vkvm --socket /run/open-vkvm/agent.sock session stop "$SESSION_ID"
sudo losetup --detach /dev/loop7
rm -f /tmp/open-vkvm-test-disk.raw
```
```

- [ ] **Step 3: Run formatting and tests**

Run: `gofmt -w cmd internal`

Expected: command exits 0.

Run: `go test ./...`

Expected: PASS.

- [ ] **Step 4: Run build check**

Run: `go build ./cmd/open-vkvm ./cmd/open-vkvm-agent`

Expected: command exits 0.

- [ ] **Step 5: Commit**

```bash
git add README.md docs/dev/local-mvp.md docs/superpowers/specs/2026-06-19-open-vkvm-design.md
git commit -m "docs: add local MVP usage"
```

## Final Verification

Run these commands after Task 9:

```bash
go test ./...
go build ./cmd/open-vkvm ./cmd/open-vkvm-agent
git status --short
```

Expected:

- `go test ./...` passes.
- `go build ./cmd/open-vkvm ./cmd/open-vkvm-agent` passes.
- `git status --short` prints no tracked-file changes.

## Spec Coverage Self-Review

- Local CLI and privileged host agent: covered by Tasks 6 and 8.
- Rescue ISO under QEMU/KVM: covered by Task 5 and the Task 9 smoke procedure.
- Disk passthrough read-only by default: covered by Tasks 3, 4, and 5.
- Unsafe writable disk rejection: covered by Task 3.
- Native VNC credentials: covered by Tasks 4 and 5.
- Browser console tokens: covered by Task 7.
- TTL cleanup: covered by Task 4.
- Structured audit logs: covered by Tasks 1, 4, and 6.
- Provider control plane: intentionally outside this Stage 1 local MVP plan.
- NIC passthrough: intentionally outside this Stage 1 local MVP plan.
- Rescue takeover: intentionally outside this Stage 1 local MVP plan.
