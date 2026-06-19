package audit

import (
	"encoding/json"
	"io"
	"sync"
	"time"
)

type Event struct {
	Time      time.Time         `json:"time"`
	Type      string            `json:"type"`
	SessionID string            `json:"sessionId,omitempty"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
}

type Writer interface {
	Write(Event) error
}

type JSONWriter struct {
	mu  sync.Mutex
	out io.Writer
}

func NewJSONWriter(out io.Writer) *JSONWriter {
	return &JSONWriter{out: out}
}

func (w *JSONWriter) Write(event Event) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	_, err = w.out.Write(encoded)
	return err
}
