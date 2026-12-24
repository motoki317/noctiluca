// Package retry repeats failed reads of a chat platform.
package retry

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

// limit covers short outages. Live input waits for backfill, so a longer limit would delay it more.
const limit = time.Minute

// Budget limits the time that all reads of one backfill together spend on failures.
// The backoff doubles without a cap, so one failing conversation leaves part of the budget to the others.
type Budget struct{ spent time.Duration }

// Do repeats read while transient accepts its error and the budget lasts, and returns the last error.
func (b *Budget) Do(ctx context.Context, transient func(error) bool, read func() error) error {
	for delay := time.Second; ; delay *= 2 {
		start := time.Now()
		err := read()
		if err == nil || ctx.Err() != nil || !transient(err) {
			return err
		}
		b.spent += time.Since(start)
		if b.spent+delay > limit {
			return err
		}
		b.spent += delay
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Transient reports whether the same request can succeed later. The status is 0 if no response arrived.
func Transient(status int, err error) bool {
	if status >= http.StatusBadRequest {
		return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
	}
	_, network := errors.AsType[net.Error](err)
	return network || errors.Is(err, io.ErrUnexpectedEOF)
}
