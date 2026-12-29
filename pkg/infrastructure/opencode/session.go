package opencode

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type prompt struct {
	input      int64
	text, wire string
	posted     bool
}

type session struct {
	server
	ctx        context.Context
	cancel     context.CancelFunc
	id         string
	events     chan domain.ModelEvent
	wake, done chan struct{}
	onCompact  func()

	mu                 sync.Mutex
	pending            []*prompt
	jobs               map[string]bool
	active, compacting bool
	tokens             int

	// Only the event loop advances the wire protocol.
	compactID              string
	compactErr             error
	compactDelivered, turn bool
	tools                  map[string]string
	reply                  string
}

func (s *session) Events() <-chan domain.ModelEvent { return s.events }
func (s *session) ResumeToken() string              { return s.id }
func (s *session) Close() error                     { s.cancel(); <-s.done; return nil }
func (s *session) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.active && !s.compacting && len(s.pending) == 0 && len(s.jobs) == 0
}

func (s *session) BackgroundRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.jobs) != 0
}

func (s *session) ContextTokens() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.compacting {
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

func (s *session) Send(ctx context.Context, input domain.UserInput) error {
	text, err := domain.AppendAttachmentReferences(input.Text, input.Attachments)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ctx.Err() != nil {
		return errors.New("opencode session closed")
	}
	if slices.ContainsFunc(s.pending, func(p *prompt) bool { return p.input == input.ID }) {
		return errors.New("opencode input already pending")
	}
	// Leave room for every acknowledgement at shutdown, including the one being sent.
	if len(s.pending)+len(s.events)+1 >= cap(s.events) {
		return errors.New("opencode input queue full")
	}
	s.pending = append(s.pending, &prompt{input: input.ID, text: text, wire: fmt.Sprintf("msg_%s_%d", s.id, input.ID)})
	s.notify()
	return nil
}

func (s *session) Compact() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.compacting && s.ctx.Err() == nil {
		s.compacting = true
		s.notify()
	}
}

func (s *session) emit(e domain.ModelEvent) { domain.SendModelEvent(s.ctx, s.events, e) }

func (s *session) acknowledge(id string, err error) {
	s.mu.Lock()
	i := slices.IndexFunc(s.pending, func(p *prompt) bool { return p.wire == id })
	if i < 0 {
		s.mu.Unlock()
		return
	}
	input := s.pending[i].input
	s.pending = slices.Delete(s.pending, i, i+1)
	if s.compacting && len(s.pending) == 0 {
		s.notify()
	}
	s.mu.Unlock()
	e := domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: input}
	if err != nil {
		e.Kind = domain.ModelEventInputRefused
		e.Err = err
	}
	select {
	case s.events <- e:
	case <-s.ctx.Done():
		// The core drains events after Close returns. Only acknowledgements matter then.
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
}

func (s *session) run(scan *bufio.Scanner) {
	defer close(s.done)
	defer close(s.events)
	frames := make(chan frame)
	go s.read(scan, frames)
	s.tools = map[string]string{}
	err := s.loop(frames)
	s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: err})
	s.cancel()
	s.refusePending(err)
	if s.compacting {
		s.finishCompact(err)
	}
	<-s.exited
}

func (s *session) inputs() []*prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.pending)
}

func (s *session) refusePending(err error) {
	for _, p := range s.inputs() {
		if p.posted || s.ctx.Err() != nil {
			s.acknowledge(p.wire, err)
		}
	}
}

func (s *session) loop(frames <-chan frame) error {
	for {
		if s.ctx.Err() == nil {
			s.flush()
		}
		select {
		case <-s.wake:
		case f, ok := <-frames:
			if !ok {
				return errors.New("opencode event stream closed")
			}
			if err := s.handle(f); err != nil {
				return err
			}
		}
	}
}

func (s *session) flush() {
	if s.compactID != "" {
		return
	}
	s.mu.Lock()
	compact := s.compacting && !s.active && len(s.pending) == 0
	s.mu.Unlock()
	if compact {
		s.compactID = "msg_" + rand.Text()
		s.compactErr = errors.New("opencode compaction interrupted")
		if err := s.call(s.ctx, "session/"+s.id+"/compact", map[string]string{"id": s.compactID, "delivery": "queue"}, nil); err != nil {
			s.finishCompact(err)
		}
		return
	}
	for _, p := range s.inputs() {
		if !p.posted {
			if err := s.post(p); err != nil && s.ctx.Err() == nil {
				s.acknowledge(p.wire, err)
			}
		}
	}
}

func (s *session) post(p *prompt) error {
	path := "session/" + s.id + "/"
	// A pending ID wakes its inbox item. A delivered ID returns 200 without starting work.
	base := p.wire
	p.posted = true
	for attempt := 1; ; attempt++ {
		var message struct{ ID, Type string }
		err := s.call(s.ctx, path+"message/"+p.wire, nil, &message)
		if errors.Is(err, errMissing) {
			return s.call(s.ctx, path+"prompt", map[string]string{"id": p.wire, "text": p.text, "delivery": "steer"}, nil)
		}
		if err != nil {
			return err
		}
		if message.ID != p.wire || message.Type != "user" {
			return errors.New("unexpected opencode message")
		}
		p.wire = fmt.Sprintf("%s_%d", base, attempt)
	}
}

func (s *session) finishCompact(err error) {
	s.compactID = ""
	s.compactDelivered = false
	s.mu.Lock()
	s.compacting = false
	if err == nil {
		s.tokens = 0
	}
	s.mu.Unlock()
	if err != nil {
		slog.WarnContext(s.ctx, "OpenCode compaction failed", "error", err)
	} else {
		slog.InfoContext(s.ctx, "OpenCode compaction completed", "session", s.id)
	}
	if s.onCompact != nil {
		s.onCompact()
	}
	s.notify()
}
