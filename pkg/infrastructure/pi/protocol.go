package pi

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/output"
)

type frame struct {
	Type, Command, Error string
	Success, Aborted     bool
	Data                 struct {
		SessionID, Disposition              string
		TotalMessages, EstimatedTokensAfter int
		ContextUsage                        struct{ Tokens int }
	}
	Message struct {
		Role, StopReason, RawStopReason, ErrorMessage string
		Usage                                         struct{ TotalTokens int }
	} `json:"-"`
	ToolCallID, ToolName string
	Args                 any
	IsError              bool
	Result               struct {
		Content              []struct{ Type, Text string }
		EstimatedTokensAfter int
	}
}

func (f *frame) decode(data []byte) bool {
	// Extension notifications use a string for message, not an agent message.
	envelope := struct {
		*frame
		Message json.RawMessage
	}{frame: f}
	if json.Unmarshal(data, &envelope) != nil || f.Type == "" {
		return false
	}
	return f.Type != "message_start" && f.Type != "message_end" || json.Unmarshal(envelope.Message, &f.Message) == nil
}

func credentials(bearer string) []string {
	return []string{bearer, os.Getenv("OPENCODE_API_KEY")}
}

func (s *session) redact(text string) string {
	return output.Redact(text, credentials(s.bearer)...)
}

func (s *session) handle(f frame) {
	switch f.Type {
	case "response":
		s.response(f)
	case "compaction_start", "compaction_end":
		s.mu.Lock()
		s.compacting = f.Type == "compaction_start"
		s.tokens = f.Result.EstimatedTokensAfter
		s.mu.Unlock()
		s.notify()
	case "agent_start":
		s.mu.Lock()
		first := !s.turn
		s.turn = true
		s.mu.Unlock()
		if first {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnStarted})
		}
	case "message_start":
		if f.Message.Role == "user" && s.accepted {
			s.acknowledge(nil)
		}
	case "message_end":
		if f.Message.Role != "assistant" {
			return
		}
		if n := f.Message.Usage.TotalTokens; n > 0 {
			s.mu.Lock()
			s.tokens = n
			s.mu.Unlock()
		}
		// Retries and overflow recovery can replace a failed attempt before agent_settled.
		s.failure = nil
		cause := f.Message.StopReason
		switch cause {
		case "error", "aborted", "length":
			if raw := s.redact(f.Message.RawStopReason); raw != cause && output.IsCauseIdentifier(strings.ToLower(raw)) {
				cause += " " + raw
			}
			s.failure = errors.New("pi turn failed: " + cause)
			slog.WarnContext(s.ctx, "Pi model call failed", "error", s.redact(f.Message.ErrorMessage))
		}
	case "tool_execution_start", "tool_execution_end":
		if f.Type == "tool_execution_start" || f.IsError {
			s.emit(s.toolEvent(f))
		}
	case "agent_settled":
		if s.accepted {
			s.acknowledge(errors.New("pi did not start prompt"))
		}
		if f.Aborted && s.failure == nil {
			s.failure = errors.New("pi turn aborted")
		}
		if s.failure != nil {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: s.failure})
			s.failure = nil
		}
		s.mu.Lock()
		s.turn = false
		s.mu.Unlock()
		s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnFinished})
		s.notify()
	}
}

func (s *session) response(f frame) {
	s.mu.Lock()
	if s.pending != f.Command {
		s.mu.Unlock()
		return
	}
	if f.Command == "compact" {
		s.tokens = f.Data.EstimatedTokensAfter
		s.requested = false
		s.pending = ""
	}
	s.mu.Unlock()
	if !f.Success {
		slog.WarnContext(s.ctx, "Pi request failed", "command", f.Command, "error", s.redact(f.Error))
	}
	switch f.Command {
	case "prompt":
		if !f.Success || f.Data.Disposition == "handled" {
			s.acknowledge(errors.New("pi prompt refused"))
			return
		}
		s.accepted = true
	case "compact":
		if s.onCompact != nil {
			s.onCompact()
		}
		s.notify()
	}
}

func (s *session) toolEvent(f frame) domain.ModelEvent {
	call := &domain.ToolCall{ID: s.redact(f.ToolCallID), Name: s.redact(f.ToolName)}
	if f.Type == "tool_execution_start" {
		// Decode and re-encode arguments before redaction: JSON escapes can split a token.
		args, _ := json.Marshal(f.Args)
		call.Input = json.RawMessage(s.redact(string(args)))
		return domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: call}
	}
	var parts []string
	for _, c := range f.Result.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	reason := strings.TrimSpace(strings.Join(parts, "\n"))
	return domain.ModelEvent{Kind: domain.ModelEventToolResult, ToolCall: call, Err: errors.New(cmp.Or(s.redact(reason), "pi tool failed"))}
}
