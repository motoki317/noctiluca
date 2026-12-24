package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/toolhub"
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
	hub := startHub(t)
	return watches, inbox, func() domain.Background {
		return New(watches, hub, func() {})
	}
}
func startHub(t *testing.T) domain.ToolHub {
	t.Helper()
	hub, err := toolhub.New()
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- hub.Start(context.Background()) }()
	t.Cleanup(func() {
		require.NoError(t, hub.Shutdown(context.Background()))
		require.NoError(t, take(t, done))
	})
	return hub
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
		_, err = w.Tools()[0].Handler(toolContext(t), raw)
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

func TestWatchReportsExitCodeWhileChildHoldsOutput(t *testing.T) {
	_, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	_, err := w.Tools()[0].Handler(toolContext(t), []byte(`{"command":"echo finished; sleep 30 & exit 0","cwd":"/","timeout":"1m"}`))
	require.NoError(t, err)
	note := nextNote(t, inbox, 1)
	require.Contains(t, note, "exited with code 0")
	require.Contains(t, note, "\nfinished")
	cancel()
	require.NoError(t, take(t, done))
}

func TestFailedSpawnIsDurable(t *testing.T) {
	watches, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	raw, err := json.Marshal(map[string]string{"timeout": "1m", "command": "true", "cwd": filepath.Join(t.TempDir(), "missing")})
	require.NoError(t, err)
	_, err = w.Tools()[0].Handler(toolContext(t), raw)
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
		_, err = w.Tools()[0].Handler(ctx, raw)
		return err
	}
	require.ErrorContains(t, run("echo "+hub.BearerToken), "credentials")
	command := `printf '%s %s' "$` + domain.HubURLEnv + `" "$` + domain.HubBearerEnv + `"`
	require.NoError(t, run(command))
	note := nextNote(t, inbox, 1)
	require.Regexp(t, `http://127\.0\.0\.1:\d+/mcp \[redacted\]$`, note)
	cancel()
	require.NoError(t, take(t, done))
}

func TestWatchKeepsToolAccessAfterItsCreatorCloses(t *testing.T) {
	watches, inbox, _ := setup(t)
	hub := startHub(t)
	w := New(watches, hub, func() {})
	cancel, done := start(t, w)
	defer cancel()
	creator, err := hub.OpenSession(domain.MainSessionKey)
	require.NoError(t, err)
	dir := t.TempDir()
	env, finish := filepath.Join(dir, "env"), filepath.Join(dir, "finish")
	require.NoError(t, syscall.Mkfifo(env, 0600))
	require.NoError(t, syscall.Mkfifo(finish, 0600))
	raw, err := json.Marshal(map[string]string{"timeout": "1m", "cwd": dir, "command": `printf '%s %s' "$` + domain.HubURLEnv + `" "$` + domain.HubBearerEnv + `" > env; read -r _ < finish`})
	require.NoError(t, err)
	_, err = w.Tools()[0].Handler(domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey, Hub: creator}), raw)
	require.NoError(t, err)
	hub.CloseSession(domain.MainSessionKey)
	data, err := os.ReadFile(env)
	require.NoError(t, err)
	url, token, _ := strings.Cut(string(data), " ")
	listTools := func() int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp.StatusCode
	}
	require.Equal(t, http.StatusOK, listTools())
	require.NoError(t, os.WriteFile(finish, []byte("\n"), 0600))
	require.Contains(t, nextNote(t, inbox, 1), "code 0")
	require.Equal(t, http.StatusUnauthorized, listTools())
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
		_, err = w.Tools()[0].Handler(toolContext(t), raw)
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
	_, err = w.Tools()[0].Handler(toolContext(t), raw)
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

func TestWatchInterruptedAfterRestart(t *testing.T) {
	watches, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	dir := t.TempDir()
	raw, err := json.Marshal(map[string]string{"command": "echo run >> runs; sleep 30", "cwd": dir, "timeout": "1m"})
	require.NoError(t, err)
	_, err = w.Tools()[0].Handler(toolContext(t), raw)
	require.NoError(t, err)
	path := filepath.Join(dir, "runs")
	require.Eventually(t, func() bool { data, err := os.ReadFile(path); return err == nil && string(data) == "run\n" }, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, take(t, done))
	pending, err := watches.Unfinished(t.Context())
	require.NoError(t, err)
	require.Len(t, pending, 1)
	cancel, done = start(t, factory())
	defer cancel()
	note := nextNote(t, inbox, 1)
	require.Contains(t, note, "watch 1:")
	require.Contains(t, note, "restart")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "run\n", string(data))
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

func TestWatchRestartIgnoresDeadline(t *testing.T) {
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
	require.Equal(t, 2, strings.Count(outcomes, "restart"))
	require.Contains(t, outcomes, "watch 1:")
	require.Contains(t, outcomes, "watch 2:")
	require.NoFileExists(t, filepath.Join(dir, "started"))
	cancel()
	require.NoError(t, take(t, done))
}

func TestWatchDeleteStopsGroup(t *testing.T) {
	_, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	ctx := toolContext(t)
	tools := w.Tools()
	dir := t.TempDir()
	command := "sleep 600 & echo $! > child; wait"
	raw, err := json.Marshal(map[string]string{"command": command, "cwd": dir, "timeout": "1m"})
	require.NoError(t, err)
	before := time.Now()
	id, err := tools[0].Handler(ctx, raw)
	require.NoError(t, err)
	require.JSONEq(t, `{"id":1}`, string(id))
	list, err := tools[1].Handler(ctx, nil)
	require.NoError(t, err)
	var entries []domain.Watch
	require.NoError(t, json.Unmarshal(list, &entries))
	require.Len(t, entries, 1)
	entry := entries[0]
	require.Equal(t, int64(1), entry.ID)
	require.Equal(t, command, entry.Command)
	require.Equal(t, dir, entry.CWD)
	require.WithinRange(t, entry.Deadline, before.Add(time.Minute), time.Now().Add(time.Minute))
	var pid string
	require.Eventually(t, func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "child"))
		pid = strings.TrimSpace(string(b))
		return pid != ""
	}, time.Second, time.Millisecond)
	deleted, err := tools[2].Handler(ctx, id)
	require.NoError(t, err)
	require.JSONEq(t, string(list), "["+string(deleted)+"]")
	require.Eventually(t, func() bool {
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		return os.IsNotExist(err) || strings.Contains(string(stat), ") Z ")
	}, time.Second, time.Millisecond)
	_, err = tools[2].Handler(ctx, id)
	require.ErrorIs(t, err, domain.ErrNotFound)
	list, err = tools[1].Handler(ctx, nil)
	require.NoError(t, err)
	require.JSONEq(t, `[]`, string(list))
	cancel()
	require.NoError(t, take(t, done))
	items, err := inbox.Active(ctx)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestWatchDeleteRacesExit(t *testing.T) {
	_, inbox, factory := setup(t)
	w := factory()
	cancel, done := start(t, w)
	defer cancel()
	ctx := toolContext(t)
	tools := w.Tools()
	expected := []string{}
	for i := 1; i <= 12; i++ {
		id, err := tools[0].Handler(ctx, []byte(`{"command":"true","cwd":"/","timeout":"1m"}`))
		require.NoError(t, err)
		if i == 1 {
			require.Contains(t, nextNote(t, inbox, 1), "watch 1:")
		}
		_, err = tools[2].Handler(ctx, id)
		if err != nil {
			require.ErrorIs(t, err, domain.ErrNotFound)
			expected = append(expected, fmt.Sprintf("watch:%d", i))
		} else {
			require.NotEqual(t, 1, i)
		}
	}
	cancel()
	require.NoError(t, take(t, done))
	items, err := inbox.Active(ctx)
	require.NoError(t, err)
	var keys []string
	for _, item := range items {
		keys = append(keys, item.SourceKey)
	}
	require.ElementsMatch(t, expected, keys)
}
