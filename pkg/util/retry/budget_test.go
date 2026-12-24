package retry

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBudgetBoundsAllReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var budget Budget
		failure := errors.New("unavailable")
		always := func(error) bool { return true }
		start := time.Now()
		for range 50 {
			require.ErrorIs(t, budget.Do(t.Context(), always, func() error { return failure }), failure)
		}
		require.LessOrEqual(t, time.Since(start), time.Minute)

		budget, start = Budget{}, time.Now()
		require.ErrorIs(t, budget.Do(t.Context(), always, func() error { return failure }), failure)
		require.Less(t, time.Since(start), 40*time.Second)
		calls := 0
		require.NoError(t, budget.Do(t.Context(), always, func() error {
			if calls++; calls < 3 {
				return failure
			}
			return nil
		}))
	})
}

func TestBudgetStopsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer cancel()
		start := time.Now()
		var budget Budget
		err := budget.Do(ctx, func(error) bool { return true }, func() error { return errors.New("unavailable") })
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 1500*time.Millisecond, time.Since(start))
	})
}
