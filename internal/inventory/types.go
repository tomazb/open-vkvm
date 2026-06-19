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
