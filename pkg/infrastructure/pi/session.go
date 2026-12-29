package pi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type input struct {
	id   int64
	text string
}

type session struct {
	ctx        context.Context
	cancel     context.CancelFunc
	id, bearer string
	empty      bool
	events     chan domain.ModelEvent
	wake, done chan struct{}
	onCompact  func()

	mu                          sync.Mutex
	queue                       []input
	pending                     string
	turn, requested, compacting bool
	tokens                      int

	accepted bool
	failure  error
}

func (s *session) Events() <-chan domain.ModelEvent { return s.events }
func (s *session) ResumeToken() string              { return s.id }
func (s *session) BackgroundRunning() bool          { return false }
func (s *session) Close() error                     { s.cancel(); <-s.done; return nil }

func (s *session) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.turn && len(s.queue) == 0 && !s.requested && !s.compacting
}

func (s *session) ContextTokens() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.requested || s.compacting {
		return 0
	}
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
	if s.ctx.Err() == nil {
		s.requested = true
		s.notify()
	}
}

func (s *session) Send(ctx context.Context, in domain.UserInput) error {
	text, err := domain.AppendAttachmentReferences(in.Text, in.Attachments)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ctx.Err() != nil {
		return errors.New("pi session closed")
	}
	// Close must be able to buffer every acknowledgement without a reader.
	if len(s.queue)+len(s.events) >= cap(s.events) {
		return errors.New("pi input queue full")
	}
	s.queue = append(s.queue, input{in.ID, text})
	s.notify()
	return nil
}

func (s *session) write(enc *json.Encoder) {
	for cmd := map[string]string{"type": "get_session_stats"}; ; cmd = s.next() {
		if cmd != nil && enc.Encode(cmd) != nil {
			if s.ctx.Err() == nil {
				slog.WarnContext(s.ctx, "Write Pi command failed", "command", cmd["type"])
				s.cancel()
			}
			return
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		}
	}
}

func (s *session) next() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != "" || s.compacting || s.ctx.Err() != nil || s.requested && s.turn {
		return nil
	}
	if s.requested {
		s.pending = "compact"
		return map[string]string{"type": "compact"}
	}
	if len(s.queue) == 0 {
		return nil
	}
	// Pi does not echo request IDs on user messages. Keep only one prompt awaiting take-up.
	s.pending = "prompt"
	return map[string]string{"type": "prompt", "streamingBehavior": "steer", "message": s.queue[0].text}
}

func (s *session) emit(e domain.ModelEvent) { domain.SendModelEvent(s.ctx, s.events, e) }

func (s *session) acknowledge(err error) {
	s.mu.Lock()
	id := s.queue[0].id
	s.mu.Unlock()
	e := domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: id}
	if err != nil {
		e.Kind = domain.ModelEventInputRefused
		e.Err = err
	}
	select {
	case s.events <- e:
	case <-s.ctx.Done():
		// The core drains after Close. Discard only non-acknowledgements if the buffer filled.
		for len(s.events) == cap(s.events) {
			select {
			case old := <-s.events:
				if old.Kind == domain.ModelEventInputStarted || old.Kind == domain.ModelEventInputRefused {
					s.events <- old
				}
			default:
			}
		}
		s.events <- e
	}
	s.mu.Lock()
	s.queue[0] = input{}
	s.queue = s.queue[1:]
	s.pending = ""
	s.accepted = false
	s.mu.Unlock()
	s.notify()
}

func (s *session) finish(err error) {
	s.mu.Lock()
	n := len(s.queue)
	requested := s.requested
	s.mu.Unlock()
	for range n {
		s.acknowledge(err)
	}
	if requested && s.onCompact != nil {
		s.onCompact()
	}
}
