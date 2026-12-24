package reconcile

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
	"github.com/stretchr/testify/require"
)

func wakeText(reason string) string {
	return prompts.Render("interrupted", reason) + "\n" + prompts.Render("continuation", true)
}

func TestStoppedBackgroundWorkWakesOnce(t *testing.T) {
	for _, reason := range []string{"model process exited", "shutdown", "restart"} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{})
				stop := f.start(t)
				f.enqueue(t, "room", "work")
				s := take(t, f.model.opened)
				take(t, s.inputs)
				interrupt := func() {
					// The fake clock stands still, and the time of an interruption identifies its input.
					time.Sleep(time.Second)
					switch reason {
					case "model process exited":
						close(s.events)
					case "shutdown":
						stop()
						stop = f.start(t)
					case "restart":
						// After a crash, the old reconciler writes nothing more.
						f.start(t)
					}
					synctest.Wait()
				}
				// The first wake starts new background work, and the second wake starts none.
				synctest.Wait()
				for range 2 {
					s.background.Store(true)
					s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
					interrupt()
					s = take(t, f.model.opened)
					require.Equal(t, "resume-token", s.config.ResumeToken)
					require.Equal(t, wakeText(reason), take(t, s.inputs).Text)
					synctest.Wait()
					require.Empty(t, s.inputs)
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				interrupt()
				require.Empty(t, f.model.opened)
			})
		})
	}
}

func TestStoppedBackgroundWorkWakesAfterRedelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck = true
		stop := f.start(t)
		started := f.enqueue(t, "room", "started")
		s := take(t, f.model.opened)
		take(t, s.inputs)
		s.background.Store(true)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: started}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		synctest.Wait()
		unstarted := f.enqueue(t, "room", "unstarted")
		require.Equal(t, unstarted, take(t, s.inputs).ID)
		synctest.Wait()

		stop()
		f.start(t)
		s = take(t, f.model.opened)
		require.Equal(t, unstarted, take(t, s.inputs).ID)
		require.Equal(t, wakeText("shutdown"), take(t, s.inputs).Text)
		synctest.Wait()
		require.Empty(t, s.inputs)
	})
}

func TestNoWakeWithoutBackgroundWorkToResume(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rest, end bool
	}{
		{"work ended", false, true},
		{"rest closed the session", true, true},
		{"rest waits to close the session", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{})
				f.model.idle = true
				stop := f.start(t)
				f.enqueue(t, "room", "work")
				s := take(t, f.model.opened)
				take(t, s.inputs)
				s.background.Store(true)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventToolCall}
				synctest.Wait()
				if tc.rest {
					_, err := f.runner.rest(domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey}), nil)
					require.NoError(t, err)
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				synctest.Wait()
				require.Empty(t, s.closed)
				if tc.end {
					s.background.Store(false)
					f.runner.Notify()
					synctest.Wait()
				}
				stop()
				f.start(t)
				synctest.Wait()
				require.Empty(t, f.model.opened)
			})
		})
	}
}
