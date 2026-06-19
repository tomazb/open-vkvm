package audit_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/audit"
)

func TestJSONWriterWritesStructuredEvent(t *testing.T) {
	var buf bytes.Buffer
	writer := audit.NewJSONWriter(&buf)
	at := time.Date(2026, 6, 19, 10, 30, 0, 0, time.UTC)

	err := writer.Write(audit.Event{
		Time:      at,
		Type:      "session.start",
		SessionID: "sess-123",
		Message:   "session started",
		Fields: map[string]string{
			"disk": "/dev/sda",
			"mode": "read-only",
		},
	})
	if err != nil {
		t.Fatalf("Write returned error: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("audit output is not JSON: %v", err)
	}
	if got["type"] != "session.start" {
		t.Fatalf("type = %v, want session.start", got["type"])
	}
	if got["sessionId"] != "sess-123" {
		t.Fatalf("sessionId = %v, want sess-123", got["sessionId"])
	}
	fields := got["fields"].(map[string]any)
	if fields["mode"] != "read-only" {
		t.Fatalf("fields.mode = %v, want read-only", fields["mode"])
	}
}
