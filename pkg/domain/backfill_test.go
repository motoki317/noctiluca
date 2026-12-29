package domain

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cursorHistory struct {
	EventRepository
	last time.Time
	sent []SentMessage
}

func (h cursorHistory) LatestMessageTime(context.Context, ConversationRef) (time.Time, error) {
	return h.last, nil
}

func (h cursorHistory) ListOutbound(_ context.Context, _ ConversationRef, limit int) ([]SentMessage, error) {
	return h.sent[:min(limit, len(h.sent))], nil
}

func TestMissedSince(t *testing.T) {
	oldest := time.Now().Add(-24 * time.Hour)
	at := func(minutes int) time.Time { return oldest.Add(time.Duration(minutes) * time.Minute) }
	var h cursorHistory
	check := func(ref ConversationRef, want time.Time) {
		t.Helper()
		since, err := MissedSince(t.Context(), h, ref, oldest)
		require.NoError(t, err)
		require.Equal(t, want, since)
	}
	check("chat:room:thread", oldest)
	for i := 201; i > 0; i-- {
		h.sent = append(h.sent, SentMessage{SentAt: at(i)})
	}
	check("chat:room:", oldest)
	check("chat:room:thread", at(2))
	h.last = at(1)
	check("chat:room:thread", at(1))
	h.last = at(-1)
	check("chat:room:thread", oldest)
}
