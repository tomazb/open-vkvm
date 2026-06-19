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
