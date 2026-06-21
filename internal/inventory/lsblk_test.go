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

func TestParseLSBLKJSONDoesNotTreatPartitionsAsHolders(t *testing.T) {
	raw, err := os.ReadFile("testdata/lsblk/partition.json")
	if err != nil {
		t.Fatal(err)
	}

	disks, err := inventory.ParseLSBLKJSON(raw)
	if err != nil {
		t.Fatalf("ParseLSBLKJSON returned error: %v", err)
	}
	part := disks[0].Children[0]
	if len(part.Holders) != 0 {
		t.Fatalf("holders = %#v, want none for plain partition child", part.Holders)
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

func TestParseLSBLKJSONTracksRaidSubtypeHolderRelationship(t *testing.T) {
	raw, err := os.ReadFile("testdata/lsblk/raid-subtype.json")
	if err != nil {
		t.Fatal(err)
	}

	disks, err := inventory.ParseLSBLKJSON(raw)
	if err != nil {
		t.Fatalf("ParseLSBLKJSON returned error: %v", err)
	}
	part := disks[0].Children[0]
	if len(part.Holders) != 1 || part.Holders[0] != "/dev/md0" {
		t.Fatalf("holders = %#v, want /dev/md0", part.Holders)
	}
}
