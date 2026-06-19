package api

import (
	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type ErrorResponse struct {
	Error string `json:"error"`
}

type InventoryResponse struct {
	Inventory inventory.HostInventory `json:"inventory"`
}

type CreateSessionRequest struct {
	Request session.Request `json:"request"`
}

type SessionResponse struct {
	Session session.Metadata `json:"session"`
}

type StopSessionResponse struct {
	ID      string `json:"id"`
	Stopped bool   `json:"stopped"`
}
