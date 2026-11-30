// Package jobs runs background work inside the API process.
package jobs

import (
	"context"
	"time"

	"github.com/charmbracelet/log"
)

// Every runs job once right away, then every interval, until ctx is done.
// A failed run is logged and retried at the next tick: jobs must be safe to
// run again. It blocks, so callers start it in a goroutine.
func Every(ctx context.Context, interval time.Duration, name string, job func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if err := job(ctx); err != nil && ctx.Err() == nil {
			log.Error("background job failed", "job", name, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
