package opencode

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/output"
)

type job struct{ ID, SessionID, Status string }

func (s *session) updateJob(j job) bool {
	if j.SessionID != s.id {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.Status == "running" {
		s.jobs[j.ID] = true
		return false
	}
	running := s.jobs[j.ID]
	delete(s.jobs, j.ID)
	return running
}

type frame struct {
	Type string
	Data struct {
		SessionID, InboxID, ID, Name, Reason, Text string
		Input                                      json.RawMessage
		Error                                      struct {
			Type, Message string
			Status        int
		}
		Item struct {
			Type    string
			Payload struct{ Text string }
		}
		Info   job
		Tokens struct {
			Input, Output, Reasoning int
			Cache                    struct{ Read, Write int }
		}
	}
}

func (s *session) read(scan *bufio.Scanner, frames chan<- frame) {
	defer close(frames)
	for {
		data := nextData(scan)
		if data == nil {
			return
		}
		var envelope struct {
			Type string
			Data json.RawMessage
		}
		if json.Unmarshal(data, &envelope) != nil {
			return
		}
		if strings.HasSuffix(envelope.Type, ".delta") {
			continue
		}
		if !strings.HasPrefix(envelope.Type, "session.") && envelope.Type != "experimental.job.updated" && envelope.Type != "permission.asked" {
			continue
		}
		text := s.redact(string(envelope.Data))
		f := frame{Type: envelope.Type}
		if json.Unmarshal([]byte(text), &f.Data) != nil {
			return
		}
		select {
		case frames <- f:
		case <-s.done:
			return
		}
	}
}

func (s *session) startTurn() {
	if !s.turn {
		s.turn = true
		s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnStarted})
	}
}

func (s *session) handle(f frame) error {
	d := f.Data
	if f.Type == "experimental.job.updated" && s.updateJob(d.Info) && d.Info.Status == "cancelled" {
		s.emit(domain.ModelEvent{Kind: domain.ModelEventBackgroundDone, Text: d.Info.ID + " (cancelled)"})
	}
	if f.Type == "permission.asked" && sessionID.MatchString(d.SessionID) && strings.HasPrefix(d.ID, "per") {
		// Each server belongs to this session and its subagents.
		path := "session/" + d.SessionID + "/permission/" + url.PathEscape(d.ID) + "/reply"
		if err := s.call(s.ctx, path, map[string]string{"decision": "once"}, nil); err != nil && !errors.Is(err, errMissing) && s.ctx.Err() == nil {
			return err
		}
	}
	if d.SessionID != s.id {
		return nil
	}
	switch f.Type {
	case "session.execution.started":
		s.mu.Lock()
		s.active = true
		s.mu.Unlock()
		// A queued compaction runs as its own execution. Only a real input or a background wake starts a core turn.
		if s.compactID == "" {
			s.startTurn()
		}
	case "session.inbox.enqueued":
		if d.Item.Type == "synthetic" && strings.HasPrefix(d.Item.Payload.Text, "<background-result") {
			s.mu.Lock()
			s.active = true
			s.mu.Unlock()
			s.emit(domain.ModelEvent{Kind: domain.ModelEventBackgroundDone, Text: d.Item.Payload.Text})
		}
	case "session.inbox.delivered":
		if s.compactID != "" && d.InboxID == s.compactID {
			s.compactDelivered = true
			break
		}
		s.startTurn()
		s.acknowledge(d.InboxID, nil)
	case "session.inbox.cancelled":
		err := errors.New("opencode cancelled input")
		if s.compactID != "" && d.InboxID == s.compactID {
			s.finishCompact(err)
		} else {
			s.acknowledge(d.InboxID, err)
		}
	case "session.execution.succeeded", "session.execution.failed", "session.execution.interrupted":
		s.mu.Lock()
		s.active = false
		s.mu.Unlock()
		if s.compactDelivered || s.compactID != "" && !s.turn && f.Type != "session.execution.succeeded" {
			s.finishCompact(s.compactErr)
			if !s.turn {
				break
			}
		}
		err := s.executionError(f)
		if s.turn {
			if err != nil {
				s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
				s.reply = ""
			}
			s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnFinished, Text: s.reply})
			s.turn = false
			s.reply = ""
			clear(s.tools)
		}
		if err != nil && s.ctx.Err() == nil {
			s.refusePending(err)
		}
	case "session.text.ended":
		s.reply = d.Text
	case "session.tool.input.started":
		s.tools[d.ID] = d.Name
	case "session.tool.called":
		s.emit(domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: &domain.ToolCall{ID: d.ID, Name: s.tools[d.ID], Input: d.Input}})
		delete(s.tools, d.ID)
	case "session.tool.success", "session.tool.failed":
		result := domain.ModelEvent{Kind: domain.ModelEventToolResult, ToolCall: &domain.ToolCall{ID: d.ID}}
		if f.Type == "session.tool.failed" {
			result.Err = fmt.Errorf("opencode tool failed: %s", d.Error.Message)
		}
		s.emit(result)
	case "session.step.ended":
		t := d.Tokens
		s.mu.Lock()
		s.tokens = t.Input + t.Output + t.Reasoning + t.Cache.Read + t.Cache.Write
		s.mu.Unlock()
	case "session.compaction.ended", "session.compaction.failed":
		if d.Reason == "manual" && s.compactDelivered {
			if f.Type == "session.compaction.failed" {
				s.compactErr = errors.New(d.Error.Message)
			} else {
				s.compactErr = nil
			}
		} else if f.Type == "session.compaction.ended" {
			s.mu.Lock()
			s.tokens = 0
			s.mu.Unlock()
		}
	}
	return nil
}

func (s *session) executionError(f frame) error {
	if f.Type == "session.execution.succeeded" {
		return nil
	}
	e := f.Data.Error
	slog.WarnContext(s.ctx, "OpenCode execution failed", "type", e.Type, "message", e.Message, "reason", f.Data.Reason)
	cause := "opencode execution failed"
	if f.Type == "session.execution.interrupted" {
		cause = "opencode execution interrupted"
		e.Type = f.Data.Reason
	}
	provider, ok := strings.CutPrefix(e.Type, "provider.")
	providerCause := ok && output.IsCauseIdentifier(strings.ReplaceAll(provider, "-", "_"))
	if output.IsCauseIdentifier(e.Type) || providerCause || e.Type == "permission.rejected" || e.Type == "tool.execution" {
		cause += ": " + e.Type
	}
	if e.Status >= 100 && e.Status <= 599 {
		cause += fmt.Sprintf(" HTTP %d", e.Status)
	}
	return errors.New(cause)
}
