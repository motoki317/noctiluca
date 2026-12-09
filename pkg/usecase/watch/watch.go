package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
)

type watcher struct {
	life     lifecycle.Group
	repo     domain.WatchRepository
	inbox    domain.InboxRepository
	notify   func()
	mu       sync.Mutex
	ctx      context.Context
	wg       sync.WaitGroup
	failures chan error
}

func New(repo domain.WatchRepository, inbox domain.InboxRepository, notify func()) domain.Background {
	return &watcher{repo: repo, inbox: inbox, notify: notify, failures: make(chan error, 1)}
}

func (w *watcher) Start(ctx context.Context) error {
	ctx, finish, err := w.life.Begin(ctx)
	if err != nil {
		return err
	}
	defer finish()
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		w.mu.Lock()
		w.ctx = nil
		w.mu.Unlock()
		w.wg.Wait()
	}()
	unfinished, err := w.repo.Unfinished(ctx)
	if err != nil {
		return err
	}
	for _, pending := range unfinished {
		if err := w.repo.Complete(ctx, pending.ID, fmt.Sprintf("watch %q was interrupted by a restart, so its exit code is unknown", pending.Command), time.Now()); err != nil {
			return err
		}
	}
	w.notify()
	w.mu.Lock()
	w.ctx = ctx
	w.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil
	case err := <-w.failures:
		return err
	}
}

func (w *watcher) complete(ctx context.Context, id int64, outcome string) error {
	err := w.repo.Complete(ctx, id, outcome, time.Now())
	if err != nil {
		select {
		case w.failures <- err:
		default:
		}
		return err
	}
	w.notify()
	return nil
}

func (w *watcher) Tools() []domain.Tool {
	return []domain.Tool{
		{Name: "wake_at", MainSessionOnly: true, Description: "Schedule a note at an RFC3339 time, then end this turn. The note returns as a new input. A fresh session can receive it, so write in the note where to post the result.", InputSchema: json.RawMessage(`{"type":"object","properties":{"at":{"type":"string"},"note":{"type":"string","minLength":1}},"required":["at","note"],"additionalProperties":false}`), Handler: w.wake},
		{Name: "watch", MainSessionOnly: true, Description: "Start a shell command and end this turn immediately. The command, exit code, and output tail return as a new input.", InputSchema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","minLength":1},"cwd":{"type":"string","minLength":1}},"required":["command","cwd"],"additionalProperties":false}`), Handler: w.watch},
	}
}

func (w *watcher) wake(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	_, ok := domain.ToolSessionFromContext(ctx)
	if !ok {
		return nil, errors.New("tool session is required")
	}
	var in struct {
		At   time.Time `json:"at"`
		Note string    `json:"note"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.At.IsZero() || in.Note == "" {
		return nil, errors.New("at and note are required")
	}
	item := domain.InboxItem{SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation}
	item.SourceKey = "wake:" + uuid.NewString()
	item.ReadyAt = in.At
	item.Payload.Input.Text = in.Note
	id, err := w.inbox.Enqueue(ctx, item)
	if err != nil {
		return nil, err
	}
	w.notify()
	return json.Marshal(map[string]int64{"id": id})
}

func (w *watcher) watch(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	_, ok := domain.ToolSessionFromContext(ctx)
	if !ok {
		return nil, errors.New("tool session is required")
	}
	var in struct {
		Command string `json:"command"`
		CWD     string `json:"cwd"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if in.Command == "" || in.CWD == "" {
		return nil, errors.New("command and cwd are required")
	}
	item := domain.InboxItem{SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx == nil || w.ctx.Err() != nil {
		return nil, errors.New("watch service is not running")
	}
	id, err := w.repo.Add(ctx, domain.Watch{Command: in.Command, CWD: in.CWD, Item: item})
	if err != nil {
		return nil, err
	}
	lifetime := w.ctx
	cmd := exec.CommandContext(lifetime, "sh", "-c", in.Command)
	cmd.Dir = in.CWD
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	cmd.Cancel = kill
	// A descendant must not keep output pipes open after the command exits.
	cmd.WaitDelay = 100 * time.Millisecond
	output := &tail{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, w.complete(lifetime, id, fmt.Sprintf("watch %q failed to start: %s", in.Command, err)))
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		err := cmd.Wait()
		_ = kill()
		if lifetime.Err() != nil {
			return
		}
		code := cmd.ProcessState.ExitCode()
		if err != nil && code == 0 {
			code = -1
		}
		_ = w.complete(lifetime, id, fmt.Sprintf("watch %q exited with code %d\n%s", in.Command, code, output.String()))
	}()
	return json.Marshal(map[string]int{"pid": cmd.Process.Pid})
}

const tailBytes = 4096

type tail struct {
	mu   sync.Mutex
	data []byte
	cut  bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	if n > tailBytes-len(t.data) {
		t.cut = true
	}
	if len(p) >= tailBytes {
		t.data = append(t.data[:0], p[len(p)-tailBytes:]...)
	} else {
		if extra := len(t.data) + len(p) - tailBytes; extra > 0 {
			copy(t.data, t.data[extra:])
			t.data = t.data[:len(t.data)-extra]
		}
		t.data = append(t.data, p...)
	}
	return n, nil
}
func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cut {
		return fmt.Sprintf("(earlier output cut; last %d bytes follow)\n%s", tailBytes, t.data)
	}
	return string(t.data)
}

func (w *watcher) Shutdown(ctx context.Context) error { return w.life.Shutdown(ctx) }
