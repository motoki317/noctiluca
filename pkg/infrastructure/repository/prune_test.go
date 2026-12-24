package repository_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

func TestPrune(t *testing.T) {
	db := openDB(t)
	inbox := repository.NewInboxRepository(db)
	before := time.Now().Add(-domain.Retention)
	old, recent := before.Add(-time.Second), before.Add(time.Second)

	const oldModelEvents = 1100
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i<?)
		INSERT INTO model_events(session_key,kind,text,tool_call,error,recorded_at) SELECT 'main','text',i,'null','',iif(i<?,?,?) FROM n`,
		oldModelEvents, oldModelEvents, old.UTC(), recent.UTC())
	require.NoError(t, err)
	insert := func(item domain.InboxItem, status domain.InboxStatus, at time.Time) int64 {
		item.ReadyAt, item.Status = at, status
		id, err := inbox.Enqueue(t.Context(), item)
		require.NoError(t, err)
		require.NotZero(t, id)
		return id
	}
	insert(inboxItem("old done"), domain.InboxDone, old)
	insert(inboxItem("old dead"), domain.InboxDead, old)
	insert(inboxItem("recent done"), domain.InboxDone, recent)
	insert(inboxItem("old pending"), domain.InboxPending, old)
	insert(inboxItem("old dispatched"), domain.InboxDispatched, old)
	insert(domain.NewOwnerNotice("old notice", "login failed"), domain.InboxDone, old)
	insert(inboxItem("events/build/old"), domain.InboxDone, old)
	opening := insert(inboxItem("opened the current turn"), domain.InboxDone, old)
	require.NoError(t, repository.NewSessionRepository(db).Save(t.Context(), domain.Session{Key: domain.MainSessionKey, Turn: &domain.SessionTurn{InputID: opening}}))

	calls := 1
	for ; ; calls++ {
		more, err := inbox.Prune(t.Context(), before)
		require.NoError(t, err)
		if !more {
			break
		}
	}
	require.Greater(t, calls, 2, "one call must not delete everything, because it blocks other queries")

	var texts string
	require.NoError(t, db.QueryRow("SELECT group_concat(text) FROM model_events").Scan(&texts))
	require.Equal(t, fmt.Sprint(oldModelEvents), texts)
	for key, isNew := range map[string]bool{
		"old done": true, "old dead": true,
		"recent done": false, "old pending": false, "old dispatched": false, "old notice": false, "events/build/old": false, "opened the current turn": false,
	} {
		id, err := inbox.Enqueue(t.Context(), inboxItem(key))
		require.NoError(t, err)
		require.Equal(t, isNew, id != 0, "a second delivery of %q", key)
	}
}
