package repository_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/stretchr/testify/require"
)

func TestModelHistory(t *testing.T) {
	db := openDB(t)
	r := repository.NewEventRepository(db)
	at := time.Now().UTC()
	events := []struct {
		event     domain.ModelEvent
		errorText string
	}{
		{event: domain.ModelEvent{Kind: domain.ModelEventTurnStarted}},
		{event: domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: &domain.ToolCall{ID: "call", Name: "reply", Input: json.RawMessage(`{"text":"hello"}`)}}},
		{event: domain.ModelEvent{Kind: domain.ModelEventBackgroundDone, Text: "done"}},
		{event: domain.ModelEvent{Kind: domain.ModelEventError, Err: errors.New("failed")}, errorText: "failed"},
	}
	for _, want := range events {
		require.NoError(t, r.SaveModel(t.Context(), domain.ModelRecord{SessionKey: "room", Event: want.event, RecordedAt: at}))
	}
	rows, err := db.QueryContext(t.Context(), "SELECT session_key, kind, text, tool_call, error, recorded_at FROM model_events ORDER BY id")
	require.NoError(t, err)
	defer rows.Close()
	for _, want := range events {
		require.True(t, rows.Next())
		var record domain.ModelRecord
		var toolCall, errorText string
		require.NoError(t, rows.Scan(&record.SessionKey, &record.Event.Kind, &record.Event.Text, &toolCall, &errorText, &record.RecordedAt))
		require.NoError(t, json.Unmarshal([]byte(toolCall), &record.Event.ToolCall))
		require.Equal(t, domain.SessionKey("room"), record.SessionKey)
		require.Equal(t, want.event.Kind, record.Event.Kind)
		require.Equal(t, want.event.Text, record.Event.Text)
		require.Equal(t, want.event.ToolCall, record.Event.ToolCall)
		require.Equal(t, want.errorText, errorText)
		require.Equal(t, at, record.RecordedAt)
	}
	require.False(t, rows.Next())
	require.NoError(t, rows.Err())
}

func TestLastMemoryReads(t *testing.T) {
	r := repository.NewEventRepository(openDB(t))
	at := time.Date(2026, 12, 1, 23, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		session     domain.SessionKey
		kind        domain.ModelEventKind
		tool, input string
		offset      time.Duration
	}{
		{"other", domain.ModelEventToolCall, "bash", `{"command":"cat /memory/a.md /memory/b.md"}`, time.Hour},
		{"main", domain.ModelEventToolCall, "Read", `{"file_path":"/memory/a.md"}`, 0},
		{"main", domain.ModelEventToolCall, "Agent", `{"prompt":"check /memory/b.md"}`, 2 * time.Hour},
		{"main", domain.ModelEventToolCall, "bash", `{"command":"cd /memory && cat private/x.md private/Q&A.md"}`, 3 * time.Hour},
		{"main", domain.ModelEventToolCall, "bash", `{"command":"cat private/x.md c.md"}`, 4 * time.Hour},
		{"main", domain.ModelEventToolCall, "bash", `{"command":"ls /memory"}`, 5 * time.Hour},
		{"main", domain.ModelEventError, "Read", `{"file_path":"/memory/c.md"}`, 3 * time.Hour},
	} {
		call := &domain.ToolCall{Name: tc.tool, Input: json.RawMessage(tc.input)}
		require.NoError(t, r.SaveModel(t.Context(), domain.ModelRecord{SessionKey: tc.session,
			Event: domain.ModelEvent{Kind: tc.kind, ToolCall: call}, RecordedAt: at.Add(tc.offset)}))
	}
	reads, err := r.LastMemoryReads(t.Context(), "/memory", []string{"a.md", "b.md", "c.md", "private/x.md", "private/Q&A.md"})
	require.NoError(t, err)
	require.Equal(t, map[string]time.Time{
		"a.md":           at.Add(time.Hour),
		"b.md":           at.Add(2 * time.Hour),
		"private/x.md":   at.Add(3 * time.Hour),
		"private/Q&A.md": at.Add(3 * time.Hour),
	}, reads)
}

func TestLastMemoryReadsEscapedDirectory(t *testing.T) {
	r := repository.NewEventRepository(openDB(t))
	at := time.Now().UTC()
	call := &domain.ToolCall{Name: "Read", Input: json.RawMessage(`{"file_path":"/notes&files/日本語\".md"}`)}
	require.NoError(t, r.SaveModel(t.Context(), domain.ModelRecord{SessionKey: "main",
		Event: domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: call}, RecordedAt: at}))
	reads, err := r.LastMemoryReads(t.Context(), "/notes&files", []string{`日本語".md`})
	require.NoError(t, err)
	require.Equal(t, map[string]time.Time{`日本語".md`: at}, reads)
}

func TestLastMemoryReadsPathBoundaries(t *testing.T) {
	for _, tc := range []struct {
		input string
		read  bool
	}{
		{`/memory/private/archive/private/a.md`, false},
		{`/memory/archive/private/a.md`, false},
		{`cd /memory && cat archive/private/a.md`, false},
		{`/memory/private/a.md.bak`, false},
		{`/memory/private/a.md.2`, false},
		{`/memory/private/a.md/child`, false},
		{`cd /memory && cat 旧private/a.md`, false},
		{`/memory/private/a.md旧`, false},
		{`read /memory/private/a.md.`, true},
		{`cat "/memory/private/a.md"`, true},
		{`cd /memory && cat private/a.md`, true},
		{`cd /memory && cat archive/private/a.md private/a.md`, true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			r := repository.NewEventRepository(openDB(t))
			input, err := json.Marshal(map[string]string{"command": tc.input})
			require.NoError(t, err)
			call := &domain.ToolCall{Name: "bash", Input: input}
			require.NoError(t, r.SaveModel(t.Context(), domain.ModelRecord{SessionKey: "main",
				Event: domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: call}, RecordedAt: time.Now()}))
			reads, err := r.LastMemoryReads(t.Context(), "/memory", []string{"private/a.md"})
			require.NoError(t, err)
			_, read := reads["private/a.md"]
			require.Equal(t, tc.read, read)
		})
	}
}
