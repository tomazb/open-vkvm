package agent_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/agent"
	"github.com/open-vkvm/open-vkvm/internal/session"
)

type fakeExpirer struct {
	mu    sync.Mutex
	errs  []error
	calls int
	ch    chan int
}

func (f *fakeExpirer) Expire(ctx context.Context) error {
	f.mu.Lock()
	f.calls++
	call := f.calls
	var err error
	if len(f.errs) >= call {
		err = f.errs[call-1]
	}
	f.mu.Unlock()

	select {
	case f.ch <- call:
	default:
	}
	return err
}

func TestRunExpiryLoopContinuesAfterError(t *testing.T) {
	t.Parallel()

	expirer := &fakeExpirer{
		errs: []error{errors.New("sweep failed")},
		ch:   make(chan int, 4),
	}
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		agent.RunExpiryLoop(ctx, expirer, 5*time.Millisecond, logger)
		close(done)
	}()

	for want := 1; want <= 2; want++ {
		select {
		case got := <-expirer.ch:
			if got != want {
				t.Fatalf("call = %d, want %d", got, want)
			}
		case <-time.After(250 * time.Millisecond):
			t.Fatalf("timed out waiting for call %d", want)
		}
	}

	cancel()

	select {
	case <-done:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expiry loop did not stop after context cancellation")
	}

	if !strings.Contains(logs.String(), "sweep failed") {
		t.Fatalf("logs = %q, want expiry error", logs.String())
	}
}

type fakeExitRecorder struct {
	events []session.ExitEvent
	err    error
	ch     chan struct{}
}

func (r *fakeExitRecorder) RecordExit(event session.ExitEvent) error {
	r.events = append(r.events, event)
	if r.ch != nil {
		r.ch <- struct{}{}
	}
	return r.err
}

func TestRunExitLoopRecordsEvents(t *testing.T) {
	events := make(chan session.ExitEvent, 1)
	recorder := &fakeExitRecorder{ch: make(chan struct{}, 1)}
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agent.RunExitLoop(ctx, recorder, events, logger)
	events <- session.ExitEvent{SessionID: "sess-1", PID: 42, Err: errors.New("exit status 1")}

	select {
	case <-recorder.ch:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("timed out waiting for exit record")
	}
	cancel()

	if len(recorder.events) != 1 {
		t.Fatalf("recorded events = %#v, want one", recorder.events)
	}
	if recorder.events[0].SessionID != "sess-1" || recorder.events[0].PID != 42 {
		t.Fatalf("recorded event = %#v, want sess-1 pid 42", recorder.events[0])
	}
}
