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
			if err := validateWritable(disksByPath, disk); err != nil {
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

func validateWritable(disksByPath map[string]inventory.Disk, disk inventory.Disk) error {
	if err := validateWritableAncestors(disksByPath, disk); err != nil {
		return err
	}
	if err := validateWritableNode(disk); err != nil {
		return err
	}
	for _, child := range disk.Children {
		if err := validateWritable(disksByPath, child); err != nil {
			return err
		}
	}
	return nil
}

func validateWritableAncestors(disksByPath map[string]inventory.Disk, disk inventory.Disk) error {
	seen := map[string]struct{}{}
	for parentPath := disk.Parent; parentPath != ""; {
		if _, ok := seen[parentPath]; ok {
			return fmt.Errorf("disk %s has a cycle in its ancestry at %s", disk.Path, parentPath)
		}
		seen[parentPath] = struct{}{}

		parent, ok := disksByPath[parentPath]
		if !ok {
			return fmt.Errorf("disk %s has unknown parent %s", disk.Path, parentPath)
		}
		if err := validateWritableNode(parent); err != nil {
			return err
		}
		parentPath = parent.Parent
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
