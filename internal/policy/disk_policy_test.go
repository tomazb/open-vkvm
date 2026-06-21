package policy_test

import (
	"os"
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

func TestValidateDiskRequestsRejectsDuplicateReadOnlyDisk(t *testing.T) {
	inv := inventory.HostInventory{Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{
		{Path: "/dev/sdb", Mode: session.DiskReadOnly},
		{Path: "/dev/sdb", Mode: session.DiskReadOnly},
	})
	if err == nil {
		t.Fatalf("expected error for duplicate disk request")
	}
	if !strings.Contains(err.Error(), "requested multiple times") {
		t.Fatalf("error = %q, want duplicate request reason", err.Error())
	}
}

func TestValidateDiskRequestsRejectsConflictingDuplicateDiskModes(t *testing.T) {
	inv := inventory.HostInventory{Disks: []inventory.Disk{{Path: "/dev/sdb", Type: "disk"}}}

	_, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{
		{Path: "/dev/sdb", Mode: session.DiskReadOnly},
		{Path: "/dev/sdb", Mode: session.DiskWritable},
	})
	if err == nil {
		t.Fatalf("expected error for conflicting duplicate disk request")
	}
	if !strings.Contains(err.Error(), "requested multiple times") {
		t.Fatalf("error = %q, want duplicate request reason", err.Error())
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

func TestValidateDiskRequestsRejectsWritableChildOfReadOnlyParent(t *testing.T) {
	inv := inventory.HostInventory{Disks: []inventory.Disk{
		{Path: "/dev/sda", Type: "disk", ReadOnly: true, Children: []inventory.Disk{
			{Path: "/dev/sda1", Type: "part", Parent: "/dev/sda"},
		}},
	}}

	_, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sda1", Mode: session.DiskWritable}})
	if err == nil {
		t.Fatalf("expected error for writable child of read-only parent")
	}
	if !strings.Contains(err.Error(), "/dev/sda") || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("error = %q, want read-only parent guidance", err.Error())
	}
}

func TestValidateDiskRequestsRejectsWritableParentWithActiveChild(t *testing.T) {
	inv := inventory.HostInventory{Disks: []inventory.Disk{
		{Path: "/dev/sda", Type: "disk", Children: []inventory.Disk{
			{Path: "/dev/sda1", Type: "part", Mountpoint: "/", IsRoot: true},
		}},
	}}

	_, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sda", Mode: session.DiskWritable}})
	if err == nil {
		t.Fatalf("expected error for writable parent with active child")
	}
	if !strings.Contains(err.Error(), "/dev/sda1") || !strings.Contains(err.Error(), "rescue takeover") {
		t.Fatalf("error = %q, want active child path and rescue takeover guidance", err.Error())
	}
}

func TestValidateDiskRequestsRejectsWritableSiblingOfActiveRootPartition(t *testing.T) {
	inv := inventory.HostInventory{Disks: []inventory.Disk{
		{Path: "/dev/sda", Type: "disk", Children: []inventory.Disk{
			{Path: "/dev/sda1", Type: "part", Mountpoint: "/", IsRoot: true, Parent: "/dev/sda"},
			{Path: "/dev/sda2", Type: "part", Parent: "/dev/sda"},
		}},
	}}

	_, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sda2", Mode: session.DiskWritable}})
	if err == nil {
		t.Fatalf("expected error for writable sibling of active root partition")
	}
	if !strings.Contains(err.Error(), "/dev/sda1") || !strings.Contains(err.Error(), "rescue takeover") {
		t.Fatalf("error = %q, want active sibling path and rescue takeover guidance", err.Error())
	}
}

func TestValidateDiskRequestsAllowsWritableParentWithPlainPartitionChild(t *testing.T) {
	raw, err := os.ReadFile("../inventory/testdata/lsblk/partition.json")
	if err != nil {
		t.Fatal(err)
	}
	disks, err := inventory.ParseLSBLKJSON(raw)
	if err != nil {
		t.Fatalf("ParseLSBLKJSON returned error: %v", err)
	}

	validated, err := policy.ValidateDiskRequests(inventory.HostInventory{Disks: disks}, []session.DiskRequest{{Path: "/dev/sdb", Mode: session.DiskWritable}})
	if err != nil {
		t.Fatalf("ValidateDiskRequests returned error: %v", err)
	}
	if validated[0].Mode != session.DiskWritable {
		t.Fatalf("mode = %s, want writable", validated[0].Mode)
	}
}

func TestValidateDiskRequestsRejectsWritableReadOnlyDisk(t *testing.T) {
	inv := inventory.HostInventory{Disks: []inventory.Disk{{Path: "/dev/sdc", Type: "disk", ReadOnly: true}}}

	_, err := policy.ValidateDiskRequests(inv, []session.DiskRequest{{Path: "/dev/sdc", Mode: session.DiskWritable}})
	if err == nil {
		t.Fatalf("expected error for writable read-only disk")
	}
	if !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("error = %q, want read-only reason", err.Error())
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
