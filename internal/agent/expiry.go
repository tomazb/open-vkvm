package agent

import (
	"context"
	"log"
	"time"
)

type Expirer interface {
	Expire(context.Context) error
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
