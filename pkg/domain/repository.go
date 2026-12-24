package domain

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var ErrNotFound = errors.New("not found")
var ErrRejected = errors.New("input rejected")

// ErrDeferred means that an input cannot be judged yet and must stay pending.
var ErrDeferred = errors.New("input deferred")
var ErrPersistence = errors.New("persistence unavailable")

// WriteTimeout is the deadline for a write that must not be lost. It is longer than the wait for a locked database.
const WriteTimeout = 2 * time.Minute

// Retention is how long finished inbox rows and model events are kept. After it, a repeated source key looks new.
const Retention = 90 * 24 * time.Hour

type SentMessage struct {
	ID           string
	Conversation ConversationRef
	Message      OutboundMessage
	SentAt       time.Time
}

type Conversation struct {
	Ref    ConversationRef
	Direct bool
}

type EventRepository interface {
	InputContext(context.Context, SessionKey, ConversationRef, time.Time) (InputContext, error)
	SaveOutbound(ctx context.Context, message SentMessage) error
	GetInbound(ctx context.Context, messageRef ConversationRef) (InboundEvent, error)
	ListConversations(ctx context.Context, name string) ([]Conversation, error)
	// ListThreads selects threads the agent joined through a send at or after since.
	ListThreads(ctx context.Context, name string, since time.Time) ([]ConversationRef, error)
	LatestMessageTime(ctx context.Context, conversation ConversationRef) (time.Time, error)
	ListOutbound(ctx context.Context, conversation ConversationRef, limit int) ([]SentMessage, error)
	SaveModel(ctx context.Context, record ModelRecord) error
}

type InputContext struct {
	Root      *InboundEvent
	LastReply time.Time
	Running   bool
}

type ModelRecord struct {
	SessionKey SessionKey
	Event      ModelEvent
	RecordedAt time.Time
}

// SessionTurn is the work that an interruption stops: a turn, background work, or both.
type SessionTurn struct {
	// InputID is the input that opened the turn. It is zero when the model started the turn itself.
	InputID       int64 `json:",omitempty"`
	Continuations int
	Failure       string `json:",omitempty"`
	// Background reports that subagents or background commands run. They can outlive the turn that started them.
	Background bool `json:",omitempty"`
}

type Session struct {
	Turn        *SessionTurn
	Key         SessionKey
	ResumeToken string
}

type SessionContext struct {
	Conversation ConversationRef
	TaskName     string
}

type SessionRepository interface {
	Recover(context.Context) error
	Interrupt(ctx context.Context, key SessionKey, reason string) error
	Get(ctx context.Context, key SessionKey) (Session, error)
	Save(ctx context.Context, session Session) error
}

const (
	HeartbeatSchedule = "heartbeat"
	RestSchedule      = "rest"
)

type Schedule struct {
	NextRun time.Time
	Name    string
	Cron    string
	TZ      string
}

type Alarm struct {
	ID      int64     `json:"id"`
	Prompt  string    `json:"prompt"`
	Cron    string    `json:"cron,omitempty"`
	TZ      string    `json:"tz,omitempty"`
	NextRun time.Time `json:"next_run"`
}

type ScheduleRepository interface {
	CreateAlarm(context.Context, Alarm) (int64, error)
	ListAlarms(context.Context) ([]Alarm, error)
	DeleteAlarm(context.Context, int64) (Alarm, error)
	Save(ctx context.Context, schedule Schedule) error
	List(ctx context.Context) ([]Schedule, error)
	Delete(ctx context.Context, name string) error
}

type OAuthToken struct {
	Registration json.RawMessage
	AccessToken  string
	TokenType    string
	RefreshToken string
	Expiry       time.Time
}

type OAuthTokenRepository interface {
	Get(ctx context.Context, server string) (OAuthToken, error)
	Save(ctx context.Context, server string, token OAuthToken) error
	Refresh(ctx context.Context, server string, previous, token OAuthToken) (bool, error)
}
