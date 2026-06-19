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
