package core

import (
	"context"
	"log/slog"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const (
	pruneInterval = time.Hour
	prunePause    = time.Second
	// While a prune waits for a locked database, it blocks every other query, so it gives up early.
	pruneTimeout = 5 * time.Second
)

func (c *core) prune(ctx context.Context) {
	for {
		pruneCtx, cancel := context.WithTimeout(ctx, pruneTimeout)
		more, err := c.inbox.Prune(pruneCtx, time.Now().Add(-domain.Retention))
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "Deleting old records failed; will retry", "error", err, "retry_in", pruneInterval)
		}
		delay := pruneInterval
		if more {
			delay = prunePause
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
