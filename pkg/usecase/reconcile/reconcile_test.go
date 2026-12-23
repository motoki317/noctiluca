package reconcile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/followups"
	"github.com/motoki317/noctiluca/prompts"
	"github.com/stretchr/testify/require"
)

func testProcedure(_ context.Context, name string, _ string) (string, error) {
	return "procedure: " + name, nil
}

type modelFake struct {
	manualAck    bool
	idle         bool
	openErr      error
	send         func(context.Context, domain.UserInput) error
	opened       chan *sessionFake
	closeWait    <-chan struct{}
	noCompaction bool
}

func (m *modelFake) CanCompact() bool { return !m.noCompaction }

func (m *modelFake) Open(ctx context.Context, c domain.ModelSessionConfig) (domain.ModelSession, error) {
	if m.openErr != nil {
		return nil, m.openErr
	}
	s := &sessionFake{config: c, send: m.send, manualAck: m.manualAck, idle: m.idle, closeWait: m.closeWait, inputs: make(chan domain.UserInput, 4), events: make(chan domain.ModelEvent, 8), closed: make(chan struct{})}
	m.opened <- s
	return s, nil
}

type sessionFake struct {
	manualAck  bool
	idle       bool
	busy       atomic.Bool
	background atomic.Bool
	tokens     atomic.Int64
	compacts   atomic.Int32
	compacting atomic.Bool
	send       func(context.Context, domain.UserInput) error
	config     domain.ModelSessionConfig
	closeWait  <-chan struct{}
	inputs     chan domain.UserInput
	events     chan domain.ModelEvent
	closed     chan struct{}
	once       sync.Once
}

func (s *sessionFake) Send(ctx context.Context, in domain.UserInput) (err error) {
	defer func() {
		if err == nil && !s.manualAck {
			s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
			s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: in.ID}
		}
	}()
	if s.send != nil {
		return s.send(ctx, in)
	}
	if in.Text == "send-error" {
		return errors.New("send failed")
	}
	select {
	case s.inputs <- in:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *sessionFake) Events() <-chan domain.ModelEvent { return s.events }
func (s *sessionFake) ResumeToken() string              { return "resume-token" }
func (s *sessionFake) ContextTokens() int               { return int(s.tokens.Load()) }
func (s *sessionFake) Compacting() bool                 { return s.compacting.Load() }
func (s *sessionFake) Compact()                         { s.compacts.Add(1) }
func (s *sessionFake) BackgroundRunning() bool          { return s.background.Load() }
func (s *sessionFake) Idle() bool {
	return s.idle && !s.busy.Load() && !s.background.Load()
}
func (s *sessionFake) Close() error {
	s.once.Do(func() {
		close(s.closed)
		if s.closeWait != nil {
			<-s.closeWait
		}
	})
	return nil
}

type hubFake struct {
	domain.ToolHub
	closed chan domain.SessionKey
}

func (h *hubFake) OpenSession(domain.SessionKey) (domain.MCPEndpoint, error) {
	return domain.MCPEndpoint{}, nil
}
func (h *hubFake) CloseSession(key domain.SessionKey) { h.closed <- key }
func take[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
		var zero T
		return zero
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func TestModelLifecycleLogs(t *testing.T) {
	for _, tt := range []struct {
		name       string
		failure    string
		adapterErr string
		reason     string
	}{
		{name: "failed turn and shutdown", failure: "model unavailable", adapterErr: "background turn failed", reason: "shutdown"},
		{name: "adapter error and process exit", adapterErr: "process exited unexpectedly", reason: "model process exited"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			synctest.Test(t, func(t *testing.T) {
				f := newDeliveryRig(t, Config{NotifyOwner: func(context.Context, string) error { return nil }})
				require.NoError(t, f.sessions.Save(t.Context(), domain.Session{Key: domain.MainSessionKey, ResumeToken: "saved-token"}))
				stop := f.start(t)
				id := f.enqueue(t, "room", "private-input-text")
				s := take(t, f.model.opened)
				take(t, s.inputs)
				f.status(t, id, domain.InboxDone)
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnStarted}
				if tt.failure != "" {
					s.events <- domain.ModelEvent{Kind: domain.ModelEventError, Err: errors.New(tt.failure)}
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				f.turn(t, false)
				synctest.Wait()
				require.Empty(t, f.runner.live[domain.MainSessionKey].lastError)
				finish := map[string]any{"level": "INFO", "msg": "Turn finished", "session": "main"}
				exit := map[string]any{"level": "INFO", "msg": "Model process exited", "session": "main", "reason": tt.reason}
				if tt.failure != "" {
					finish["error"] = tt.failure
				}
				if tt.reason == "model process exited" {
					exit["error"] = tt.adapterErr
				}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventError, Err: errors.New(tt.adapterErr)}
				s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
				synctest.Wait()
				if tt.reason == "model process exited" {
					close(s.events)
					synctest.Wait()
				}
				stop()

				var records []map[string]any
				for _, line := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
					var record map[string]any
					require.NoError(t, json.Unmarshal(line, &record))
					delete(record, "time")
					records = append(records, record)
				}
				require.Equal(t, []map[string]any{
					{"level": "INFO", "msg": "Model process started", "session": "main"},
					{"level": "INFO", "msg": "Turn started", "session": "main", "item": float64(id)},
					finish, exit,
				}, records)
			})
		})
	}
}

func TestNoticeHasNoModelLifecycleLogs(t *testing.T) {
	logs := captureLogs(t)
	f := newDeliveryRig(t, Config{NotifyOwner: func(context.Context, string) error { return nil }})
	id, err := f.inbox.Enqueue(t.Context(), domain.NewOwnerNotice("notice", "private-notice-text"))
	require.NoError(t, err)
	stop := f.start(t)
	f.status(t, id, domain.InboxDone)
	stop()
	require.Empty(t, f.model.opened)
	require.Empty(t, logs.String())
}

func TestTurnHasNoDeadlineAndCrashContinuesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan string, 4)
		f := newDeliveryRig(t, Config{NotifyOwner: func(_ context.Context, text string) error { notes <- text; return nil }})
		f.start(t)
		id, err := f.inbox.Enqueue(t.Context(), TaskItem("long", "silent command", ""))
		require.NoError(t, err)
		f.runner.Notify()
		s := take(t, f.model.opened)
		require.Equal(t, id, take(t, s.inputs).ID)
		f.status(t, id, domain.InboxDone)
		before := f.turn(t, true)
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		require.Equal(t, before.Turn, f.turn(t, true).Turn)
		require.Empty(t, notes)
		require.Empty(t, s.closed)
		require.Empty(t, f.hub.closed)
		require.Empty(t, f.model.opened)

		close(s.events)
		take(t, s.closed)
		s = take(t, f.model.opened)
		require.Equal(t, "resume-token", s.config.ResumeToken)
		continued := take(t, s.inputs)
		require.Contains(t, continued.Text, prompts.Render("interrupted", "model process exited"))
		f.status(t, continued.ID, domain.InboxDone)
		require.Equal(t, 1, f.turn(t, true).Turn.Continuations)
		close(s.events)
		take(t, s.closed)
		synctest.Wait()
		var continuations int
		require.NoError(t, f.db.QueryRow("SELECT count(*) FROM inbox WHERE source_key LIKE 'interrupted:%'").Scan(&continuations))
		require.Equal(t, 1, continuations)
		require.Empty(t, f.model.opened)
		require.Empty(t, notes)
	})
}

func TestOpenFailureRetriesAndRevokesGrants(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan string, 10)
		f := newDeliveryRig(t, Config{RetryDelay: 5 * time.Millisecond, MaxAttempts: 2, NotifyOwner: func(_ context.Context, note string) error { notes <- note; return nil }})
		f.model.openErr = errors.New("model unavailable")
		f.start(t)
		id := f.enqueue(t, "fail", "bad")
		for range 2 {
			require.Equal(t, domain.MainSessionKey, take(t, f.hub.closed))
		}
		f.status(t, id, domain.InboxDead)
		var attempts int
		require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
		require.Equal(t, 2, attempts)
		require.Contains(t, take(t, notes), "model unavailable")
		require.Empty(t, f.model.opened)
	})
}

func TestRejectedConversationKeepsSessionAndRejectsRow(t *testing.T) {
	var rejected atomic.Bool
	f := newDeliveryRig(t, Config{Accept: func(domain.SessionContext) bool { return !rejected.Load() }})
	f.start(t)
	id := f.enqueue(t, "room", "first")
	s := take(t, f.model.opened)
	take(t, s.inputs)
	f.status(t, id, domain.InboxDone)
	rejected.Store(true)
	next := f.enqueue(t, "room", "wake")
	f.status(t, next, domain.InboxDead)
	record, err := f.sessions.Get(t.Context(), domain.MainSessionKey)
	require.NoError(t, err)
	require.Equal(t, "resume-token", record.ResumeToken)
	require.Empty(t, f.model.opened)
	require.Empty(t, s.closed)
}

func TestNoticeRetrySurvivesRestart(t *testing.T) {
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "db")})
	require.NoError(t, err)
	defer db.Close()
	inbox := repository.NewInboxRepository(db)
	item := TaskItem("failed", "work", "")
	id, err := inbox.Enqueue(t.Context(), item)
	require.NoError(t, err)
	_, err = inbox.Claim(t.Context(), id)
	require.NoError(t, err)
	_, err = inbox.Fail(t.Context(), id, "bad model", 1, time.Now())
	require.NoError(t, err)
	makeRunner := func(notify func(context.Context, string) error) *Reconciler {
		return New(Config{RetryDelay: 10 * time.Millisecond, NotifyOwner: notify}, inbox, repository.NewScheduleRepository(db), repository.NewSessionRepository(db), repository.NewEventRepository(db), &modelFake{opened: make(chan *sessionFake, 1)}, &hubFake{closed: make(chan domain.SessionKey, 4)})
	}
	first := makeRunner(func(context.Context, string) error { return errors.New("network failed") })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- first.Start(ctx) }()
	require.Eventually(t, func() bool {
		items, err := inbox.Active(t.Context())
		return err == nil && len(items) == 1 && items[0].Attempts == 1 && items[0].Status == domain.InboxPending
	}, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, take(t, done))
	notes := make(chan string, 1)
	second := makeRunner(func(_ context.Context, n string) error { notes <- n; return nil })
	ctx, cancel = context.WithCancel(t.Context())
	go func() { done <- second.Start(ctx) }()
	require.Contains(t, take(t, notes), "bad model")
	require.Eventually(t, func() bool { items, err := inbox.Active(t.Context()); return err == nil && len(items) == 0 }, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, take(t, done))
}

func TestAllInputsReachMainInReadyOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan string, 1)
		f := newDeliveryRig(t, Config{Workdir: "/default", NotifyOwner: func(_ context.Context, text string) error { notes <- text; return nil }})
		f.model.manualAck = true
		at := time.Now()
		items := []domain.InboxItem{
			{SourceKey: "second", SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation, ReadyAt: at.Add(-time.Second)},
			{SourceKey: "first", SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation, ReadyAt: at.Add(-2 * time.Second)},
			TaskItem("daily", "task", "/task"),
			{SourceKey: "watch:1", SessionKey: domain.MainSessionKey, Lane: domain.LaneTask, ReadyAt: at},
			{SourceKey: "alarm:1", SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation, ReadyAt: at.Add(time.Minute)},
		}
		items[2].ReadyAt = at.Add(-time.Second)
		for i := range items {
			items[i].Payload.Input.Text = items[i].SourceKey
			id, err := f.inbox.Enqueue(t.Context(), items[i])
			require.NoError(t, err)
			items[i].ID = id
		}
		_, err := f.inbox.Enqueue(t.Context(), domain.NewOwnerNotice("notice-test", "owner notice"))
		require.NoError(t, err)
		f.start(t)
		s := take(t, f.model.opened)
		require.Equal(t, domain.MainSessionKey, s.config.Key)
		require.Equal(t, "/default", s.config.Workdir)
		for _, i := range []int{1, 0, 2, 3} {
			require.Equal(t, items[i].ID, take(t, s.inputs).ID)
		}
		synctest.Wait()
		require.Empty(t, s.inputs)
		require.Equal(t, "owner notice", take(t, notes))
		time.Sleep(time.Minute)
		require.Equal(t, items[4].ID, take(t, s.inputs).ID)
		require.Empty(t, f.model.opened)
		for _, item := range items {
			s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: item.ID}
			f.status(t, item.ID, domain.InboxDone)
		}
	})
}

func TestMainExitRedeliversUnstartedInput(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	f.model.manualAck = true
	f.start(t)
	id := f.enqueue(t, "room", "unstarted")
	s := take(t, f.model.opened)
	require.Equal(t, id, take(t, s.inputs).ID)
	f.status(t, id, domain.InboxDispatched)
	close(s.events)
	resumed := take(t, f.model.opened)
	require.Equal(t, domain.MainSessionKey, resumed.config.Key)
	require.Equal(t, "resume-token", resumed.config.ResumeToken)
	require.Equal(t, id, take(t, resumed.inputs).ID)
	resumed.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
	f.status(t, id, domain.InboxDone)
	var attempts int
	require.NoError(t, f.db.QueryRow("SELECT attempts FROM inbox WHERE id=?", id).Scan(&attempts))
	require.Zero(t, attempts)
}

func TestMainContextNudge(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	f.start(t)
	id := f.enqueue(t, "room", "unmeasured")
	s := take(t, f.model.opened)
	require.Equal(t, "unmeasured", take(t, s.inputs).Text)
	f.status(t, id, domain.InboxDone)

	for _, tc := range []struct {
		tokens int64
		text   string
		want   string
	}{
		{199999, "below", "below"},
		{200000, "threshold", prompts.Render("context", prompts.Context{Tokens: 200, Threshold: 200}) + "\n\nthreshold"},
		{201999, "above", prompts.Render("context", prompts.Context{Tokens: 201, Threshold: 200}) + "\n\nabove"},
		{100000, "compacted", "compacted"},
	} {
		s.tokens.Store(tc.tokens)
		id := f.enqueue(t, "room", tc.text)
		require.Equal(t, tc.want, take(t, s.inputs).Text)
		f.status(t, id, domain.InboxDone)
	}

	s.tokens.Store(200000)
	ctx := t.Context()
	item := TaskItem("repeat", "task on retry", "")
	item.Status = domain.InboxDispatched
	id, err := f.inbox.Enqueue(ctx, item)
	require.NoError(t, err)
	dead, err := f.inbox.Fail(ctx, id, "test failure", 3, time.Now())
	require.NoError(t, err)
	require.False(t, dead)
	f.runner.Notify()
	require.Equal(t, prompts.Render("context", prompts.Context{Tokens: 200, Threshold: 200})+"\n\n"+
		"An earlier attempt at this input failed: test failure. Check what it already did before you repeat a step.\n\n"+
		"task on retry", take(t, s.inputs).Text)
	f.status(t, id, domain.InboxDone)
}

func TestModelWithoutCompaction(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	f.model.noCompaction = true
	f.start(t)
	var names []string
	for _, tool := range f.runner.Tools() {
		names = append(names, tool.Name)
	}
	require.ElementsMatch(t, []string{"alarm_create", "alarm_list", "alarm_delete", "session_rest"}, names)

	id := f.enqueue(t, "room", "first")
	s := take(t, f.model.opened)
	require.Equal(t, "first", take(t, s.inputs).Text)
	f.status(t, id, domain.InboxDone)

	s.tokens.Store(200000)
	id = f.enqueue(t, "room", "second")
	require.Equal(t, "second", take(t, s.inputs).Text)
	f.status(t, id, domain.InboxDone)
}

func TestCompactRequestsLiveSession(t *testing.T) {
	f := newDeliveryRig(t, Config{})
	f.start(t)
	id := f.enqueue(t, "room", "work")
	s := take(t, f.model.opened)
	take(t, s.inputs)
	f.status(t, id, domain.InboxDone)
	tool := f.runner.Tools()[4]
	require.Equal(t, "session_compact", tool.Name)
	require.JSONEq(t, `{"type":"object","properties":{},"additionalProperties":false}`, string(tool.InputSchema))
	ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
	out, err := tool.Handler(ctx, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"compacting after this turn"}`, string(out))
	require.EqualValues(t, 1, s.compacts.Load())
	require.Equal(t, "resume-token", f.turn(t, true).ResumeToken)

	_, err = f.runner.rest(ctx, nil)
	require.NoError(t, err)
	_, err = tool.Handler(ctx, nil)
	require.ErrorContains(t, err, "closing when idle")
	require.EqualValues(t, 1, s.compacts.Load())
}

func TestCompactRequiresAnActiveSession(t *testing.T) {
	r := New(Config{}, nil, nil, nil, nil, &modelFake{}, nil)
	tool := r.Tools()[4]
	_, err := tool.Handler(t.Context(), nil)
	require.ErrorContains(t, err, "session context")
	ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
	_, err = tool.Handler(ctx, nil)
	require.ErrorIs(t, err, errInactiveSession)
	r.live[domain.MainSessionKey] = &process{key: domain.MainSessionKey, closing: true}
	_, err = tool.Handler(ctx, nil)
	require.ErrorIs(t, err, errInactiveSession)
}

func TestNoticeRoutingMatchesRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan string, 2)
		f := newDeliveryRig(t, Config{NotifyOwner: func(_ context.Context, text string) error { notes <- text; return nil }})
		items := []domain.InboxItem{
			domain.NewOwnerNotice("empty", ""),
			{SourceKey: "work", SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation, Payload: domain.InboxPayload{Notice: "unused", Input: domain.UserInput{Text: "work"}}},
		}
		for i := range items {
			items[i].Status = domain.InboxDispatched
			var err error
			items[i].ID, err = f.inbox.Enqueue(t.Context(), items[i])
			require.NoError(t, err)
		}
		f.start(t)
		require.Empty(t, take(t, notes))
		f.status(t, items[0].ID, domain.InboxDone)
		s := take(t, f.model.opened)
		require.Equal(t, domain.MainSessionKey, s.config.Key)
		require.Equal(t, items[1].ID, take(t, s.inputs).ID)
		f.status(t, items[1].ID, domain.InboxDone)
		require.Empty(t, f.model.opened)
		require.Empty(t, notes)
	})
}

func TestOwnerNoticeBypassesAcceptCheck(t *testing.T) {
	notes := make(chan string, 1)
	f := newDeliveryRig(t, Config{
		Accept:      func(domain.SessionContext) bool { return false },
		NotifyOwner: func(_ context.Context, text string) error { notes <- text; return nil },
	})
	f.start(t)
	id, err := f.inbox.Enqueue(t.Context(), domain.NewOwnerNotice("bypass-accept", "owner alert"))
	require.NoError(t, err)
	f.runner.Notify()
	require.Equal(t, "owner alert", take(t, notes))
	f.status(t, id, domain.InboxDone)
}

func TestMainFollowupReminder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan string, 1)
		f := newDeliveryRig(t, Config{NotifyOwner: func(_ context.Context, note string) error { notes <- note; return nil }})
		repo := repository.NewFollowupRepository(f.db)
		f.config.FollowupReminder = followups.Reminder(repo)
		for _, text := range []string{"first task", "second\ntask"} {
			_, err := repo.Create(t.Context(), text, "check")
			require.NoError(t, err)
		}
		f.start(t)
		f.enqueue(t, "room", "open")
		s := take(t, f.model.opened)
		check := func() {
			t.Helper()
			text := take(t, s.inputs).Text
			require.Contains(t, text, "1: first task\n  next: check\n- 2: second task\n  next: check")
		}
		check()
		s.tokens.Store(500)
		time.Sleep(15*time.Minute - time.Second)
		f.enqueue(t, "room", "early")
		require.Equal(t, "early", take(t, s.inputs).Text)
		time.Sleep(time.Second)
		f.enqueue(t, "room", "due")
		check()
		s.tokens.Store(0)
		f.enqueue(t, "room", "unknown")
		require.Equal(t, "unknown", take(t, s.inputs).Text)
		s.tokens.Store(100)
		f.enqueue(t, "room", "compacted")
		check()
		f.enqueue(t, "room", "stable")
		require.Equal(t, "stable", take(t, s.inputs).Text)
		for _, id := range []int64{1, 2} {
			_, err := repo.Delete(t.Context(), id)
			require.NoError(t, err)
		}
		time.Sleep(15 * time.Minute)
		f.enqueue(t, "room", "empty")
		require.Equal(t, "empty", take(t, s.inputs).Text)
		_, err := repo.Create(t.Context(), "third", "check")
		require.NoError(t, err)
		id, err := f.inbox.Enqueue(t.Context(), domain.NewOwnerNotice("notice", "notice"))
		require.NoError(t, err)
		f.runner.Notify()
		require.Equal(t, "notice", take(t, notes))
		f.status(t, id, domain.InboxDone)
		f.enqueue(t, "room", "new")
		require.Contains(t, take(t, s.inputs).Text, "3: third")
	})
}

func TestProcedureCountsAsFollowupReminder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{Procedure: func(_ context.Context, name, reminder string) (string, error) { return name + "\n" + reminder, nil }})
		repo := repository.NewFollowupRepository(f.db)
		f.config.FollowupReminder = followups.Reminder(repo)
		f.start(t)
		procedure := func(name string) {
			item := TaskItem(name, "", "")
			item.Payload.Procedure = name
			_, err := f.inbox.Enqueue(t.Context(), item)
			require.NoError(t, err)
			f.runner.Notify()
		}
		procedure(domain.RestSchedule)
		s := take(t, f.model.opened)
		require.Equal(t, "rest\n", take(t, s.inputs).Text)
		_, err := repo.Create(t.Context(), "open work", "check")
		require.NoError(t, err)
		f.enqueue(t, "room", "new")
		require.Contains(t, take(t, s.inputs).Text, "open work")
		time.Sleep(10 * time.Minute)
		procedure(domain.HeartbeatSchedule)
		text := take(t, s.inputs).Text
		require.True(t, strings.HasPrefix(text, "heartbeat\n"))
		require.Equal(t, 1, strings.Count(text, "1: open work\n  next: check"))
		time.Sleep(5 * time.Minute)
		f.enqueue(t, "room", "after")
		require.Equal(t, "after", take(t, s.inputs).Text)
	})
}

func TestCompactionBetweenInputs(t *testing.T) {
	f := newDeliveryRig(t, Config{FollowupReminder: func(context.Context) (string, error) { return "open work", nil }})
	f.start(t)
	f.enqueue(t, "room", "first")
	s := take(t, f.model.opened)
	require.Contains(t, take(t, s.inputs).Text, "open work")
	s.tokens.Store(10000)
	f.enqueue(t, "room", "before")
	require.Equal(t, "before", take(t, s.inputs).Text)
	s.config.OnCompactionDone(false)
	f.enqueue(t, "room", "failed")
	require.Equal(t, "failed", take(t, s.inputs).Text)
	s.tokens.Store(30000)
	s.config.OnCompactionDone(true)
	f.enqueue(t, "room", "after")
	require.Contains(t, take(t, s.inputs).Text, "open work")
}

func TestInputDuringRequestedCompaction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{FollowupReminder: func(context.Context) (string, error) { return "open work", nil }})
		f.start(t)
		id := f.enqueue(t, "room", "first")
		s := take(t, f.model.opened)
		require.Contains(t, take(t, s.inputs).Text, "open work")
		f.status(t, id, domain.InboxDone)
		ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
		_, err := f.runner.compact(ctx, nil)
		require.NoError(t, err)
		id = f.enqueue(t, "room", "stop")
		require.Equal(t, "stop", take(t, s.inputs).Text)
		f.status(t, id, domain.InboxDone)
		s.compacting.Store(true)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		f.enqueue(t, "room", "during")
		synctest.Wait()
		require.Empty(t, s.inputs)
		s.compacting.Store(false)
		s.config.OnCompactionDone(true)
		require.Equal(t, "open work\n\nduring", take(t, s.inputs).Text)
		f.enqueue(t, "room", "next")
		require.Equal(t, "next", take(t, s.inputs).Text)
	})
}

func TestRefusedReminderRetriesUntilAccepted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDeliveryRig(t, Config{FollowupReminder: func(context.Context) (string, error) { return "open work", nil }})
		f.model.manualAck = true
		f.start(t)
		id := f.enqueue(t, "room", "first")
		s := take(t, f.model.opened)
		require.Contains(t, take(t, s.inputs).Text, "open work")
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: id, Err: errors.New("busy")}
		retry := take(t, s.inputs)
		require.Equal(t, id, retry.ID)
		require.Contains(t, retry.Text, "open work")
		time.Sleep(10 * time.Minute)
		s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
		f.status(t, id, domain.InboxDone)
		time.Sleep(5 * time.Minute)
		f.enqueue(t, "room", "next")
		require.Equal(t, "next", take(t, s.inputs).Text)
	})
}

func TestReminderAcknowledgedAfterCompaction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		queued bool
		want   string
	}{
		{"input started after compaction", true, "next"},
		{"only the acknowledgement was delayed", false, "open work\n\nnext"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeliveryRig(t, Config{FollowupReminder: func(context.Context) (string, error) { return "open work", nil }})
			f.model.manualAck = true
			f.start(t)
			id := f.enqueue(t, "room", "queued")
			s := take(t, f.model.opened)
			require.Contains(t, take(t, s.inputs).Text, "open work")
			s.config.OnCompactionDone(true)
			s.events <- domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id, QueuedAcrossCompaction: tc.queued}
			f.status(t, id, domain.InboxDone)
			f.enqueue(t, "room", "next")
			require.Equal(t, tc.want, take(t, s.inputs).Text)
		})
	}
}

func TestAlarmsWakeAndAdvance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		f := newDeliveryRig(t, Config{})
		repo := repository.NewScheduleRepository(f.db)
		require.NoError(t, repo.Save(ctx, domain.Schedule{Name: "legacy", Cron: "* * * * *", TZ: "UTC", NextRun: time.Now()}))
		for _, a := range []domain.Alarm{{Prompt: "later", NextRun: time.Now().Add(-time.Minute)}, {Prompt: "earlier", NextRun: time.Now().Add(-time.Hour)}} {
			_, err := repo.CreateAlarm(ctx, a)
			require.NoError(t, err)
		}
		f.start(t)
		s := take(t, f.model.opened)
		require.Equal(t, "earlier", take(t, s.inputs).Text)
		require.Equal(t, "later", take(t, s.inputs).Text)
		synctest.Wait()
		require.Empty(t, s.inputs)
		tools := f.runner.Tools()
		at := time.Now().UTC().Add(30 * time.Second)
		created, err := tools[0].Handler(ctx, []byte(`{"prompt":"once","at":"`+at.Format(time.RFC3339)+`"}`))
		require.NoError(t, err)
		time.Sleep(29 * time.Second)
		require.Empty(t, s.inputs)
		time.Sleep(time.Second)

		input := take(t, s.inputs)
		require.Equal(t, "once", input.Text)
		var alarm domain.Alarm
		require.NoError(t, json.Unmarshal(created, &alarm))
		var lane domain.Lane
		var name string
		require.NoError(t, f.db.QueryRowContext(ctx, `SELECT lane,json_extract(payload,'$.Context.TaskName') FROM inbox WHERE id=?`, input.ID).Scan(&lane, &name))
		require.Equal(t, domain.LaneTask, lane)
		require.Equal(t, fmt.Sprintf("alarm %d", alarm.ID), name)
		list, err := tools[1].Handler(ctx, nil)
		require.NoError(t, err)
		require.JSONEq(t, `[]`, string(list))
		_, err = tools[2].Handler(ctx, []byte(fmt.Sprintf(`{"id":%d}`, alarm.ID)))
		require.ErrorIs(t, err, domain.ErrNotFound)
		_, err = tools[0].Handler(ctx, []byte(`{"prompt":"repeat","cron":"* * * * *","tz":"UTC"}`))
		require.NoError(t, err)
		time.Sleep(30 * time.Second)
		require.Equal(t, "repeat", take(t, s.inputs).Text)
		alarms, err := repo.ListAlarms(ctx)
		require.NoError(t, err)
		require.Len(t, alarms, 1)
		require.Equal(t, at.Add(90*time.Second), alarms[0].NextRun)
		time.Sleep(time.Minute)
		require.Equal(t, "repeat", take(t, s.inputs).Text)
	})
}
