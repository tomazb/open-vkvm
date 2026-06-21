package policy

import (
	"fmt"

	"github.com/open-vkvm/open-vkvm/internal/disk"
	"github.com/open-vkvm/open-vkvm/internal/inventory"
)

func ValidateDiskRequests(inv inventory.HostInventory, reqs []disk.Request) ([]disk.Validated, error) {
	disksByPath := map[string]inventory.Disk{}
	for _, disk := range inv.Disks {
		flattenDisk(disksByPath, disk)
	}

	validated := make([]disk.Validated, 0, len(reqs))
	seen := map[string]struct{}{}
	for _, req := range reqs {
		hostDisk, ok := disksByPath[req.Path]
		if !ok {
			return nil, fmt.Errorf("disk %s was not found in host inventory", req.Path)
		}
		if _, ok := seen[hostDisk.Path]; ok {
			return nil, fmt.Errorf("disk %s was requested multiple times", hostDisk.Path)
		}
		seen[hostDisk.Path] = struct{}{}
		mode := req.Mode
		if mode == "" {
			mode = disk.ReadOnly
		}
		if mode != disk.ReadOnly && mode != disk.Writable {
			return nil, fmt.Errorf("disk %s requested unsupported mode %q", req.Path, req.Mode)
		}
		if mode == disk.Writable {
			if err := validateWritable(disksByPath, hostDisk); err != nil {
				return nil, err
			}
		}
		validated = append(validated, disk.Validated{Path: hostDisk.Path, Mode: mode})
	}
	return validated, nil
}

func flattenDisk(out map[string]inventory.Disk, disk inventory.Disk) {
	out[disk.Path] = disk
	for _, child := range disk.Children {
		flattenDisk(out, child)
	}
}

func validateWritable(disksByPath map[string]inventory.Disk, disk inventory.Disk) error {
	root, err := writableTreeRoot(disksByPath, disk)
	if err != nil {
		return err
	}
	return validateWritableTree(root)
}

func writableTreeRoot(disksByPath map[string]inventory.Disk, disk inventory.Disk) (inventory.Disk, error) {
	current := disk
	seen := map[string]struct{}{current.Path: struct{}{}}
	for current.Parent != "" {
		parent, ok := disksByPath[current.Parent]
		if !ok {
			return inventory.Disk{}, fmt.Errorf("disk %s has unknown parent %s", current.Path, current.Parent)
		}
		if _, ok := seen[parent.Path]; ok {
			return inventory.Disk{}, fmt.Errorf("disk %s has a cycle in its ancestry at %s", disk.Path, parent.Path)
		}
		seen[parent.Path] = struct{}{}
		current = parent
	}
	return current, nil
}

func validateWritableTree(disk inventory.Disk) error {
	if err := validateWritableNode(disk); err != nil {
		return err
	}
	for _, child := range disk.Children {
		if err := validateWritableTree(child); err != nil {
			return err
		}
	}
	return nil
}

func validateWritableNode(disk inventory.Disk) error {
	if disk.ReadOnly {
		return fmt.Errorf("disk %s is read-only and cannot be attached writable", disk.Path)
	}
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
