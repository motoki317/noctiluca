package watch

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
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
		if pending.Deadline.IsZero() {
			if err := w.complete(ctx, pending.ID, prompts.Render("watch", prompts.Watch{Command: pending.Command, Interrupted: true})); err != nil {
				return err
			}
			continue
		}
		_, _ = w.run(ctx, pending, domain.MCPEndpoint{}, true)
	}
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
		domain.Builtin("core", "wake_at", w.wake),
		domain.Builtin("core", "watch", w.watch),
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
	session, ok := domain.ToolSessionFromContext(ctx)
	if !ok {
		return nil, errors.New("tool session is required")
	}
	var in struct {
		Command string `json:"command"`
		Timeout string `json:"timeout"`
		CWD     string `json:"cwd"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if token := session.Hub.BearerToken; token != "" && (strings.Contains(in.Command, token) || strings.Contains(in.CWD, token)) {
		return nil, errors.New(prompts.Render("watch-credentials", nil))
	}
	timeout, err := time.ParseDuration(in.Timeout)
	if err != nil || timeout < time.Second || timeout > 168*time.Hour {
		return nil, errors.New("timeout must be a Go duration from 1s to 168h")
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
	pending := domain.Watch{Command: in.Command, CWD: in.CWD, Item: item}
	pending.Deadline = time.Now().UTC().Add(timeout)
	pending.ID, err = w.repo.Add(ctx, pending)
	if err != nil {
		return nil, err
	}
	return w.run(w.ctx, pending, session.Hub, false)
}

func (w *watcher) run(lifetime context.Context, pending domain.Watch, grant domain.MCPEndpoint, rerun bool) (json.RawMessage, error) {
	ctx, cancel := context.WithDeadline(lifetime, pending.Deadline)
	result := prompts.Watch{Command: pending.Command, Rerun: rerun}
	cmd := exec.CommandContext(ctx, "sh", "-c", pending.Command)
	cmd.Dir = pending.CWD
	cmd.Env = grant.AppendEnv(cmd.Environ())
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
	tail := &output.Tail{Bearer: grant.BearerToken}
	cmd.Stdout = tail
	cmd.Stderr = tail
	if err := cmd.Start(); err != nil {
		cancel()
		if lifetime.Err() != nil {
			return nil, lifetime.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			result.Rerun = false
			result.TimedOut = pending.Deadline.Local().Format(prompts.ClockLayout)
		} else {
			result.Error = err.Error()
		}
		return nil, errors.Join(err, w.complete(lifetime, pending.ID, prompts.Render("watch", result)))
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer cancel()
		err := cmd.Wait()
		_ = kill()
		if lifetime.Err() != nil {
			return
		}
		code := cmd.ProcessState.ExitCode()
		if err != nil && code == 0 {
			code = -1
		}
		result.Code = code
		result.Output = watchOutput(tail)
		if ctx.Err() == context.DeadlineExceeded {
			result.TimedOut = pending.Deadline.Local().Format(prompts.ClockLayout)
		}
		_ = w.complete(lifetime, pending.ID, prompts.Render("watch", result))
	}()
	return json.Marshal(map[string]int{"pid": cmd.Process.Pid})
}

func watchOutput(t *output.Tail) string {
	if t.Cut {
		return prompts.Render("watch-cut", output.Limit) + "\n" + t.String()
	}
	return t.String()
}

func (w *watcher) Shutdown(ctx context.Context) error { return w.life.Shutdown(ctx) }
