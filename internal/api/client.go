package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"

	"github.com/open-vkvm/open-vkvm/internal/inventory"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(socketPath string) *Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network string, addr string) (net.Conn, error) {
			dialer := &net.Dialer{}
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	return &Client{
		baseURL:    "http://open-vkvm",
		httpClient: &http.Client{Transport: transport},
	}
}

func (c *Client) Inventory(ctx context.Context) (inventory.HostInventory, error) {
	var resp InventoryResponse
	if err := c.do(ctx, http.MethodGet, "/v1/inventory", nil, &resp); err != nil {
		return inventory.HostInventory{}, err
	}
	return resp.Inventory, nil
}

func (c *Client) CreateSession(ctx context.Context, req session.Request) (session.Metadata, error) {
	var resp SessionResponse
	if err := c.do(ctx, http.MethodPost, "/v1/sessions", CreateSessionRequest{Request: req}, &resp); err != nil {
		return session.Metadata{}, err
	}
	return resp.Session, nil
}

func (c *Client) InspectSession(ctx context.Context, id string) (session.Metadata, error) {
	var resp SessionResponse
	if err := c.do(ctx, http.MethodGet, "/v1/sessions/"+id, nil, &resp); err != nil {
		return session.Metadata{}, err
	}
	return resp.Session, nil
}

func (c *Client) StopSession(ctx context.Context, id string) (session.Metadata, error) {
	var resp SessionResponse
	if err := c.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/stop", nil, &resp); err != nil {
		return session.Metadata{}, err
	}
	return resp.Session, nil
}

func (c *Client) do(ctx context.Context, method string, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		var apiErr ErrorResponse
		_ = json.NewDecoder(resp.Body).Decode(&apiErr)
		if apiErr.Error == "" {
			apiErr.Error = resp.Status
		}
		return errors.New(apiErr.Error)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}
