package agy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

type prompt struct {
	id                     int64
	text                   string
	request                string
	started                bool
	queuedAcrossCompaction bool
}

type compactState int

const (
	none compactState = iota
	requested
	running
)

type session struct {
	w           *wire
	id          string
	ctx         context.Context
	cancel      context.CancelFunc
	events      chan domain.ModelEvent
	wake        chan struct{}
	done        chan struct{}
	onCompact   func(bool)
	mu          sync.Mutex
	closed      bool
	queue, open []*prompt
	compact     compactState
	tokens      int
	compactID   string
	turn        bool
	tools       map[string]*domain.ToolCall
}

func newSession(ctx context.Context, w *wire, id, workerDir string, onCompact func(bool)) *session {
	ctx, cancel := context.WithCancel(ctx)
	s := &session{w: w, id: id, ctx: ctx, cancel: cancel, onCompact: onCompact,
		events: make(chan domain.ModelEvent, 64), wake: make(chan struct{}, 1),
		done: make(chan struct{}), tools: map[string]*domain.ToolCall{},
	}
	if w.lastUsage.SessionID == id {
		s.tokens = w.lastUsage.Update.Used
	}
	go s.run(workerDir)
	return s
}

func (s *session) Events() <-chan domain.ModelEvent { return s.events }

func (s *session) ResumeToken() string { return s.id }

func (s *session) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open) == 0 && len(s.queue) == 0 && s.compact == none
}

func (s *session) BackgroundRunning() bool { return false }

func (s *session) Compacting() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.compact == running
}

func (s *session) ContextTokens() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokens
}

func (s *session) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *session) Compact() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed && s.compact == none {
		s.compact = requested
		s.tokens = 0
		s.notify()
	}
}

func (s *session) Send(ctx context.Context, input domain.UserInput) error {
	// agy places steers after the current step, so SentDuringTurn needs no transcript annotation.
	text, err := domain.AppendAttachmentReferences(input.Text, input.Attachments)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return errors.New("agy session closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.queue = append(s.queue, &prompt{id: input.ID, text: text})
	s.notify()
	return nil
}

func (s *session) Close() error {
	s.cancel()
	s.w.cancel()
	<-s.done
	return nil
}

func (s *session) emit(ev domain.ModelEvent) {
	select {
	case s.events <- ev:
	case <-s.ctx.Done():
	}
}

func (s *session) run(workerDir string) {
	defer close(s.done)
	defer close(s.events)
	defer removeWorkerDir(s.ctx, workerDir)
	defer s.cancel()
	err := s.loop()
	s.mu.Lock()
	s.closed = true
	var refused []int64
	for _, p := range slices.Concat(s.open, s.queue) {
		if !p.started {
			refused = append(refused, p.id)
		}
	}
	s.queue = nil
	s.open = nil
	compact := s.compact
	s.compact = none
	s.mu.Unlock()
	if compact != none && s.onCompact != nil {
		s.onCompact(false)
	}
	s.w.cancel()
	if s.ctx.Err() == nil {
		close(s.w.closeSent)
		for _, id := range refused {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: id, Err: err})
		}
		s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
	} else {
		_ = s.w.call(context.Background(), "session/close", object{"sessionId": s.id}, nil)
		close(s.w.closeSent)
	}
	<-s.w.done
}

func (s *session) loop() error {
	for {
		if err := s.flush(); err != nil {
			return err
		}
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-s.wake:
		case f, ok := <-s.w.frames:
			if !ok {
				return fmt.Errorf("agy ACP stream closed: %w", s.w.readErr)
			}
			if err := s.handle(f); err != nil {
				return err
			}
		}
	}
}

func (s *session) flush() error {
	var p *prompt
	text := prompts.Render("compact", nil)
	s.mu.Lock()
	switch {
	case s.compact == requested && len(s.open) == 0:
		s.compact = running
	case s.compact != running && len(s.queue) > 0 && (len(s.open) == 0 || s.open[len(s.open)-1].started):
		p = s.queue[0]
		s.queue = s.queue[1:]
		s.open = append(s.open, p)
		text = p.text
	default:
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	id, err := s.w.request("session/prompt", object{"sessionId": s.id, "prompt": []object{{"type": "text", "text": text}}})
	if p == nil {
		s.compactID = id
	} else {
		p.request = id
		p.text = ""
	}
	return err
}

func (s *session) start(p *prompt) {
	if p.started {
		return
	}
	p.started = true
	if !s.turn {
		s.turn = true
		s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnStarted})
	}
	s.emit(domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: p.id, QueuedAcrossCompaction: p.queuedAcrossCompaction})
}

func (s *session) handle(f frame) error {
	if f.Method != "" {
		if len(f.ID) > 0 {
			return s.w.answer(f)
		}
		if f.Method != "session/update" {
			return nil
		}
		var n sessionUpdate
		if err := json.Unmarshal(f.Params, &n); err != nil {
			return err
		}
		if n.SessionID != s.id {
			return nil
		}
		s.update(n.Update)
		return nil
	}
	err := s.w.responseError(f)
	id := string(f.ID)
	if id == s.compactID {
		s.compactID = ""
		if err == nil {
			err = stopError(f.Result)
		}
		s.mu.Lock()
		s.compact = none
		if err == nil {
			for _, p := range s.queue {
				p.queuedAcrossCompaction = true
			}
		}
		s.tokens = 0
		if s.onCompact != nil {
			s.onCompact(err == nil)
		}
		s.mu.Unlock()
		if err != nil {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
		}
		return nil
	}
	i := slices.IndexFunc(s.open, func(p *prompt) bool { return p.request == id })
	if i < 0 {
		return nil
	}
	p := s.open[i]
	if err == nil {
		s.start(p)
		err = stopError(f.Result)
	}
	if err != nil {
		if !p.started {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: p.id, Err: err})
		} else {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
		}
	}
	s.mu.Lock()
	s.open = slices.Delete(s.open, i, i+1)
	s.mu.Unlock()
	if len(s.open) == 0 && s.turn {
		s.turn = false
		clear(s.tools)
		s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnFinished})
	}
	return nil
}

func stopError(result json.RawMessage) error {
	var r struct{ StopReason string }
	if err := json.Unmarshal(result, &r); err != nil {
		return err
	}
	if r.StopReason != "end_turn" {
		return fmt.Errorf("agy prompt stopped: %s", r.StopReason)
	}
	return nil
}

type sessionUpdate struct {
	SessionID string
	Update    update
}

type update struct {
	SessionUpdate, ToolCallID, Title, Name, Status string
	Used                                           int
	Content                                        json.RawMessage
	RawInput, RawOutput                            json.RawMessage
}

func (s *session) update(u update) {
	switch u.SessionUpdate {
	case "usage_update":
		s.mu.Lock()
		shrank := s.compact == none && u.Used > 0 && u.Used < s.tokens
		if s.compact == none {
			s.tokens = u.Used
		}
		if shrank && s.onCompact != nil {
			s.onCompact(true)
		}
		s.mu.Unlock()
		return
	case "agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update":
	default:
		return
	}
	if s.compactID != "" {
		return
	}
	if len(s.open) > 0 {
		s.start(s.open[0])
	}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		var content struct{ Type, Text string }
		if json.Unmarshal(u.Content, &content) == nil && content.Type == "text" {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventText, Text: content.Text})
		}
	case "tool_call", "tool_call_update":
		if u.ToolCallID == "" {
			return
		}
		call, seen := s.tools[u.ToolCallID]
		if !seen {
			name := u.Name
			if name == "" {
				name = u.Title
			}
			call = &domain.ToolCall{ID: u.ToolCallID, Name: name, Input: u.RawInput}
			s.tools[u.ToolCallID] = call
			s.emit(domain.ModelEvent{Kind: domain.ModelEventToolCall, ToolCall: call})
		}
		if call != nil && (u.Status == "completed" || u.Status == "failed") {
			var err error
			if u.Status == "failed" {
				err = errors.New("agy tool call failed")
			}
			s.emit(domain.ModelEvent{Kind: domain.ModelEventToolResult, ToolCall: call, Text: string(u.RawOutput), Err: err})
			s.tools[u.ToolCallID] = nil
		}
	}
}
