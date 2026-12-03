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
