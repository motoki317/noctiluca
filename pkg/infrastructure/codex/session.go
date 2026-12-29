package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type session struct {
	ctx                  context.Context
	cancel               context.CancelFunc
	stdin                io.WriteCloser
	frames               chan frame
	readErr              error
	nextID               int
	exited, done, wake   chan struct{}
	events               chan domain.ModelEvent
	thread, hash, bearer string
	daybreak             bool
	onCompact            func()

	mu              sync.Mutex
	closed, compact bool
	tokens          int
	current         *turn
	queue           []input
	commands        map[string]string
	agents          map[string]bool
}

type input struct {
	id       int64
	text     string
	internal bool
}

type turn struct {
	id, request                   string
	started, steering, compacting bool
	failure                       error
}

func (s *session) Events() <-chan domain.ModelEvent { return s.events }
func (s *session) ResumeToken() string              { return s.thread + ":" + s.hash }
func (s *session) Close() error                     { s.cancel(); <-s.done; return nil }

func (s *session) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current == nil && !s.compact && len(s.queue) == 0 && !s.background()
}

func (s *session) BackgroundRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.background()
}

func (s *session) background() bool {
	for _, running := range s.agents {
		if running {
			return true
		}
	}
	for _, id := range s.commands {
		if s.current == nil || s.current.id != id {
			return true
		}
	}
	return false
}

func (s *session) ContextTokens() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.compact {
		return 0
	}
	return s.tokens
}

func (s *session) Compact() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.compact {
		return
	}
	s.compact = true
	s.notify()
}

func (s *session) Send(ctx context.Context, in domain.UserInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.closed || s.ctx.Err() != nil {
		return errors.New("codex session closed")
	}
	s.queue = append(s.queue, input{id: in.ID, text: in.Text})
	s.notify()
	return nil
}

func (s *session) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *session) emit(e domain.ModelEvent) { domain.SendModelEvent(s.ctx, s.events, e) }

func (s *session) run() {
	defer close(s.done)
	defer close(s.events)
	err := s.loop()
	s.mu.Lock()
	s.closed = true
	queue := s.queue
	s.queue, s.current = nil, nil
	compact := s.compact
	s.mu.Unlock()
	if compact {
		s.finishCompact(err)
	}
	for _, in := range queue {
		if !in.internal {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: in.id, Err: err})
		}
	}
	s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
	s.cancel()
	s.stdin.Close()
	<-s.exited
}

func (s *session) loop() error {
	closing := s.ctx.Done()
	var interrupt string
	for {
		if s.ctx.Err() == nil {
			if err := s.flush(); err != nil {
				return err
			}
		} else if interrupt == "" {
			// Wait for the turn ID, interrupt it so Codex records the cut, then drain late userMessage items.
			closing = nil
			if s.current == nil {
				s.stdin.Close()
			} else if s.current.id != "" {
				interrupt, _ = s.request("turn/interrupt", object{"threadId": s.thread, "turnId": s.current.id})
			}
		}
		select {
		case <-closing:
		case <-s.wake:
		case f, ok := <-s.frames:
			if !ok {
				if s.readErr == errExited {
					return fmt.Errorf("%w; check `codex login status`", errExited)
				}
				return s.readErr
			}
			if interrupt != "" && f.Method == "" && string(f.ID) == interrupt {
				s.stdin.Close()
			}
			if err := s.handle(f); err != nil {
				return err
			}
		}
	}
}

func (s *session) flush() error {
	s.mu.Lock()
	t := s.current
	method := "turn/start"
	p := object{"threadId": s.thread}
	switch {
	case t == nil && s.compact:
		method = "thread/compact/start"
		s.tokens = 0
		t = &turn{compacting: true}
		s.current = t
	case len(s.queue) == 0 || t != nil && (t.compacting || t.request != "" || !t.started):
		s.mu.Unlock()
		return nil
	default:
		// Only one unconfirmed input: userMessage items carry no client input ID.
		p["input"] = []object{{"type": "text", "text": s.queue[0].text}}
		if t == nil {
			t = &turn{}
			s.current = t
			if s.daybreak {
				p["cyberAccessProgram"] = "daybreakBlue"
			}
		} else {
			t.steering = true
			method = "turn/steer"
			p["expectedTurnId"] = t.id
		}
	}
	s.mu.Unlock()
	var err error
	t.request, err = s.request(method, p)
	return err
}

func (s *session) response(f frame) error {
	t := s.current
	if t == nil || t.request != string(f.ID) {
		return nil
	}
	if f.Error != nil {
		switch {
		case t.compacting:
			s.finishCompact(f.Error)
		case t.steering:
			// A steer can race the end of its turn. Leave it queued for the next one.
			return nil
		default:
			s.mu.Lock()
			s.current = nil
			s.mu.Unlock()
			s.ack(f.Error)
		}
		return nil
	}
	if t.compacting {
		return nil
	}
	var result struct {
		Turn   struct{ ID string }
		TurnID string
	}
	if json.Unmarshal(f.Result, &result) != nil {
		return errors.New("invalid codex turn response")
	}
	id := result.Turn.ID
	if t.steering {
		id = result.TurnID
	}
	if id == "" || t.id != "" && id != t.id {
		return errors.New("invalid codex turn id")
	}
	s.mu.Lock()
	t.id = id
	s.mu.Unlock()
	return nil
}

func (s *session) ack(err error) {
	s.mu.Lock()
	in := s.queue[0]
	s.queue[0] = input{}
	s.queue = s.queue[1:]
	s.mu.Unlock()
	if in.internal {
		if err != nil {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
		}
		return
	}
	kind := domain.ModelEventInputStarted
	if err != nil {
		kind = domain.ModelEventInputRefused
	}
	s.emit(domain.ModelEvent{Kind: kind, InputID: in.id, Err: err})
}

func (s *session) finishCompact(err error) {
	s.mu.Lock()
	s.compact = false
	s.current = nil
	tokens := s.tokens
	s.mu.Unlock()
	if err != nil {
		slog.WarnContext(s.ctx, "Codex compaction failed", "thread", s.thread, "error", err)
	} else {
		slog.InfoContext(s.ctx, "Codex compaction completed", "thread", s.thread, "post_tokens", tokens)
	}
	if s.onCompact != nil {
		s.onCompact()
	}
}
