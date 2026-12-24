package repository_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/stretchr/testify/require"
)

func TestRowsFromFirstReleaseRemainReadable(t *testing.T) {
	config := repository.Config{Path: filepath.Join(t.TempDir(), "legacy.db")}
	db, err := repository.New(t.Context(), config)
	require.NoError(t, err)
	at := time.Now().UTC()
	const info = `{"Actor":"member","Conversation":"room","Direct":true,"Workdir":"/work"}`
	const payload = `{"Context":` + info + `,"Input":{"Text":"queued"}}`
	_, err = db.Exec(`INSERT INTO sessions(key,resume_token,context_json) VALUES('room','resume',?)`, info)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO inbox(source_key,session_key,actor,payload,ready_at,lane,status,retry_at,deadline) VALUES('legacy','room','member',?,?,'conv','pending',?,?)`, payload, at, at, at)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO schedules(name,cron,tz,prompt,workdir,actor,next_run) VALUES('daily','0 9 * * *','UTC','check','/work','member',?)`, at)
	require.NoError(t, err)
	_, err = db.Exec(`DROP TABLE watch_deadlines`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO watches(command,cwd,item) VALUES('true','/work',?)`, `{"Actor":"member","SessionKey":"room","Lane":"conv","Payload":`+payload+`}`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	db, err = repository.New(t.Context(), config)
	require.NoError(t, err)
	defer db.Close()
	sessions := repository.NewSessionRepository(db)
	session, err := sessions.Get(t.Context(), "room")
	require.NoError(t, err)
	require.Equal(t, domain.Session{Key: "room", ResumeToken: "resume"}, session)
	require.NoError(t, sessions.Save(t.Context(), session))
	schedules := repository.NewScheduleRepository(db)
	jobs, err := schedules.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, []domain.Schedule{{Name: "daily", Cron: "0 9 * * *", TZ: "UTC", NextRun: at}}, jobs)
	require.NoError(t, schedules.Save(t.Context(), jobs[0]))
	watches := repository.NewWatchRepository(db)
	pending, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Equal(t, []domain.Watch{{ID: 1, Command: "true", CWD: "/work"}}, pending)
	require.NoError(t, watches.Complete(t.Context(), 1, "finished", at.Add(time.Second)))
	items, err := repository.NewInboxRepository(db).Active(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 2)
	for i, text := range []string{"queued", "finished"} {
		require.Equal(t, domain.SessionKey("room"), items[i].SessionKey)
		require.Equal(t, domain.SessionContext{Conversation: "room"}, items[i].Payload.Context)
		require.Equal(t, text, items[i].Payload.Input.Text)
	}
}
