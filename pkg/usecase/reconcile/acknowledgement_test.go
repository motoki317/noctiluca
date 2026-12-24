package reconcile

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/prompts"
	"github.com/stretchr/testify/require"
)

func TestInputsAwaitTheirOwnStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{Prepare: func(_ context.Context, item domain.InboxItem) (domain.UserInput, error) {
			return domain.UserInput{ID: -1, Text: item.Payload.Input.Text}, nil
		}})
		f.model.manualAck = true
		f.start(t)
		first := f.enqueue(t, "room", "first")
		s := take(t, f.model.opened)
		require.Equal(t, first, take(t, s.inputs).ID)
		f.status(t, first, domain.InboxDispatched)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: first}
		f.status(t, first, domain.InboxDone)
		require.Equal(t, first, f.turn(t, true).Turn.InputID)
		second := f.enqueue(t, "room", "second")
		third := f.enqueue(t, "room", "third")
		require.Equal(t, second, take(t, s.inputs).ID)
		require.Equal(t, third, take(t, s.inputs).ID)
		synctest.Wait()
		f.status(t, second, domain.InboxDispatched)
		f.status(t, third, domain.InboxDispatched)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: third}
		f.status(t, third, domain.InboxDone)
		f.status(t, second, domain.InboxDispatched)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: second}
		f.status(t, second, domain.InboxDone)
		require.Equal(t, first, f.turn(t, true).Turn.InputID)
		require.Empty(t, s.inputs)
		require.Empty(t, f.model.opened)
	})
}

func TestUnstartedInputsRedeliverInOrder(t *testing.T) {
	for _, reason := range []string{"model process exited", "shutdown"} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{})
				f.model.manualAck = true
				stop := f.start(t)
				first := f.enqueue(t, "room", "first")
				s := take(t, f.model.opened)
				require.Equal(t, first, take(t, s.inputs).ID)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: first}
				f.status(t, first, domain.InboxDone)
				time.Sleep(100 * time.Millisecond)
				second := f.enqueue(t, "another-room", "second")
				third := f.enqueue(t, "room", "third")
				require.Equal(t, second, take(t, s.inputs).ID)
				require.Equal(t, third, take(t, s.inputs).ID)
				synctest.Wait()
				f.status(t, second, domain.InboxDispatched)
				f.status(t, third, domain.InboxDispatched)
				switch reason {
				case "model process exited":
					close(s.events)
				case "shutdown":
					stop()
					for _, id := range []int64{second, third} {
						claimed, err := f.inbox.Claim(t.Context(), id)
						require.NoError(t, err)
						require.True(t, claimed)
					}
					f.start(t)
				}
				take(t, s.closed)
				s = take(t, f.model.opened)
				require.Equal(t, "resume-token", s.config.ResumeToken)
				inputs := []domain.UserInput{take(t, s.inputs), take(t, s.inputs), take(t, s.inputs)}
				// Only an unexpected exit counts as a failed attempt, so its backoff lets the continuation go first.
				noteAt, wantAttempts := 2, 0
				if reason == "model process exited" {
					noteAt, wantAttempts = 0, 1
				}
				opening := inputs[0].ID
				note := inputs[noteAt]
				inputs = slices.Delete(inputs, noteAt, noteAt+1)
				require.Equal(t, second, inputs[0].ID)
				require.Equal(t, third, inputs[1].ID)
				require.Greater(t, note.ID, third)
				require.Contains(t, note.Text, prompts.Render("interrupted", reason))
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
				for _, id := range []int64{second, third, note.ID} {
					s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
					f.status(t, id, domain.InboxDone)
				}
				for _, id := range []int64{second, third} {
					var attempts int
					require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
					require.Equal(t, wantAttempts, attempts)
				}
				require.Equal(t, opening, f.turn(t, true).Turn.InputID)
				require.Equal(t, 1, f.turn(t, true).Turn.Continuations)
				close(s.events)
				take(t, s.closed)
				synctest.Wait()
				var continuations int
				require.NoError(t, f.db.QueryRow("SELECT count(*) FROM inbox WHERE source_key LIKE 'interrupted:%'").Scan(&continuations))
				require.Equal(t, 1, continuations)
				require.Empty(t, s.inputs)
				require.Empty(t, f.model.opened)
			})
		})
	}
}

func TestRefusedInputRetriesWithBackoff(t *testing.T) {
	for _, lane := range []domain.Lane{domain.LaneConversation, domain.LaneTask} {
		t.Run(string(lane), func(t *testing.T) {
			logs := captureLogs(t)
			synctest.Test(t, func(t *testing.T) {
				notes := make(chan string, 2)
				f := newDeliveryRig(t, Config{
					NotifyOwner: func(_ context.Context, note string) error { notes <- note; return nil },
					Prepare: func(_ context.Context, item domain.InboxItem) (domain.UserInput, error) {
						return domain.UserInput{Text: "prepared " + item.Payload.Input.Text}, nil
					},
				})
				f.model.manualAck = true
				f.start(t)
				item := taskItem("refused", "refused")
				item.Lane = lane
				id, err := f.inbox.Enqueue(t.Context(), item)
				require.NoError(t, err)
				f.runner.Notify()
				s := take(t, f.model.opened)
				var retryAt time.Time
				for attempt := 1; attempt <= maxAttempts; attempt++ {
					input := take(t, s.inputs)
					require.Equal(t, id, input.ID)
					if attempt == 1 {
						require.Equal(t, "prepared refused", input.Text)
					} else {
						require.Equal(t, "An earlier attempt at this input failed: refused. Check what it already did before you repeat a step.\n\nprepared refused", input.Text)
					}
					at := time.Now()
					if attempt > 1 {
						require.True(t, retryAt.Equal(at))
					}
					s.events <- domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: id, Err: errors.New("refused")}
					if lane == domain.LaneConversation {
						s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
					}
					synctest.Wait()
					var status domain.InboxStatus
					var failure string
					var attempts int
					require.NoError(t, f.db.QueryRow("SELECT status,attempts,retry_at,last_error FROM inbox WHERE id=?", id).Scan(&status, &attempts, &retryAt, &failure))
					require.Equal(t, attempt, attempts)
					require.Equal(t, "refused", failure)
					require.True(t, retryAt.Equal(at.Add(retryDelay*time.Duration(1<<(attempt-1)))))
					if attempt < maxAttempts {
						require.Equal(t, domain.InboxPending, status)
					} else {
						require.Equal(t, domain.InboxDead, status)
					}
					time.Sleep(time.Until(retryAt) - time.Nanosecond)
					synctest.Wait()
					require.Empty(t, s.inputs)
					time.Sleep(time.Until(retryAt))
				}
				require.Contains(t, take(t, notes), "failed after 8 attempts: refused")
				synctest.Wait()
				var notices int
				require.NoError(t, f.db.QueryRow("SELECT count(*) FROM inbox WHERE source_key LIKE 'failure:%'").Scan(&notices))
				require.Equal(t, 1, notices)
				require.Empty(t, notes)
			})
			require.NotContains(t, logs.String(), "Turn finished")
		})
	}
}

func TestRefusedOpeningInputAllowsRestClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck, f.model.idle = true, true
		f.start(t)
		id := f.enqueue(t, "room", "refused")
		s := take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		f.turn(t, true)
		ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
		_, err := f.runner.rest(ctx, nil)
		require.NoError(t, err)
		synctest.Wait()
		select {
		case <-s.closed:
			t.Fatal("rest closed the process before the opening input was refused")
		default:
		}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: id, Err: errors.New("refused")}
		f.status(t, id, domain.InboxPending)
		take(t, s.closed)
		f.turn(t, false)
		synctest.Wait()
		var attempts, notes int
		require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
		require.Equal(t, 1, attempts)
		require.NoError(t, f.db.QueryRow("SELECT count(*) FROM model_events").Scan(&notes))
		require.Zero(t, notes)
		require.Empty(t, f.model.opened)
	})
}

func TestRefusalPreservesOtherInputsTurn(t *testing.T) {
	for _, openingStarted := range []bool{false, true} {
		t.Run(map[bool]string{false: "another-unstarted", true: "another-started"}[openingStarted], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{})
				f.model.manualAck = true
				f.start(t)
				first := f.enqueue(t, "room", "schedule:daily:"+time.Now().Format(time.RFC3339Nano))
				s := take(t, f.model.opened)
				require.Equal(t, first, take(t, s.inputs).ID)
				if openingStarted {
					s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
					s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: first}
					f.status(t, first, domain.InboxDone)
				}
				second := f.enqueue(t, "room", "second")
				require.Equal(t, second, take(t, s.inputs).ID)
				refused := first
				if openingStarted {
					refused = second
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: refused, Err: errors.New("refused")}
				f.status(t, refused, domain.InboxPending)
				synctest.Wait()
				turn := f.turn(t, true).Turn
				require.Equal(t, first, turn.InputID)
				if !openingStarted {
					s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: second}
					f.status(t, second, domain.InboxDone)
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				f.turn(t, false)
				if openingStarted {
					f.status(t, first, domain.InboxDone)
				}
			})
		})
	}
}

func TestUnstartedTaskRedeliversWithoutContinuation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck = true
		f.start(t)
		item := taskItem("unstarted", "original task")
		id, err := f.inbox.Enqueue(t.Context(), item)
		require.NoError(t, err)
		f.runner.Notify()
		s := take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		require.Equal(t, id, f.turn(t, true).Turn.InputID)
		f.status(t, id, domain.InboxDispatched)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		synctest.Wait()
		events := repository.NewEventRepository(f.db)
		before, err := events.InputContext(t.Context(), item.SessionKey, "", time.Now())
		require.NoError(t, err)
		require.True(t, before.Running)
		close(s.events)
		take(t, s.closed)
		s = take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		after, err := events.InputContext(t.Context(), item.SessionKey, "", time.Now())
		require.NoError(t, err)
		require.False(t, after.Running)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		f.status(t, id, domain.InboxDone)
		f.turn(t, false)
		synctest.Wait()
		var rows, notes, attempts int
		require.NoError(t, f.db.QueryRow("SELECT count(*) FROM inbox").Scan(&rows))
		require.Equal(t, 1, rows)
		require.NoError(t, f.db.QueryRow("SELECT count(*) FROM model_events WHERE kind='error'").Scan(&notes))
		require.Equal(t, 1, notes)
		require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
		require.Equal(t, 1, attempts)
		require.Empty(t, s.inputs)
	})
}

func TestInputThatCrashesTheModelBacksOffAndDies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan string, 2)
		f := newDeliveryRig(t, Config{NotifyOwner: func(_ context.Context, note string) error { notes <- note; return nil }})
		f.model.manualAck = true
		f.start(t)
		began := time.Now()
		id := f.enqueue(t, "room", "crash")
		attempts := 0
		for len(notes) == 0 && attempts < 20 {
			select {
			case s := <-f.model.opened:
				attempts++
				require.Equal(t, id, take(t, s.inputs).ID)
				close(s.events)
			case <-time.After(5 * time.Minute):
			}
			synctest.Wait()
		}
		require.Equal(t, 8, attempts)
		require.Contains(t, take(t, notes), "failed after 8 attempts: model process exited")
		require.Equal(t, 127*time.Second, time.Since(began))
		f.status(t, id, domain.InboxDead)
		require.Empty(t, f.model.opened)
	})
}

func TestBufferedStartSurvivesShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck = true
		sent := make(chan domain.UserInput, 2)
		f.model.send = func(ctx context.Context, input domain.UserInput) error {
			sent <- input
			if input.Text == "blocked" {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}
		stop := f.start(t)
		first := f.enqueue(t, "room", "started")
		s := take(t, f.model.opened)
		require.Equal(t, first, take(t, sent).ID)
		time.Sleep(100 * time.Millisecond)
		second := f.enqueue(t, "room", "blocked")
		require.Equal(t, second, take(t, sent).ID)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: first}
		stop()
		f.status(t, first, domain.InboxDone)
		f.status(t, second, domain.InboxPending)
		for _, id := range []int64{first, second} {
			var attempts int
			require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
			require.Zero(t, attempts)
		}
	})
}

func TestCanceledDeliveryResultBeforeRetirement(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.model.send = func(ctx context.Context, _ domain.UserInput) error {
		<-ctx.Done()
		return ctx.Err()
	}
	f.runner = New(f.config, f.inbox, repository.NewScheduleRepository(f.db), f.sessions, repository.NewEventRepository(f.db), f.model, &hubFake{closed: make(chan domain.SessionKey, 1)})
	id := f.enqueue(t, "room", "blocked")
	_, err := f.runner.pass(ctx)
	require.NoError(t, err)
	opened := take(t, f.runner.results)
	require.Equal(t, modelOpened, opened.kind)
	require.NoError(t, f.runner.handle(ctx, opened))
	cancel()
	// Start can select the delivery result before it selects shutdown and retires the process.
	out := take(t, f.runner.results)
	require.Equal(t, inputDeliveryFinished, out.kind)
	require.NoError(t, f.runner.handle(ctx, out))
	f.runner.retire(out.process, reconcilerShuttingDown)
	exit := take(t, f.runner.results)
	require.Equal(t, pumpExited, exit.kind)
	require.NoError(t, f.runner.handle(ctx, exit))
	var attempts int
	require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
	require.Zero(t, attempts)
}

func TestLateInputStartDoesNotRecreateTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck = true
		f.start(t)
		id := f.enqueue(t, "room", "first")
		s := take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		f.turn(t, false)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
		f.status(t, id, domain.InboxDone)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: id, Err: errors.New("duplicate")}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: -1}
		synctest.Wait()
		saved, err := f.sessions.Get(t.Context(), domain.MainSessionKey)
		require.NoError(t, err)
		require.Nil(t, saved.Turn)
		var attempts int
		require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
		require.Zero(t, attempts)
	})
}

func TestUnstartedTaskDoesNotBlockNextTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck, f.model.idle = true, true
		f.start(t)
		item := taskItem("first", "work")
		item.Payload.Continuations = 1
		id, err := f.inbox.Enqueue(t.Context(), item)
		require.NoError(t, err)
		f.runner.Notify()
		s := take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		saved := f.turn(t, true)
		require.Equal(t, id, saved.Turn.InputID)
		require.Zero(t, saved.Turn.Continuations)
		f.status(t, id, domain.InboxDispatched)
		next, err := f.inbox.Enqueue(t.Context(), taskItem("next", "next"))
		require.NoError(t, err)
		f.runner.Notify()
		require.Equal(t, next, take(t, s.inputs).ID)
		synctest.Wait()
		require.Empty(t, f.model.opened)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		for _, inputID := range []int64{id, next} {
			s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: inputID}
			f.status(t, inputID, domain.InboxDone)
			require.Equal(t, 1, f.turn(t, true).Turn.Continuations)
		}
	})
}

func TestQueuedContinuationRaisesTurnCount(t *testing.T) {
	for name, cut := range map[string]bool{"started": false, "restart before acknowledgement": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{})
				f.model.manualAck = true
				stop := f.start(t)
				first := f.enqueue(t, "room", "first")
				s := take(t, f.model.opened)
				take(t, s.inputs)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: first}
				f.status(t, first, domain.InboxDone)
				item := taskItem("continued", "continued")
				item.Payload.Continuations = 1
				id, err := f.inbox.Enqueue(t.Context(), item)
				require.NoError(t, err)
				f.runner.Notify()
				require.Equal(t, id, take(t, s.inputs).ID)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				f.turn(t, false)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
				require.Equal(t, id, f.turn(t, true).Turn.InputID)
				if cut {
					stop()
					f.start(t)
					s = take(t, f.model.opened)
					require.Equal(t, id, take(t, s.inputs).ID)
					s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
				f.status(t, id, domain.InboxDone)
				require.Equal(t, 1, f.turn(t, true).Turn.Continuations)
				close(s.events)
				take(t, s.closed)
				synctest.Wait()
				active, err := f.inbox.Active(t.Context())
				require.NoError(t, err)
				require.Empty(t, active)
				require.Empty(t, f.model.opened)
			})
		})
	}
}

func TestLateInputStartDoesNotCountInNextTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck = true
		f.start(t)
		item := taskItem("continued", "continued")
		item.Payload.Continuations = 1
		first, err := f.inbox.Enqueue(t.Context(), item)
		require.NoError(t, err)
		f.runner.Notify()
		s := take(t, f.model.opened)
		require.Equal(t, first, take(t, s.inputs).ID)
		f.turn(t, true)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		f.turn(t, false)
		next := f.enqueue(t, "another-room", "next")
		require.Equal(t, next, take(t, s.inputs).ID)
		f.turn(t, true)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: first}
		f.status(t, first, domain.InboxDone)
		require.Zero(t, f.turn(t, true).Turn.Continuations)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: next}
		f.status(t, next, domain.InboxDone)
		require.Zero(t, f.turn(t, true).Turn.Continuations)
	})
}
