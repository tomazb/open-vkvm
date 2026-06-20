package session

import (
	"errors"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/disk"
)

var ErrInvalidRequest = errors.New("invalid session request")

type DiskMode = disk.Mode

const (
	DiskReadOnly = disk.ReadOnly
	DiskWritable = disk.Writable
)

type DiskRequest = disk.Request

type ValidatedDisk = disk.Validated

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
	PIDPath     string          `json:"pidPath,omitempty"`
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
	PIDPath   string    `json:"pidPath,omitempty"`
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

type ExitEvent struct {
	SessionID string
	PID       int
	Err       error
}
