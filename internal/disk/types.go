package disk

type Mode string

const (
	ReadOnly Mode = "read-only"
	Writable Mode = "writable"
)

type Request struct {
	Path string `json:"path"`
	Mode Mode   `json:"mode"`
}

type Validated struct {
	Path string `json:"path"`
	Mode Mode   `json:"mode"`
}
