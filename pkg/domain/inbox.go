package domain

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/motoki317/noctiluca/prompts"
)

const NoticeSessionPrefix = "notice:"

func (key SessionKey) IsNotice() bool {
	return strings.HasPrefix(string(key), NoticeSessionPrefix)
}

type InboxPayload struct {
	Continuations int    `json:",omitempty"`
	Notice        string `json:",omitempty"`
	Input         UserInput
	Context       SessionContext
	Event         *InboundEvent  `json:",omitempty"`
	External      *ExternalEvent `json:",omitempty"`
}

type ExternalEvent struct {
	Name      string
	Truncated bool
}

type InboxStatus string

const (
	InboxPending InboxStatus = "pending"
	// InboxDispatched means claimed for a process, before the model starts the input.
	InboxDispatched InboxStatus = "dispatched"
	// InboxDone means the model started the input, the notice was sent, or the event was rejected.
	// Started inputs are never re-sent because chat posts are not idempotent.
	InboxDone InboxStatus = "done"
	InboxDead InboxStatus = "dead"
)

type Lane string

const (
	LaneConversation Lane = "conv"
	// LaneTask selects the schedule header. It does not order dispatch.
	LaneTask Lane = "task"
)

type InboxItem struct {
	ID         int64
	SourceKey  string
	SessionKey SessionKey
	Payload    InboxPayload
	ReadyAt    time.Time
	Lane       Lane
	Status     InboxStatus
	Attempts   int
	RetryAt    time.Time
	LastError  string
}

func NewOwnerNotice(source, text string) InboxItem {
	return InboxItem{
		SourceKey:  source,
		SessionKey: SessionKey(NoticeSessionPrefix + source),
		Lane:       LaneConversation,
		ReadyAt:    time.Now(),
		Payload: InboxPayload{
			Notice:  text,
			Context: SessionContext{TaskName: "owner-notice"},
		},
	}
}

func NewContinuation(session SessionKey, at time.Time, reason string, background bool, continuations int) InboxItem {
	return InboxItem{
		SourceKey:  fmt.Sprintf("interrupted:%s:%d", session, at.UnixNano()),
		SessionKey: MainSessionKey,
		Lane:       LaneConversation,
		ReadyAt:    at,
		Payload: InboxPayload{
			Continuations: continuations,
			Input:         UserInput{Text: prompts.Render("interrupted", reason) + "\n" + prompts.Render("continuation", background)},
		},
	}
}

// InboxRepository commits all writes of each method in a single transaction.
type InboxRepository interface {
	Delivered(ctx context.Context, id int64, session Session) error
	Reject(ctx context.Context, id int64, reason string) error
	// Defer returns a claimed item to pending without counting a failed attempt.
	Defer(ctx context.Context, id int64, retryAt time.Time) error
	Enqueue(ctx context.Context, item InboxItem) (int64, error)
	Receive(ctx context.Context, event InboundEvent, item InboxItem) (inserted bool, err error)
	Active(ctx context.Context) ([]InboxItem, error)
	// Prune deletes a batch of finished items and model events from before the given time.
	// It returns true if it deleted any, because more can be left.
	Prune(ctx context.Context, before time.Time) (bool, error)
	Claim(ctx context.Context, id int64) (bool, error)
	Fail(ctx context.Context, id int64, failure string, maxAttempts int, retryAt time.Time) (bool, error)
	FireAlarm(context.Context, Alarm, time.Time, InboxItem) error
	Fire(ctx context.Context, schedule Schedule, next time.Time, item InboxItem) error
}

type Watch struct {
	ID       int64     `json:"id"`
	Command  string    `json:"command"`
	CWD      string    `json:"cwd"`
	Deadline time.Time `json:"deadline"`
}

type WatchRepository interface {
	Add(context.Context, Watch) (int64, error)
	Delete(context.Context, int64) (Watch, error)
	Unfinished(context.Context) ([]Watch, error)
	Complete(context.Context, int64, string, time.Time) error
}
