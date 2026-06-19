package inventory

import (
	"encoding/json"
	"strings"
)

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
		if isHolderDeviceType(converted.Type) {
			disk.Holders = append(disk.Holders, converted.Path)
		}
	}
	return disk
}

func isHolderDeviceType(deviceType string) bool {
	switch deviceType {
	case "crypt", "lvm", "md", "dm", "mpath":
		return true
	default:
		return strings.HasPrefix(deviceType, "raid")
	}
}
