package freehand

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

type session struct {
	prefix     []string
	workdir    string
	hub        domain.MCPEndpoint
	prompt     string
	promptHash string
	ctx        context.Context
	cancel     context.CancelFunc
	ready      chan struct{}
	events     chan domain.ModelEvent
	done       chan struct{}

	mu      sync.Mutex
	inputs  []queuedInput
	running bool
	token   string
}

type queuedInput struct {
	id   int64
	text string
}

func (s *session) Send(ctx context.Context, input domain.UserInput) error {
	text := input.Text
	if input.SentDuringTurn {
		text = prompts.Render("freehand-queued", nil) + "\n\n" + text
	}
	text, err := domain.AppendAttachmentReferences(text, input.Attachments)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ctx.Err() != nil {
		return errors.New("freehand session is closed")
	}
	s.inputs = append(s.inputs, queuedInput{id: input.ID, text: text})
	select {
	case s.ready <- struct{}{}:
	default:
	}
	return nil
}

func (s *session) Events() <-chan domain.ModelEvent { return s.events }
func (s *session) BackgroundRunning() bool          { return false }
func (s *session) ContextTokens() int               { return 0 }
func (s *session) Compact()                         {}

func (s *session) ResumeToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

func (s *session) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.running && len(s.inputs) == 0
}

func (s *session) Close() error {
	s.cancel()
	<-s.done
	return nil
}

func (s *session) emit(event domain.ModelEvent) {
	domain.SendModelEvent(s.ctx, s.events, event)
}

func (s *session) loop() {
	defer close(s.done)
	defer close(s.events)
	defer func() {
		s.mu.Lock()
		s.inputs = nil
		s.running = false
		s.mu.Unlock()
	}()
	for s.ctx.Err() == nil {
		s.mu.Lock()
		batch := s.inputs
		s.inputs = nil
		s.running = len(batch) != 0
		token := s.token
		s.mu.Unlock()
		if len(batch) == 0 {
			select {
			case <-s.ctx.Done():
				return
			case <-s.ready:
			}
			continue
		}

		id, hash, _ := strings.Cut(token, ":")
		run := s.run(batch, id, hash)
		if run.missingSession && s.ctx.Err() == nil {
			slog.WarnContext(s.ctx, "FreeHand session is unavailable. Starting a fresh session.")
			s.mu.Lock()
			s.token = ""
			s.inputs = append(batch, s.inputs...)
			s.running = false
			s.mu.Unlock()
			continue
		}

		if run.started {
			if run.err != nil {
				s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: run.err})
			}
		} else {
			for _, input := range batch {
				s.emit(domain.ModelEvent{Kind: domain.ModelEventInputRefused, InputID: input.id, Err: run.err})
			}
		}
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
		s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnFinished})
	}
}

type runOutcome struct {
	started        bool
	missingSession bool
	err            error
}

func (s *session) run(batch []queuedInput, id, previousHash string) runOutcome {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	var prefix, args []string
	if id != "" {
		args = append(args, "--resume", id)
	}
	if id == "" || previousHash != s.promptHash {
		if id != "" {
			prefix = append(prefix, prompts.Render("freehand-replace", nil))
		}
		prefix = append(prefix, s.prompt)
	}
	texts := make([]string, 0, len(batch))
	for _, input := range batch {
		texts = append(texts, input.text)
	}
	prefix = append(prefix, strings.Join(texts, "\n\n---\n\n"))
	cmd, stderr := s.command(ctx, append(args, "-p", "-", "--json")...)
	cmd.Stdin = strings.NewReader(strings.Join(prefix, "\n\n"))
	stdout, writer, err := os.Pipe()
	if err != nil {
		return runOutcome{err: fmt.Errorf("create freehand stdout: %w", err)}
	}
	defer stdout.Close()
	cmd.Stdout = writer
	err = cmd.Start()
	_ = writer.Close()
	if err != nil {
		return runOutcome{err: fmt.Errorf("start freehand: %s", s.redact(err.Error()))}
	}
	var exitErr error
	exited := make(chan struct{})
	go func() {
		exitErr = waitCommand(cmd)
		close(exited)
	}()
	stop := context.AfterFunc(ctx, func() {
		<-exited
		_ = stdout.Close()
	})
	defer stop()

	stream := runStream{session: s, batch: batch}
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	var streamErr error
	for scan.Scan() {
		if line := strings.TrimSpace(scan.Text()); line != "" {
			streamErr = stream.handle(s.redact(line))
			if streamErr != nil {
				break
			}
		}
	}
	if scan.Err() != nil {
		streamErr = fmt.Errorf("read freehand events: %w", scan.Err())
	}
	if streamErr != nil {
		cancel()
		_ = stdout.Close()
	}
	<-exited
	out := runOutcome{started: stream.started}
	tail := strings.TrimSpace(stderr.String())
	var exit *exec.ExitError
	if id != "" && !stream.sawSession && streamErr == nil && errors.As(exitErr, &exit) && exit.ExitCode() == 2 &&
		strings.Contains(tail, "No single session matches") {
		out.missingSession = true
	}
	out.err = errors.Join(streamErr, stream.resultErr, exitErr)
	if out.err == nil {
		switch {
		case !stream.started:
			out.err = errors.New("freehand exited before model_call")
		case !stream.sawResult:
			out.err = errors.New("freehand exited without a result event")
		}
	}
	if out.err != nil && tail != "" {
		slog.WarnContext(ctx, "FreeHand command failed", "error", out.err, "stderr", tail)
	}
	return out
}

type runStream struct {
	session    *session
	batch      []queuedInput
	sawSession bool
	id         string
	started    bool
	toolCount  int
	activeTool string
	sawResult  bool
	resultErr  error
}

func (r *runStream) handle(line string) error {
	var header struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(line), &header); err != nil {
		return errors.New("invalid freehand JSON event")
	}
	switch header.Type {
	case "session", "model_call", "tool_start", "tool_end", "result":
	default:
		return nil
	}
	var event struct {
		Schema  int             `json:"schema"`
		ID      string          `json:"id"`
		Args    json.RawMessage `json:"args"`
		Result  string          `json:"result"`
		Status  string          `json:"status"`
		Summary string          `json:"summary"`
	}
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return errors.New("invalid freehand JSON event")
	}
	s := r.session
	switch header.Type {
	case "session":
		r.sawSession = true
		if event.Schema != 1 {
			return fmt.Errorf("unsupported freehand event schema %d, expected 1", event.Schema)
		}
		if event.ID == "" {
			return errors.New("freehand session event has no id")
		}
		r.id = event.ID
	case "model_call":
		if r.id == "" {
			return errors.New("freehand model_call arrived before a session event")
		}
		if !r.started {
			r.started = true
			s.mu.Lock()
			s.token = r.id + ":" + s.promptHash
			s.mu.Unlock()
			s.emit(domain.ModelEvent{Kind: domain.ModelEventTurnStarted})
			for _, input := range r.batch {
				s.emit(domain.ModelEvent{Kind: domain.ModelEventInputStarted, InputID: input.id})
			}
		}
	case "tool_start":
		r.toolCount++
		r.activeTool = strconv.Itoa(r.toolCount)
		s.emit(domain.ModelEvent{Kind: domain.ModelEventToolCall,
			ToolCall: &domain.ToolCall{ID: r.activeTool, Name: "bash", Input: event.Args}})
	case "tool_end":
		if r.activeTool != "" {
			s.emit(domain.ModelEvent{Kind: domain.ModelEventToolResult, Text: event.Result,
				ToolCall: &domain.ToolCall{ID: r.activeTool, Name: "bash"}})
			r.activeTool = ""
		}
	case "result":
		r.sawResult = true
		if event.Status != "done" && event.Status != "replied" {
			status := s.redact(event.Status)
			slog.WarnContext(s.ctx, "FreeHand turn failed", "status", status, "summary", s.redact(event.Summary))
			if output.IsCauseIdentifier(status) {
				r.resultErr = fmt.Errorf("freehand result %q", status)
			} else {
				r.resultErr = errors.New("freehand turn failed")
			}
		}
	}
	return nil
}
