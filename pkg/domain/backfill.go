package domain

import (
	"context"
	"time"
)

const (
	BackfillWindow = 24 * time.Hour
	BackfillLimit  = 200
)

// MissedSince returns from when an adapter reads a conversation again after an outage.
func MissedSince(ctx context.Context, history EventRepository, ref ConversationRef, oldest time.Time) (time.Time, error) {
	last, err := history.LatestMessageTime(ctx, ref)
	if err != nil {
		return time.Time{}, err
	}
	if _, _, thread, _ := ParseConversationRef(ref); thread != "" && last.IsZero() {
		// Replies before the agent's first send were not for it. Replies between its sends were.
		sent, err := history.ListOutbound(ctx, ref, BackfillLimit)
		if err != nil {
			return time.Time{}, err
		}
		if len(sent) > 0 {
			last = sent[len(sent)-1].SentAt
		}
	}
	if last.After(oldest) {
		return last, nil
	}
	return oldest, nil
}
