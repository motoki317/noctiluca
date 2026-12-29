package domain

import (
	"context"
	"encoding/json"
)

type SessionKey string

const MainSessionKey SessionKey = "main"

const (
	HubURLEnv    = "NOCTILUCA_HUB_URL"
	HubBearerEnv = "NOCTILUCA_HUB_BEARER"
)

type MCPEndpoint struct {
	URL         string
	BearerToken string
}

type ModelSessionConfig struct {
	Key          SessionKey
	ResumeToken  string
	SystemPrompt string
	ToolHub      MCPEndpoint
	Workdir      string
	// OnCompactionDone runs when a requested compaction ends, whether it succeeded or failed.
	// It is optional and must return immediately.
	OnCompactionDone func()
}

type UserInput struct {
	ID   int64
	Text string
	// SentDuringTurn reports a chat message sent while a turn was running,
	// unless its header already places it before a later reply.
	SentDuringTurn bool `json:",omitempty"`
}

type ModelEventKind string

const (
	ModelEventInputStarted   ModelEventKind = "input_started"
	ModelEventInputRefused   ModelEventKind = "input_refused"
	ModelEventTurnStarted    ModelEventKind = "turn_started"
	ModelEventToolCall       ModelEventKind = "tool_call"
	ModelEventToolResult     ModelEventKind = "tool_result"
	ModelEventBackgroundDone ModelEventKind = "background_done"
	ModelEventTurnFinished   ModelEventKind = "turn_finished"
	ModelEventError          ModelEventKind = "error"
)

type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type ModelEvent struct {
	Kind     ModelEventKind
	InputID  int64
	Text     string
	ToolCall *ToolCall
	Err      error
}

// SendModelEvent supports only one sender per channel.
func SendModelEvent(ctx context.Context, events chan ModelEvent, event ModelEvent) {
	if ctx.Err() == nil {
		select {
		case events <- event:
			return
		case <-ctx.Done():
		}
	}
	if event.Kind != ModelEventInputStarted {
		return
	}
	// The core sends an input again unless it learns that the input started.
	// After a close, it ignores the other events, so they make room for this one.
	for range cap(events) + 1 {
		select {
		case events <- event:
			return
		default:
		}
		select {
		case old := <-events:
			if old.Kind == ModelEventInputStarted {
				events <- old
			}
		default:
		}
	}
}

type ModelAdapter interface {
	CanCompact() bool
	Open(ctx context.Context, config ModelSessionConfig) (ModelSession, error)
}

type ModelSession interface {
	// Send can be called during a turn or a compaction. For each nil return, the session emits
	// exactly one InputStarted, or InputRefused with Err, for input.ID unless it closes first.
	// Acknowledgements can arrive in any order. InputStarted follows TurnStarted and can follow TurnFinished.
	Send(ctx context.Context, input UserInput) error
	Events() <-chan ModelEvent
	ResumeToken() string
	// ContextTokens returns the main session's context size, excluding subagents, or 0 if unknown.
	// It returns 0 from a Compact call until the requested compaction finishes.
	ContextTokens() int
	// Compact requests compaction between turns and returns immediately. Call it only when CanCompact returns true.
	Compact()
	// Idle excludes queued inputs, running turns, and pending background tasks.
	Idle() bool
	// BackgroundRunning reports whether subagents or background commands run. They stop when the session closes.
	BackgroundRunning() bool
	Close() error
}

func (e MCPEndpoint) AppendEnv(env []string) []string {
	return append(env, HubURLEnv+"="+e.URL, HubBearerEnv+"="+e.BearerToken)
}
