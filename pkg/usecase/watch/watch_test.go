package watch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/util/output"
	"github.com/stretchr/testify/require"
)

func take[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Fatal("timeout")
		var zero T
		return zero
	}
}
func setup(t *testing.T) (domain.WatchRepository, domain.InboxRepository, func() domain.Background) {
	t.Helper()
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "history.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	watches, inbox := repository.NewWatchRepository(db), repository.NewInboxRepository(db)
	return watches, inbox, func() domain.Background {
		return New(watches, inbox, func() {})
	}
}
func nextNote(t *testing.T, inbox domain.InboxRepository, count int) string {
	t.Helper()
	var items []domain.InboxItem
	require.Eventually(t, func() bool {
		var err error
		items, err = inbox.Active(t.Context())
		return err == nil && len(items) == count
	}, 3*time.Second, time.Millisecond)
	return items[count-1].Payload.Input.Text
}
func start(t *testing.T, w domain.Background) (context.CancelFunc, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Start(ctx) }()
	impl := w.(*watcher)
	require.Eventually(t, func() bool { impl.mu.Lock(); defer impl.mu.Unlock(); return impl.ctx != nil }, time.Second, time.Millisecond)
	return cancel, done
}
func toolContext(t *testing.T) context.Context {
	return domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey})
}

func TestMainSessionOnlyTools(t *testing.T) {
	w := &watcher{}
	mainSessionOnly := map[string]bool{}
	for _, tool := range w.Tools() {
		mainSessionOnly[tool.Name] = tool.MainSessionOnly
	}
	require.Equal(t, map[string]bool{
		"watch":   true,
		"wake_at": true,
	}, mainSessionOnly)
}

func TestWakeupPersistsWithoutDelivery(t *testing.T) {
	_, inbox, factory := setup(t)
	at := time.Now().Add(time.Hour).UTC()
	payload, err := json.Marshal(map[string]any{"at": at, "note": "remember"})
	require.NoError(t, err)
	_, err = factory().Tools()[0].Handler(toolContext(t), payload)
	require.NoError(t, err)
	w := factory()
	cancel, done := start(t, w)
	require.Equal(t, "remember", nextNote(t, inbox, 1))
	items, err := inbox.Active(t.Context())
	require.NoError(t, err)
	require.True(t, items[0].ReadyAt.Equal(at))
	require.Equal(t, domain.InboxPending, items[0].Status)
	require.Equal(t, domain.MainSessionKey, items[0].SessionKey)
	cancel()
	require.NoError(t, take(t, done))
}

const cutMarker = "(earlier output cut; last 4096 bytes follow)\n"

func TestTailMarksOnlyDroppedBytes(t *testing.T) {
	var short output.Tail
	_, _ = short.Write([]byte("ok"))
	require.Equal(t, "ok", short.String())

	var buf output.Tail
	full := strings.Repeat("x", output.Limit)
	_, _ = buf.Write([]byte(full))
	require.Equal(t, full, watchOutput(&buf))
	_, _ = buf.Write([]byte("!"))
	require.Equal(t, cutMarker+full[1:]+"!", watchOutput(&buf))
}

func TestWatchTailAndShutdownGroup(t *testing.T) {
	watches, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	dir := t.TempDir()
	call := func(command string) {
		raw, err := json.Marshal(map[string]string{"timeout": "1m", "command": command, "cwd": dir})
		require.NoError(t, err)
		_, err = w.Tools()[1].Handler(toolContext(t), raw)
		require.NoError(t, err)
	}
	call("printf '%05000d' 0; printf stderr >&2; exit 7")
	note := nextNote(t, inbox, 1)
	header, tail, ok := strings.Cut(note, "\n")
	require.True(t, ok)
	require.Contains(t, header, "code 7")
	require.True(t, strings.HasPrefix(tail, cutMarker))
	require.Len(t, tail, len(cutMarker)+output.Limit)
	require.True(t, strings.HasSuffix(note, "stderr"))
	call("sleep 30 & child=$!; echo $child > child.pid; wait")
	var pid int
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(filepath.Join(dir, "child.pid"))
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
		return err == nil
	}, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, take(t, done))
	require.Eventually(t, func() bool {
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		return os.IsNotExist(err) || strings.Contains(string(data), ") Z ")
	}, time.Second, time.Millisecond)
	pending, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Contains(t, pending[0].Command, "sleep 30")
}

func TestFailedSpawnIsDurable(t *testing.T) {
	watches, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	raw, err := json.Marshal(map[string]string{"timeout": "1m", "command": "true", "cwd": filepath.Join(t.TempDir(), "missing")})
	require.NoError(t, err)
	_, err = w.Tools()[1].Handler(toolContext(t), raw)
	require.Error(t, err)
	require.Contains(t, nextNote(t, inbox, 1), "failed to start")
	pending, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Empty(t, pending)
	cancel()
	require.NoError(t, take(t, done))
}

func TestWatchHubEnvironment(t *testing.T) {
	_, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	hub := domain.MCPEndpoint{URL: "http://127.0.0.1:9090/mcp", BearerToken: "fixture-secret"}
	ctx := domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey, Hub: hub})
	run := func(command string) error {
		raw, err := json.Marshal(map[string]string{"timeout": "1m", "cwd": t.TempDir(), "command": command})
		require.NoError(t, err)
		_, err = w.Tools()[1].Handler(ctx, raw)
		return err
	}
	require.ErrorContains(t, run("echo "+hub.BearerToken), "credentials")
	command := `printf '%s %s' "$` + domain.HubURLEnv + `" "$` + domain.HubBearerEnv + `"`
	require.NoError(t, run(command))
	note := nextNote(t, inbox, 1)
	require.NotContains(t, note, hub.BearerToken)
	require.Contains(t, note, hub.URL+" [redacted]")
	cancel()
	require.NoError(t, take(t, done))
}

func TestWatchRejectsBadTimeout(t *testing.T) {
	watches, _, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	dir := t.TempDir()
	for _, timeout := range []string{"", "0s", "999ms", "169h", "abc"} {
		in := map[string]string{"command": "touch started", "cwd": dir}
		if timeout != "" {
			in["timeout"] = timeout
		}
		raw, err := json.Marshal(in)
		require.NoError(t, err)
		_, err = w.Tools()[1].Handler(toolContext(t), raw)
		require.ErrorContains(t, err, "1s to 168h")
	}
	cancel()
	require.NoError(t, take(t, done))
	pending, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Empty(t, pending)
	require.NoFileExists(t, filepath.Join(dir, "started"))
}

func TestWatchTimeoutKillsGroupAndReports(t *testing.T) {
	_, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	dir := t.TempDir()
	raw, err := json.Marshal(map[string]string{"command": "sleep 30 & echo $! > child.pid; echo ready; wait", "cwd": dir, "timeout": "1s"})
	require.NoError(t, err)
	_, err = w.Tools()[1].Handler(toolContext(t), raw)
	require.NoError(t, err)
	note := nextNote(t, inbox, 1)
	require.Contains(t, note, "timed out at")
	require.Contains(t, note, "\nready")
	data, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		stat, err := os.ReadFile("/proc/" + strings.TrimSpace(string(data)) + "/stat")
		return os.IsNotExist(err) || strings.Contains(string(stat), ") Z ")
	}, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, take(t, done))
}

func TestWatchRerunsAfterRestart(t *testing.T) {
	watches, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	dir := t.TempDir()
	raw, err := json.Marshal(map[string]string{"command": "echo run >> runs; sleep 30", "cwd": dir, "timeout": "1s"})
	require.NoError(t, err)
	_, err = w.Tools()[1].Handler(toolContext(t), raw)
	require.NoError(t, err)
	path := filepath.Join(dir, "runs")
	require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil }, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, take(t, done))
	pending, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, pending, 1)
	cancel, done = start(t, factory())
	defer cancel()
	note := nextNote(t, inbox, 1)
	require.Contains(t, note, "again")
	require.Contains(t, note, "timed out at "+pending[0].Deadline.Local().Format("15:04:05 MST"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "run\nrun\n", string(data))
	items, err := inbox.Active(t.Context())
	require.NoError(t, err)
	require.Equal(t, "watch:"+strconv.FormatInt(pending[0].ID, 10), items[0].SourceKey)
	require.Equal(t, domain.MainSessionKey, items[0].SessionKey)
	cancel()
	require.NoError(t, take(t, done))
	pending, err = watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Empty(t, pending)
}

func TestWatchRestartWithoutTimeLeft(t *testing.T) {
	watches, inbox, factory := setup(t)
	dir := t.TempDir()
	expired := time.Date(2000, 1, 1, 16, 8, 9, 164318767, time.Local)
	for _, deadline := range []time.Time{{}, expired} {
		_, err := watches.Add(t.Context(), domain.Watch{Command: "touch started", CWD: dir, Deadline: deadline, Item: domain.InboxItem{SessionKey: domain.MainSessionKey, Lane: domain.LaneConversation}})
		require.NoError(t, err)
	}
	cancel, done := start(t, factory())
	defer cancel()
	items, err := inbox.Active(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 2)
	outcomes := items[0].Payload.Input.Text + items[1].Payload.Input.Text
	require.Contains(t, outcomes, "interrupted")
	require.Contains(t, outcomes, "timed out at 16:08:09 ")
	require.NotContains(t, outcomes, "again")
	require.NoFileExists(t, filepath.Join(dir, "started"))
	cancel()
	require.NoError(t, take(t, done))
}
