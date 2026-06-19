package agent

import (
	"context"
	"log"
	"time"

	"github.com/open-vkvm/open-vkvm/internal/session"
)

type Expirer interface {
	Expire(context.Context) error
}

type ExitRecorder interface {
	RecordExit(session.ExitEvent) error
}

func RunExpiryLoop(ctx context.Context, expirer Expirer, interval time.Duration, logger *log.Logger) {
	if logger == nil {
		logger = log.Default()
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}

	runSweep := func() bool {
		if err := expirer.Expire(ctx); err != nil {
			logger.Printf("session expiry sweep failed: %v", err)
		}
		return ctx.Err() == nil
	}

	if !runSweep() {
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !runSweep() {
				return
			}
		}
	}
}

func RunExitLoop(ctx context.Context, recorder ExitRecorder, events <-chan session.ExitEvent, logger *log.Logger) {
	if logger == nil {
		logger = log.Default()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if err := recorder.RecordExit(event); err != nil {
				logger.Printf("session exit record failed: %v", err)
			}
		}
	}
}
