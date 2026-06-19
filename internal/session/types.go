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
