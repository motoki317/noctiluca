package domain

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStartedInputsSurviveFullBufferAtClose(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	events := make(chan ModelEvent, 3)
	SendModelEvent(ctx, events, ModelEvent{Kind: ModelEventInputStarted, InputID: 1})
	SendModelEvent(ctx, events, ModelEvent{Kind: ModelEventToolCall})
	SendModelEvent(ctx, events, ModelEvent{Kind: ModelEventToolResult})
	cancel()
	SendModelEvent(ctx, events, ModelEvent{Kind: ModelEventInputStarted, InputID: 2})
	SendModelEvent(ctx, events, ModelEvent{Kind: ModelEventInputStarted, InputID: 3})
	close(events)
	var started []int64
	for event := range events {
		started = append(started, event.InputID)
	}
	require.ElementsMatch(t, []int64{1, 2, 3}, started)
}
