package repository_test

import (
	"crypto/rand"
	"database/sql"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/stretchr/testify/require"
)

func inboxItem(source string) domain.InboxItem {
	return domain.InboxItem{SourceKey: source, SessionKey: "room", Lane: domain.LaneConversation, ReadyAt: time.Now().UTC(), Payload: domain.InboxPayload{Input: domain.UserInput{Text: "hello"}}}
}
func receive(t *testing.T, db *sql.DB, event domain.InboundEvent) {
	t.Helper()
	inserted, err := repository.NewInboxRepository(db).Receive(t.Context(), event, inboxItem(rand.Text()))
	require.NoError(t, err)
	require.True(t, inserted)
}
func TestInboxAtomicReceiveAndRetry(t *testing.T) {
	db := openDB(t)
	r := repository.NewInboxRepository(db)
	item := inboxItem("event:1")
	event := domain.InboundEvent{Kind: domain.InboundEventMessage, Conversation: "room", Sender: domain.Sender{ID: "member", Kind: domain.SenderHuman}, ReceivedAt: item.ReadyAt}
	inserted, err := r.Receive(t.Context(), event, item)
	require.NoError(t, err)
	require.True(t, inserted)
	inserted, err = r.Receive(t.Context(), event, item)
	require.NoError(t, err)
	require.False(t, inserted)
	var count int
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT count(*) FROM events WHERE conversation=?", event.Conversation).Scan(&count))
	require.Equal(t, 1, count)
	item.SourceKey = "event:bad"
	event.Kind = "invalid"
	_, err = r.Receive(t.Context(), event, item)
	require.Error(t, err)
	items, err := r.Active(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 1)
	ok, err := r.Claim(t.Context(), items[0].ID)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = r.Claim(t.Context(), items[0].ID)
	require.NoError(t, err)
	require.False(t, ok)
	retry := time.Now().Add(time.Second).UTC()
	dead, err := r.Fail(t.Context(), items[0].ID, "model failed", 2, retry)
	require.NoError(t, err)
	require.False(t, dead)
	items, err = r.Active(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, items[0].Attempts)
	require.Equal(t, retry, items[0].RetryAt)
	_, err = r.Claim(t.Context(), items[0].ID)
	require.NoError(t, err)
	dead, err = r.Fail(t.Context(), items[0].ID, "model failed again", 2, retry)
	require.NoError(t, err)
	require.True(t, dead)
	dead, err = r.Fail(t.Context(), items[0].ID, "duplicate callback", 2, retry)
	require.NoError(t, err)
	require.False(t, dead)
}
func TestInboxStatesAndWatchOutcome(t *testing.T) {
	db := openDB(t)
	r := repository.NewInboxRepository(db)
	first, err := r.Enqueue(t.Context(), inboxItem("one"))
	require.NoError(t, err)
	_, err = r.Enqueue(t.Context(), inboxItem("two"))
	require.NoError(t, err)
	_, err = r.Claim(t.Context(), first)
	require.NoError(t, err)
	watches := repository.NewWatchRepository(db)
	id, err := watches.Add(t.Context(), domain.Watch{Command: "do work", CWD: "/work", Item: inboxItem("")})
	require.NoError(t, err)
	items, err := r.Active(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, domain.InboxDispatched, items[0].Status)
	require.Equal(t, domain.InboxPending, items[1].Status)
	unfinished, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, unfinished, 1)
	require.NoError(t, watches.Complete(t.Context(), id, "interrupted by restart; exit unknown", time.Now()))
	require.NoError(t, watches.Complete(t.Context(), id, "duplicate", time.Now()))
	unfinished, err = watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Empty(t, unfinished)
	items, err = r.Active(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Equal(t, "interrupted by restart; exit unknown", items[2].Payload.Input.Text)
}
func TestScheduleFireIsAtomicAndCoalesces(t *testing.T) {
	db := openDB(t)
	r := repository.NewInboxRepository(db)
	schedules := repository.NewScheduleRepository(db)
	s := domain.Schedule{Name: "daily", Cron: "0 4 * * *", TZ: "UTC", NextRun: time.Now().Add(-48 * time.Hour).UTC()}
	require.NoError(t, schedules.Save(t.Context(), s))
	next := time.Now().Add(time.Hour).UTC()
	item := inboxItem("schedule:daily:old")
	invalid := item
	invalid.Lane = "invalid"
	require.Error(t, r.Fire(t.Context(), s, next, &invalid))
	saved, err := schedules.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, s.NextRun, saved[0].NextRun)
	require.NoError(t, r.Fire(t.Context(), s, next, &item))
	require.NoError(t, r.Fire(t.Context(), s, next, &item))
	items, err := r.Active(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 1)
	saved, err = schedules.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, next, saved[0].NextRun)
}

func TestScheduleTimingUpdate(t *testing.T) {
	r := repository.NewScheduleRepository(openDB(t))
	s := domain.Schedule{Name: "daily", Cron: "0 4 * * *", TZ: "UTC", NextRun: time.Now().UTC()}
	require.NoError(t, r.Save(t.Context(), s))
	original := s.NextRun
	s.NextRun = s.NextRun.Add(time.Hour)
	require.NoError(t, r.Save(t.Context(), s))
	saved, err := r.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, original, saved[0].NextRun)
	s.Cron = "* * * * *"
	require.NoError(t, r.Save(t.Context(), s))
	saved, err = r.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, s.NextRun, saved[0].NextRun)
}

func TestInboxFailureRollsBackWithoutNotice(t *testing.T) {
	db := openDB(t)
	r := repository.NewInboxRepository(db)
	item := inboxItem("schedule:daily:2026-11-14T00:00:00Z")
	item.Lane = domain.LaneTask
	id, err := r.Enqueue(t.Context(), item)
	require.NoError(t, err)
	claimed, err := r.Claim(t.Context(), id)
	require.NoError(t, err)
	require.True(t, claimed)
	_, err = db.Exec(`CREATE TRIGGER fail_notice BEFORE INSERT ON inbox WHEN NEW.source_key LIKE 'failure:%' BEGIN SELECT RAISE(FAIL, 'notice unavailable'); END`)
	require.NoError(t, err)
	_, err = r.Fail(t.Context(), id, "delivery failed", 1, time.Now())
	require.ErrorContains(t, err, "notice unavailable")
	var status domain.InboxStatus
	var lastError string
	var attempts int
	require.NoError(t, db.QueryRow("SELECT status,attempts,last_error FROM inbox WHERE id=?", id).Scan(&status, &attempts, &lastError))
	require.Equal(t, domain.InboxDispatched, status)
	require.Zero(t, attempts)
	require.Empty(t, lastError)
}

func TestOnlyOwnerNoticeSessionsNeverDie(t *testing.T) {
	r := repository.NewInboxRepository(openDB(t))
	for _, item := range []domain.InboxItem{
		domain.NewOwnerNotice("empty", ""),
		{SourceKey: "legacy", SessionKey: "room", Lane: domain.LaneConversation, Payload: domain.InboxPayload{Notice: "unused"}},
	} {
		item.Status = domain.InboxDispatched
		id, err := r.Enqueue(t.Context(), item)
		require.NoError(t, err)
		dead, err := r.Fail(t.Context(), id, "failed", 1, time.Now())
		require.NoError(t, err)
		require.Equal(t, item.SessionKey == "room", dead)
	}
	active, err := r.Active(t.Context())
	require.NoError(t, err)
	require.Len(t, active, 2)
	require.Equal(t, "empty", active[0].SourceKey)
	require.Equal(t, 1, active[0].Attempts)
	require.Contains(t, active[1].Payload.Notice, "for room failed after 1 attempts")
}

func TestWatchDeadlineReopen(t *testing.T) {
	cfg := repository.Config{Path: t.TempDir() + "/db"}
	db, err := repository.New(t.Context(), cfg)
	require.NoError(t, err)
	_, err = db.Exec(`DROP TABLE watch_deadlines; INSERT INTO watches(command,cwd,item) VALUES('true','/','{}')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = repository.New(t.Context(), cfg)
	require.NoError(t, err)
	deadline := time.Now().UTC().Add(time.Hour)
	id, err := repository.NewWatchRepository(db).Add(t.Context(), domain.Watch{Command: "true", Deadline: deadline})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = repository.New(t.Context(), cfg)
	require.NoError(t, err)
	defer db.Close()
	rows, err := repository.NewWatchRepository(db).Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		if row.ID == id {
			require.Equal(t, deadline, row.Deadline)
		} else {
			require.Zero(t, row.Deadline)
		}
	}
}
