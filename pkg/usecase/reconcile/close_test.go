package reconcile

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/prompts"
	"github.com/stretchr/testify/require"
)

func TestIdleProcessStaysOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.idle = true
		f.start(t)
		id := f.enqueue(t, "room", "first input")
		s := take(t, f.model.opened)
		take(t, s.inputs)
		f.status(t, id, domain.InboxDone)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		f.turn(t, false)
		require.True(t, s.Idle())
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		require.Empty(t, s.closed)
		require.Empty(t, f.hub.closed)
		id = f.enqueue(t, "room", "after idle")
		require.Equal(t, id, take(t, s.inputs).ID)
		require.Empty(t, f.model.opened)
	})
}

func TestRestClosesAtIdleAndStartsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{})
		f.model.manualAck, f.model.idle = true, true
		f.start(t)
		id := f.enqueue(t, "room", "save memory")
		s := take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		f.turn(t, true)
		ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
		for range 2 {
			_, err := f.runner.rest(ctx, nil)
			require.NoError(t, err)
			saved, err := f.sessions.Get(t.Context(), domain.MainSessionKey)
			require.NoError(t, err)
			require.Empty(t, saved.ResumeToken)
			require.NotNil(t, saved.Turn)
		}
		synctest.Wait()
		require.Empty(t, s.closed)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		f.turn(t, false)
		synctest.Wait()
		require.Empty(t, s.closed)

		s.busy.Store(true)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
		f.status(t, id, domain.InboxDone)
		next := f.enqueue(t, "room", "input after rest")
		require.Equal(t, next, take(t, s.inputs).ID)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: next}
		f.status(t, next, domain.InboxDone)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		require.Empty(t, f.turn(t, false).ResumeToken)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		require.Empty(t, s.closed)
		require.Empty(t, f.model.opened)

		s.events <- domain.ModelEvent{Kind: domain.ModelEventBackgroundDone}
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
		synctest.Wait()
		require.Empty(t, s.closed)
		s.busy.Store(false)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		take(t, s.closed)
		id = f.enqueue(t, "room", "fresh input")
		s = take(t, f.model.opened)
		require.Empty(t, s.config.ResumeToken)
		require.Equal(t, id, take(t, s.inputs).ID)
	})
}

func TestRestWithCompactClosesWhenBothEnd(t *testing.T) {
	for name, order := range map[string][]sessionAction{
		"compact then rest": {compactSession, restSession},
		"rest then compact": {restSession, compactSession},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{})
				f.model.idle = true
				f.start(t)
				id := f.enqueue(t, "room", "work")
				s := take(t, f.model.opened)
				take(t, s.inputs)
				f.status(t, id, domain.InboxDone)
				s.background.Store(true)
				ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
				for _, action := range order {
					require.NoError(t, f.runner.requestSessionAction(ctx, action))
				}
				require.EqualValues(t, 1, s.compacts.Load())

				s.busy.Store(true)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				require.Empty(t, f.turn(t, false).ResumeToken)
				s.background.Store(false)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventBackgroundDone}
				synctest.Wait()
				require.Empty(t, s.closed)
				s.busy.Store(false)
				s.config.OnCompactionDone()
				take(t, s.closed)
				id = f.enqueue(t, "room", "fresh input")
				s = take(t, f.model.opened)
				require.Empty(t, s.config.ResumeToken)
				require.Equal(t, id, take(t, s.inputs).ID)
			})
		})
	}
}

func TestRestStaysFreshAcrossRestartBeforeIdle(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	stop := f.start(t)
	id := f.enqueue(t, "room", "save before restart")
	s := take(t, f.model.opened)
	take(t, s.inputs)
	f.status(t, id, domain.InboxDone)
	_, err := f.runner.rest(domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey}), nil)
	require.NoError(t, err)
	s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
	require.Empty(t, f.turn(t, false).ResumeToken)
	stop()
	f.start(t)
	id = f.enqueue(t, "room", "after restart")
	s = take(t, f.model.opened)
	require.Empty(t, s.config.ResumeToken)
	require.Equal(t, id, take(t, s.inputs).ID)
}

func TestRestDispatchesReadyInputBeforeClose(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	r := New(Config{}, f.inbox, repository.NewScheduleRepository(f.db), f.sessions, repository.NewEventRepository(f.db), nil, &hubFake{closed: make(chan domain.SessionKey, 1)})
	p := &process{key: domain.MainSessionKey, closeAtIdle: true, model: &sessionFake{idle: true}, inputs: make(chan domain.InboxItem, 1), cancel: func() {}, turn: &domain.SessionTurn{}}
	r.live[p.key] = p
	id, err := f.inbox.Enqueue(t.Context(), domain.InboxItem{SourceKey: "ready", SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation, ReadyAt: time.Now(), Payload: domain.InboxPayload{Input: domain.UserInput{Text: "arrived before close"}}})
	require.NoError(t, err)
	finish := domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
	require.NoError(t, r.handle(t.Context(), result{kind: modelEventReceived, process: p, event: &finish}))
	_, err = r.pass(t.Context())
	require.NoError(t, err)
	require.False(t, p.closing)
	require.Equal(t, id, take(t, p.inputs).ID)
	require.Equal(t, domain.MainSessionKey, p.delivering.SessionKey)
	require.NoError(t, r.handle(t.Context(), result{kind: inputDeliveryFinished, process: p}))
	start := domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
	require.NoError(t, r.handle(t.Context(), result{kind: modelEventReceived, process: p, event: &start}))
	require.NoError(t, r.handle(t.Context(), result{kind: modelEventReceived, process: p, event: &finish}))
	_, err = r.pass(t.Context())
	require.NoError(t, err)
	require.True(t, p.closing)
	require.Equal(t, "rest", p.reason)
	var status domain.InboxStatus
	require.NoError(t, f.db.QueryRow("SELECT status FROM inbox WHERE id=?", id).Scan(&status))
	require.Equal(t, domain.InboxDone, status)
}

func TestRestScheduleIsAnOrdinaryInput(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	f.model.idle = true
	require.NoError(t, f.sessions.Save(t.Context(), domain.Session{Key: domain.MainSessionKey, ResumeToken: "conversation-token", Context: &domain.SessionContext{Conversation: "room"}}))
	require.NoError(t, repository.NewScheduleRepository(f.db).Save(t.Context(), domain.Schedule{Name: domain.RestSchedule, Cron: "0 4 * * *", TZ: "UTC", NextRun: time.Now()}))
	f.start(t)
	s := take(t, f.model.opened)
	require.Equal(t, domain.MainSessionKey, s.config.Key)
	require.Equal(t, "conversation-token", s.config.ResumeToken)
	input := take(t, s.inputs)
	require.Equal(t, prompts.Render("rest", nil), input.Text)
	f.status(t, input.ID, domain.InboxDone)
	s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
	require.Equal(t, "resume-token", f.turn(t, false).ResumeToken)
	active, err := f.inbox.Active(t.Context())
	require.NoError(t, err)
	require.Empty(t, active)
	saved, err := f.sessions.Get(t.Context(), domain.MainSessionKey)
	require.NoError(t, err)
	require.Equal(t, "resume-token", saved.ResumeToken)
	require.Empty(t, f.model.opened)
	require.Empty(t, s.closed)
}

func TestRestRequiresAnActiveSession(t *testing.T) {
	r := New(Config{}, nil, nil, nil, nil, &modelFake{}, nil)
	tool := r.Tools()[3]
	require.Equal(t, "session_rest", tool.Name)
	_, err := tool.Handler(t.Context(), nil)
	require.ErrorContains(t, err, "no longer active")
}

func TestWatchCanCompactAndRestTheMainSession(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	f.start(t)
	f.enqueue(t, "room", "work")
	s := take(t, f.model.opened)
	take(t, s.inputs)
	f.turn(t, true)
	ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: "watch:1"})
	_, err := f.runner.compact(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, int32(1), s.compacts.Load())
	_, err = f.runner.rest(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, f.turn(t, true).ResumeToken)
}
