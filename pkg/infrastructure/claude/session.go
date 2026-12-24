package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

const maxFrameSize = 16 << 20

var errWriteInput = errors.New("write claude input failed")

type initializationExit struct{ messages []string }

func (e *initializationExit) Error() string {
	detail := strings.Join(e.messages, "; ")
	if detail == "" {
		detail = authRemedy
	}
	return "claude exited before initialization: " + detail
}

type session struct {
	ctx          context.Context
	cancel       context.CancelFunc
	cmd          *exec.Cmd
	stdin        *os.File
	writeLock    chan struct{}
	events       chan domain.ModelEvent
	done         chan struct{}
	processDone  chan struct{}
	shutdownDone chan struct{}
	ready        chan error
	mu           sync.RWMutex
	token        string
	pending      map[string]int64
	parser       parser

	compactWake      chan struct{}
	compactDone      chan struct{}
	onCompactionDone func()
	compactRequested bool
	compactFailed    bool
	contextTokens    int

	initErr *initializationExit
}

// openPrompt returns a file without a path, so that nothing stays behind when noctiluca is killed.
func openPrompt(text string) (*os.File, error) {
	file, err := os.CreateTemp("", "noctiluca-claude-")
	if err != nil {
		return nil, err
	}
	err = os.Remove(file.Name())
	if err == nil {
		_, err = file.WriteString(text)
	}
	if err == nil {
		// On macOS, /dev/fd shares the offset of the inherited descriptor.
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func startSession(ctx context.Context, executable string, args []string, config domain.ModelSessionConfig) (*session, error) {
	prompt, err := openPrompt(config.SystemPrompt)
	if err != nil {
		return nil, fmt.Errorf("write claude prompt: %w", err)
	}
	defer prompt.Close()
	sessionCtx, cancel := context.WithCancel(ctx)
	s := &session{ctx: sessionCtx, cancel: cancel, writeLock: make(chan struct{}, 1), events: make(chan domain.ModelEvent, 64), done: make(chan struct{}), processDone: make(chan struct{}), shutdownDone: make(chan struct{}), ready: make(chan error, 1), token: config.ResumeToken}
	s.compactWake, s.compactDone = make(chan struct{}, 1), make(chan struct{})
	s.onCompactionDone = config.OnCompactionDone
	// The child gets ExtraFiles[0] as descriptor 3.
	cmd := exec.Command(executable, append(args, "--append-system-prompt-file", "/dev/fd/3")...)
	cmd.ExtraFiles = []*os.File{prompt}
	cmd.Dir, cmd.Env = config.Workdir, childEnv(config.ToolHub)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	s.cmd = cmd
	input, output, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("create claude stdin: %w", err)
	}
	s.stdin, cmd.Stdin = output, input
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		cancel()
		_ = input.Close()
		_ = output.Close()
		return nil, fmt.Errorf("create claude stdout: %w", err)
	}
	cmd.Stdout = stdoutWriter
	// Nil stderr uses the null device, with no copier waiting on descendants.
	// Raw stderr can contain credentials or tool output, so it never reaches logs.
	if err := cmd.Start(); err != nil {
		cancel()
		_ = input.Close()
		_ = output.Close()
		_ = stdout.Close()
		_ = stdoutWriter.Close()
		return nil, errors.New("start claude failed")
	}
	_ = input.Close()
	_ = stdoutWriter.Close()
	go func() {
		_ = cmd.Wait()
		// Descendants can retain stdout and session credentials after their parent exits.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		close(s.processDone)
	}()
	go s.runCompaction()
	go s.shutdown()
	go s.read(stdout, config.ToolHub.BearerToken)
	initCtx, initCancel := context.WithTimeout(ctx, 10*time.Second)
	defer initCancel()
	err = s.write(initCtx, map[string]any{"type": "control_request", "request_id": "initialize", "request": map[string]string{"subtype": "initialize"}})
	if err != nil && initCtx.Err() == nil {
		err = &initializationExit{}
	}
	if err == nil {
		select {
		case err = <-s.ready:
		case <-s.done:
			err = &initializationExit{}
		case <-initCtx.Done():
			err = initCtx.Err()
		}
	}
	if err != nil {
		_ = s.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		} else if s.initErr != nil {
			err = s.initErr
		}
		return nil, fmt.Errorf("initialize claude: %w", err)
	}
	return s, nil
}

func (s *session) shutdown() {
	defer close(s.shutdownDone)
	<-s.ctx.Done()
	_ = s.stdin.Close()
	<-s.compactDone
	_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-s.processDone:
	case <-timer.C:
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	}
}

func (s *session) read(stdout io.ReadCloser, bearer string) {
	defer close(s.done)
	defer close(s.events)
	defer stdout.Close()
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64<<10), maxFrameSize)
	var readErr error
	initialized := false
	// Read to EOF even after a close, because unread frames can hold a startup error or report started inputs.
	for scan.Scan() {
		if len(scan.Bytes()) == 0 {
			continue
		}
		data := scan.Bytes()
		if bearer != "" {
			data = bytes.ReplaceAll(data, []byte(bearer), []byte("[redacted]"))
		}
		f, err := parseFrame(data)
		if err != nil {
			readErr = err
			break
		}
		if f.SessionID != "" && (f.Type == "system" && f.Subtype == "init" || f.Type == "result") {
			s.mu.Lock()
			s.token = f.SessionID
			s.mu.Unlock()
		}
		if f.Type == "control_response" && f.Response.RequestID == "initialize" {
			var err error
			if f.Response.Subtype != "success" {
				err = errors.New("claude rejected initialization")
			} else {
				initialized = true
			}
			select {
			case s.ready <- err:
			default:
			}
		}
		if !initialized && f.failedResult() {
			s.initErr = &initializationExit{messages: f.Errors}
		}
		if f.Type == "control_request" {
			response := map[string]any{"subtype": "error", "request_id": f.RequestID, "error": "Unsupported control request"}
			if f.Request.Subtype == "can_use_tool" {
				// Every input gets the native tools of noctiluca's Unix user, so the adapter allows each permission prompt.
				response = map[string]any{"subtype": "success", "request_id": f.RequestID, "response": map[string]any{"behavior": "allow", "updatedInput": f.Request.Input}}
			}
			controlCtx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
			err := s.write(controlCtx, map[string]any{"type": "control_response", "response": response})
			cancel()
			if err != nil && s.ctx.Err() == nil {
				readErr = err
				break
			}
		}
		s.mu.Lock()
		s.recordContextTokens(f)
		if f.Type == "system" && f.ParentToolUseID == "" {
			if f.Subtype == "compact_boundary" {
				s.contextTokens = f.CompactMetadata.PostTokens
				slog.InfoContext(s.ctx, "Claude compaction completed", "session", s.token,
					"pre_tokens", f.CompactMetadata.PreTokens, "post_tokens", f.CompactMetadata.PostTokens)
			}
			if s.parser.compacting && f.Subtype == "status" && f.CompactResult == "failed" {
				s.warnCompactionFailure()
			}
		}
		wasIdle := s.idle()
		hadCompaction := s.compactionInFlight()
		events := s.parser.events(f, s.pending)
		compactionFinished := hadCompaction && !s.compactionInFlight()
		if compactionFinished && f.failedResult() {
			s.warnCompactionFailure()
		}
		if !compactionFinished && !wasIdle && s.idle() && len(events) == 0 {
			events = append(events, domain.ModelEvent{Kind: domain.ModelEventBackgroundDone})
		}
		s.wakeRequestedCompaction()
		s.mu.Unlock()
		if compactionFinished && s.onCompactionDone != nil {
			s.onCompactionDone()
		}
		for _, event := range events {
			s.emit(event)
		}
	}
	if s.ctx.Err() == nil {
		if readErr == nil && scan.Err() != nil {
			readErr = errors.New("read claude stream failed")
		}
		if readErr == nil {
			readErr = errors.New("claude process exited unexpectedly: " + authRemedy)
		}
		s.emit(domain.ModelEvent{Kind: domain.ModelEventError, Err: readErr})
	}
	s.cancel()
	<-s.processDone
	<-s.shutdownDone
}

func (s *session) warnCompactionFailure() {
	if !s.compactFailed {
		slog.WarnContext(s.ctx, "Claude compaction failed", "session", s.token)
		s.compactFailed = true
	}
}

func (s *session) recordContextTokens(f frame) {
	if f.Type != "assistant" || f.ParentToolUseID != "" || s.parser.compacting {
		return
	}
	if u := f.Message.Usage; u != nil {
		s.contextTokens = u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
	}
}

func (s *session) wakeRequestedCompaction() {
	if s.compactRequested && s.canCompact() {
		s.wakeCompaction()
	}
}

func (s *session) wakeCompaction() {
	select {
	case s.compactWake <- struct{}{}:
	default:
	}
}

func (s *session) runCompaction() {
	defer close(s.compactDone)
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.compactWake:
			s.compactIfReady()
		}
	}
}

func (s *session) compactIfReady() {
	// Take writeLock before checking canCompact so a concurrent Send cannot overtake /compact.
	select {
	case s.writeLock <- struct{}{}:
	case <-s.ctx.Done():
		return
	}
	defer func() { <-s.writeLock }()
	s.mu.Lock()
	if s.ctx.Err() != nil || !s.compactRequested || !s.canCompact() {
		s.mu.Unlock()
		return
	}
	s.compactRequested = false
	s.compactFailed = false
	id := uuid.NewString()
	s.parser.compactUUID = id
	value := map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": prompts.Render("compact", nil)}, "parent_tool_use_id": nil, "uuid": id, "session_id": s.token}
	s.mu.Unlock()
	if err := s.writeLocked(s.ctx, value); errors.Is(err, errWriteInput) {
		slog.WarnContext(s.ctx, "Write Claude compaction failed", "error", err)
	}
}

func (s *session) emit(event domain.ModelEvent) {
	domain.SendModelEvent(s.ctx, s.events, event)
}

func (s *session) write(ctx context.Context, value any) error {
	select {
	case s.writeLock <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return errors.New("claude session is closed")
	}
	defer func() { <-s.writeLock }()
	return s.writeLocked(ctx, value)
}

func (s *session) writeLocked(ctx context.Context, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ctx.Err() != nil {
		return errors.New("claude session is closed")
	}
	_ = s.stdin.SetWriteDeadline(time.Time{})
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = s.stdin.SetWriteDeadline(time.Now()); close(stopped) })
	_, err = s.stdin.Write(append(data, '\n'))
	if !stop() {
		<-stopped
	}
	if err != nil {
		ctxErr := ctx.Err()
		s.cancel() // A partial line cannot be retried on the same stream.
		if ctxErr != nil {
			return ctxErr
		}
		return errWriteInput
	}
	return nil
}

func (s *session) Send(ctx context.Context, input domain.UserInput) error {
	// Claude CLI wraps mid-turn inputs in its own reminder, so input.SentDuringTurn is unused.
	text, err := domain.AppendAttachmentReferences(input.Text, input.Attachments)
	if err != nil {
		return err
	}
	id := uuid.NewString()
	value := map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": text}, "parent_tool_use_id": nil, "uuid": id}
	if token := s.ResumeToken(); token != "" {
		value["session_id"] = token
	}
	s.mu.Lock()
	if s.pending == nil {
		s.pending = make(map[string]int64)
	}
	s.pending[id] = input.ID
	s.mu.Unlock()
	if err := s.write(ctx, value); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.wakeRequestedCompaction()
		s.mu.Unlock()
		return err
	}
	return nil
}

func (s *session) Events() <-chan domain.ModelEvent { return s.events }
func (s *session) ResumeToken() string              { s.mu.RLock(); defer s.mu.RUnlock(); return s.token }
func (s *session) ContextTokens() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.compactRequested || s.compactionInFlight() {
		return 0
	}
	return s.contextTokens
}

func (s *session) Compact() {
	s.mu.Lock()
	s.compactRequested = true
	s.mu.Unlock()
	s.wakeCompaction()
}

func (s *session) Idle() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.idle()
}
func (s *session) BackgroundRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.parser.tasks) != 0
}

func (s *session) idle() bool {
	return s.canCompact() && len(s.parser.tasks) == 0
}

func (s *session) canCompact() bool {
	return len(s.pending) == 0 && !s.parser.active && !s.compactionInFlight()
}

func (s *session) compactionInFlight() bool { return s.parser.compactUUID != "" }

func (s *session) Close() error { s.cancel(); <-s.done; return nil }
