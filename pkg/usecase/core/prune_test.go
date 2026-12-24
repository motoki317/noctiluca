package core

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type pruneInbox struct {
	domain.InboxRepository
	calls chan time.Time
	prune func(call int) (bool, error)
	count int
}

func (p *pruneInbox) Prune(_ context.Context, before time.Time) (bool, error) {
	p.calls <- before
	p.count++
	return p.prune(p.count)
}

func TestPruneTiming(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inbox := &pruneInbox{calls: make(chan time.Time), prune: func(call int) (bool, error) {
			switch call {
			case 1:
				return true, nil
			case 3:
				return false, errors.New("disk I/O error")
			}
			return false, nil
		}}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { (&core{inbox: inbox}).prune(ctx); close(done) }()
		for i, wait := range []time.Duration{0, prunePause, pruneInterval, pruneInterval} {
			start := time.Now()
			before := <-inbox.calls
			require.Equal(t, wait, time.Since(start), "call %d", i+1)
			require.Equal(t, domain.Retention, time.Since(before))
		}
		cancel()
		<-done
	})
}
