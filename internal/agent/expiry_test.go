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
