// Codex app-server protocol (Apache-2.0): https://github.com/openai/codex.
// Independent Go implementation. See THIRD_PARTY_NOTICES.md.

package codex

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

type turnError struct {
	Message, AdditionalDetails string
	CodexErrorInfo             json.RawMessage
}

func (s *session) failure(e *turnError) error {
	slog.WarnContext(s.ctx, "Codex turn failed", "message", s.redact(e.Message), "details", s.redact(e.AdditionalDetails))
	var code string
	var status int
	if json.Unmarshal(e.CodexErrorInfo, &code) != nil {
		var variants map[string]struct{ HTTPStatusCode int }
		if json.Unmarshal(e.CodexErrorInfo, &variants) == nil && len(variants) == 1 {
			for key, v := range variants {
				code, status = key, v.HTTPStatusCode
			}
		}
	}
	if !output.IsCauseIdentifier(strings.ToLower(s.redact(code))) {
		return errors.New("codex turn failed")
	}
	if status > 0 {
		return fmt.Errorf("codex turn failed: %s HTTP %d", code, status)
	}
	return fmt.Errorf("codex turn failed: %s", code)
}

type notification struct {
	ThreadID, TurnID string
	Turn             struct {
		ID, Status string
		Error      *turnError
	}
	Error      *turnError
	WillRetry  bool
	TokenUsage struct{ Last struct{ TotalTokens int } }
	Item       json.RawMessage
}

func (s *session) handle(f frame) error {
	if f.Method == "" {
		return s.response(f)
	}
	if len(f.ID) > 0 {
		return s.answer(f)
	}
	switch f.Method {
	case "turn/started", "turn/completed", "error", "thread/tokenUsage/updated", "item/started", "item/completed":
	default:
		return nil
	}
	var n notification
	if json.Unmarshal(f.Params, &n) != nil {
		return errors.New("invalid codex notification")
	}
	if s.thread == "" {
		return nil
	}
	if n.ThreadID != s.thread {
		// A failed worker has no completed activity in its parent.
		if f.Method == "turn/completed" && n.Turn.Status == "failed" && s.agents[n.ThreadID] {
			s.agent(n.ThreadID, "completed")
		}
		if _, known := s.agents[n.ThreadID]; known && f.Method == "turn/started" {
			s.agent(n.ThreadID, "started")
		}
		return nil
	}
	t := s.current
	switch f.Method {
	case "thread/tokenUsage/updated":
		s.mu.Lock()
		s.tokens = n.TokenUsage.Last.TotalTokens
		s.mu.Unlock()
	case "turn/started":
		if t == nil || t.started {
			return nil
		}
		if n.Turn.ID == "" || t.id != "" && t.id != n.Turn.ID {
			return errors.New("unexpected codex turn id")
		}
		s.mu.Lock()
		t.id = n.Turn.ID
		t.started = true
		s.mu.Unlock()
		if !t.compacting {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnStarted})
		}
	case "turn/completed":
		if t == nil || t.id != n.Turn.ID {
			return nil
		}
		if t.failure == nil {
			if n.Turn.Error != nil {
				t.failure = s.failure(n.Turn.Error)
			} else if n.Turn.Status != "completed" {
				t.failure = errors.New("codex turn failed or interrupted")
			}
		}
		if t.compacting {
			s.finishCompact(t.failure)
			return nil
		}
		if t.request != "" && !t.steering {
			s.ack(cmp.Or(t.failure, errors.New("codex did not take the input")))
		}
		s.mu.Lock()
		s.current = nil
		s.mu.Unlock()
		if t.failure != nil {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: t.failure})
		}
		s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnFinished})
	case "error":
		if !n.WillRetry && n.Error != nil && t != nil {
			t.failure = s.failure(n.Error)
		}
	case "item/started", "item/completed":
		return s.item(f.Method == "item/started", n)
	}
	return nil
}

type item struct {
	ID, Type, Kind, AgentThreadID, Status, AggregatedOutput, Server, Tool string
	Arguments                                                             json.RawMessage
	Error                                                                 *struct{ Message string }
}

func (s *session) item(start bool, n notification) error {
	var i item
	if json.Unmarshal(n.Item, &i) != nil {
		return errors.New("invalid codex item")
	}
	t := s.current
	switch i.Type {
	case "userMessage":
		if start && t != nil && t.started && t.id == n.TurnID && !t.compacting && t.request != "" {
			t.request = ""
			s.ack(nil)
		}
		return nil
	case "subAgentActivity":
		if !start {
			s.agent(i.AgentThreadID, i.Kind)
		}
		return nil
	case "commandExecution", "fileChange", "webSearch", "dynamicToolCall", "mcpToolCall":
	default:
		return nil
	}
	if t != nil && t.compacting && n.TurnID == t.id {
		return nil
	}
	call := &domain.ToolCall{ID: i.ID}
	if start {
		call.Name, call.Input = i.Type, json.RawMessage(s.redact(string(n.Item)))
		if i.Type == "mcpToolCall" {
			call.Name, call.Input = "mcp__"+i.Server+"__"+i.Tool, json.RawMessage(s.redact(string(i.Arguments)))
		}
		if i.Type == "commandExecution" {
			s.mu.Lock()
			s.commands[i.ID] = n.TurnID
			s.mu.Unlock()
		}
		s.emit(domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: call})
		return nil
	}
	event := domain.ModelEvent{Kind: domain.ModelEventToolResult, ToolCall: call, Text: s.redact(i.AggregatedOutput)}
	if i.Error != nil {
		event.Text = s.redact(i.Error.Message)
	}
	if i.Status == "failed" || i.Status == "declined" || i.Error != nil {
		event.Err = errors.New(cmp.Or(strings.TrimSpace(event.Text), "codex tool failed"))
	}
	if i.Type == "commandExecution" {
		s.mu.Lock()
		if turnID, ok := s.commands[i.ID]; ok && (t == nil || t.id != turnID) {
			event.Kind = domain.ModelEventBackgroundDone
			result, _ := json.Marshal(object{"id": i.ID, "status": i.Status, "output": event.Text})
			s.queue = append(s.queue, input{internal: true, text: prompts.Render("codex-background", string(result))})
		}
		delete(s.commands, i.ID)
		s.mu.Unlock()
	}
	s.emit(event)
	return nil
}

func (s *session) agent(id, kind string) {
	s.mu.Lock()
	switch kind {
	case "started":
		s.agents[id] = true
	case "interrupted", "completed":
		// Keep the ID so a follow-up turn counts, but a nested worker does not.
		s.agents[id] = false
		if kind == "completed" && (s.current == nil || s.current.compacting) {
			// Codex queues the result in the parent but does not start a turn for it.
			s.queue = append(s.queue, input{internal: true, text: prompts.Render("codex-background", nil)})
		}
	}
	s.mu.Unlock()
	if kind == "completed" || kind == "interrupted" {
		s.emit(domain.ModelEvent{Kind: domain.ModelEventBackgroundDone, Text: id})
	}
}
