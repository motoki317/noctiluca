package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/motoki317/noctiluca/prompts"
)

type watcher struct {
	life     lifecycle.Group
	repo     domain.WatchRepository
	hub      domain.ToolHub
	notify   func()
	mu       sync.Mutex
	ctx      context.Context
	stop     map[int64]func()
	wg       sync.WaitGroup
	failures chan error
}

func New(repo domain.WatchRepository, hub domain.ToolHub, notify func()) domain.Background {
	return &watcher{stop: make(map[int64]func()), repo: repo, hub: hub, notify: notify, failures: make(chan error, 1)}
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
		result := prompts.Watch{ID: pending.ID, Command: pending.Command, Interrupted: true}
		if err := w.complete(ctx, pending.ID, prompts.Render("watch", result)); err != nil {
			return err
		}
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
		domain.Builtin("core", "watch_create", w.create),
		domain.Builtin("core", "watch_list", w.list),
		domain.Builtin("core", "watch_delete", w.remove),
	}
}

func (w *watcher) create(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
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
	return w.run(w.ctx, pending)
}

func (w *watcher) run(lifetime context.Context, pending domain.Watch) (json.RawMessage, error) {
	result := prompts.Watch{Command: pending.Command, ID: pending.ID}
	// The watch can outlive the session that created it, so it has its own access to the tools.
	key := domain.SessionKey(fmt.Sprintf("watch:%d", pending.ID))
	grant, err := w.hub.OpenSession(key)
	if err != nil {
		result.Error = err.Error()
		return nil, errors.Join(err, w.complete(lifetime, pending.ID, prompts.Render("watch", result)))
	}
	ctx, cancel := context.WithDeadline(lifetime, pending.Deadline)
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
		w.hub.CloseSession(key)
		if lifetime.Err() != nil {
			return nil, lifetime.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			result.TimedOut = pending.Deadline.Local().Format(prompts.ClockLayout)
		} else {
			result.Error = err.Error()
		}
		return nil, errors.Join(err, w.complete(lifetime, pending.ID, prompts.Render("watch", result)))
	}
	done := make(chan struct{})
	w.stop[pending.ID] = func() { cancel(); <-done }
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer func() { w.mu.Lock(); delete(w.stop, pending.ID); w.mu.Unlock(); close(done) }()
		defer cancel()
		err := cmd.Wait()
		_ = kill()
		w.hub.CloseSession(key)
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
	return json.Marshal(map[string]int64{"id": pending.ID})
}

func watchOutput(t *output.Tail) string {
	if t.Cut {
		return prompts.Render("watch-cut", output.Limit) + "\n" + t.String()
	}
	return t.String()
}

func (w *watcher) Shutdown(ctx context.Context) error { return w.life.Shutdown(ctx) }

func (w *watcher) list(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
	running, err := w.repo.Unfinished(ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(running)
}

func (w *watcher) remove(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var in struct{ ID int64 }
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	w.mu.Lock()
	entry, err := w.repo.Delete(ctx, in.ID)
	stop := w.stop[in.ID]
	w.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if stop != nil {
		stop()
	}
	return json.Marshal(entry)
}
