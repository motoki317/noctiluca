package repository_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "test.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func TestSchemaReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test ?#%.db")
	for i := range 2 {
		db, err := repository.New(t.Context(), repository.Config{Path: path})
		require.NoError(t, err)
		if i == 0 {
			_, err = db.ExecContext(t.Context(), "INSERT INTO sessions(key, resume_token) VALUES ('session', 'resume')")
			require.NoError(t, err)
			_, err = db.ExecContext(t.Context(), "CREATE TABLE extra (value TEXT); INSERT INTO extra VALUES ('preserved')")
			require.NoError(t, err)
		} else {
			var token string
			require.NoError(t, db.QueryRowContext(t.Context(), "SELECT resume_token FROM sessions WHERE key='session'").Scan(&token))
			assert.Equal(t, "resume", token)
			var value string
			require.NoError(t, db.QueryRowContext(t.Context(), "SELECT value FROM extra").Scan(&value))
			assert.Equal(t, "preserved", value)
		}
		require.NoError(t, db.Close())
	}
}

func TestOpenErrors(t *testing.T) {
	db, err := repository.New(t.Context(), repository.Config{})
	require.Error(t, err)
	assert.Nil(t, db)
	path := filepath.Join(t.TempDir(), "corrupt.db")
	require.NoError(t, os.WriteFile(path, []byte("not a SQLite database"), 0o600))
	db, err = repository.New(t.Context(), repository.Config{Path: path})
	require.Error(t, err)
	assert.Nil(t, db)
}

func TestDatabasePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.db")
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	db, err := repository.New(t.Context(), repository.Config{Path: path})
	require.NoError(t, err)
	defer db.Close()
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(t.Context(), "INSERT INTO oauth_tokens(server, access_token, token_type, refresh_token, expiry) VALUES ('server', 'access', 'Bearer', 'refresh', '2026-01-01T00:00:00.000000000Z')")
	require.NoError(t, err)
	for _, name := range []string{path, path + "-journal"} {
		info, err := os.Stat(name)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), name)
	}
}

func TestOpenRemovesLegacyFTSIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	oldDB, err := driver.Open(path, fts5.Register)
	require.NoError(t, err)
	defer oldDB.Close()
	_, err = oldDB.ExecContext(t.Context(), `CREATE TABLE events (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'message_edited', 'reaction')),
    conversation TEXT NOT NULL,
    parent TEXT NOT NULL,
    message_ref TEXT NOT NULL DEFAULT '',
    direct INTEGER NOT NULL DEFAULT 0 CHECK (direct IN (0, 1)),
    sender_id TEXT NOT NULL,
    sender_display_name TEXT NOT NULL,
    sender_kind TEXT NOT NULL CHECK (sender_kind IN ('human', 'bot')),
    text TEXT NOT NULL,
    attachments TEXT NOT NULL CHECK (json_valid(attachments)),
    mentions_me INTEGER NOT NULL CHECK (mentions_me IN (0, 1)),
    received_at DATETIME NOT NULL,
    deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1)),
    accepted INTEGER CHECK (accepted IN (0, 1))
);
CREATE VIRTUAL TABLE events_fts USING fts5(
    text, content='events', content_rowid='id', tokenize='trigram'
);
CREATE TRIGGER events_insert AFTER INSERT ON events BEGIN
    INSERT INTO events_fts(rowid, text) VALUES (new.id, new.text);
END;
CREATE TRIGGER events_delete AFTER DELETE ON events BEGIN
    INSERT INTO events_fts(events_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;
CREATE TRIGGER events_update AFTER UPDATE OF text ON events BEGIN
    INSERT INTO events_fts(events_fts, rowid, text) VALUES ('delete', old.id, old.text);
    INSERT INTO events_fts(rowid, text) VALUES (new.id, new.text);
END;`)
	require.NoError(t, err)

	const insertEvent = `INSERT INTO events(kind, conversation, parent, sender_id, sender_display_name,
		sender_kind, text, attachments, mentions_me, received_at)
		VALUES ('message', 'room', '', 'user', '', 'human', ?, '[]', 0, '2026-01-01T00:00:00.000000000Z')`
	_, err = oldDB.ExecContext(t.Context(), insertEvent, "original message")
	require.NoError(t, err)
	require.NoError(t, oldDB.Close())

	db, err := repository.New(t.Context(), repository.Config{Path: path})
	require.NoError(t, err)
	defer db.Close()

	var count int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT count(*) FROM sqlite_schema
		WHERE (type='table' AND name GLOB 'events_fts*')
		OR (type='trigger' AND name IN ('events_insert', 'events_delete', 'events_update'))`).Scan(&count))
	require.Zero(t, count)
	var text string
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT text FROM events WHERE id=1").Scan(&text))
	require.Equal(t, "original message", text)
	_, err = db.ExecContext(t.Context(), insertEvent, "new message")
	require.NoError(t, err)
}

func TestOpenRemovesUnusedIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := repository.New(t.Context(), repository.Config{Path: path})
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `CREATE INDEX IF NOT EXISTS events_time ON events(received_at, id);
CREATE INDEX sends_time ON sends(sent_at, id);
CREATE INDEX model_events_time ON model_events(recorded_at, id);
INSERT INTO model_events(session_key, kind, text, tool_call, error, recorded_at)
	VALUES ('main', 'text', 'streamed', 'null', '', '2026-01-01T00:00:00.000000000Z')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	db, err = repository.New(t.Context(), repository.Config{Path: path})
	require.NoError(t, err)
	defer db.Close()
	var indexes, rows int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM sqlite_schema WHERE type='index' AND name IN ('events_time', 'sends_time', 'model_events_time')),
		(SELECT count(*) FROM model_events WHERE kind='text')`).Scan(&indexes, &rows))
	require.Zero(t, indexes)
	require.Equal(t, 1, rows)
}

func TestWriteWaitsForSlowReader(t *testing.T) {
	t.Parallel()
	config := repository.Config{Path: filepath.Join(t.TempDir(), "test.db")}
	db, err := repository.New(t.Context(), config)
	require.NoError(t, err)
	defer db.Close()
	reader, err := repository.OpenReadOnly(config)
	require.NoError(t, err)
	defer reader.Close()
	rows, err := reader.QueryContext(t.Context(), "SELECT name FROM sqlite_schema")
	require.NoError(t, err)
	require.True(t, rows.Next())
	time.AfterFunc(6*time.Second, func() { rows.Close() })
	require.NoError(t, repository.NewSessionRepository(db).Save(t.Context(), domain.Session{Key: "main"}))
}
