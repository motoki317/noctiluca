package codex

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const threadID = "01943f08-f34a-7d90-9bf3-46e2044cf5ee"

// A private socket lets the test control the order of replies, notifications and EOF.
func TestAppServerHelper(t *testing.T) {
	path := os.Getenv("NOCTILUCA_TEST_CODEX_SOCKET")
	if path == "" {
		return
	}
	require.Equal(t, []string{"app-server", "-c", "a=b c"}, os.Args[slices.Index(os.Args, "--")+1:])
	require.Equal(t, "hub", os.Getenv(domain.HubURLEnv))
	require.Equal(t, "test-bearer", os.Getenv(domain.HubBearerEnv))
	conn, err := net.Dial("unix", path)
	require.NoError(t, err)
	if os.Getenv("NOCTILUCA_TEST_CHILD") == "1" {
		cmd := exec.Command("sleep", "60")
		cmd.Stdout = os.Stdout
		require.NoError(t, cmd.Start())
		require.NoError(t, json.NewEncoder(conn).Encode(cmd.Process.Pid))
	}
	go func() { _, _ = io.Copy(conn, os.Stdin); conn.Close() }()
	_, _ = io.Copy(os.Stdout, conn)
	os.Exit(0)
}

type peer struct {
	*testing.T
	conn      net.Conn
	dec       *json.Decoder
	opened    chan error
	compacted chan struct{}
	s         domain.ModelSession
}

func launch(t *testing.T, resume string) *peer {
	t.Helper()
	dir, err := os.MkdirTemp("", "codex-")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "fake")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	require.NoError(t, err)
	defer ln.Close()
	require.NoError(t, ln.SetDeadline(time.Now().Add(5*time.Second)))
	t.Setenv("NOCTILUCA_TEST_CODEX_SOCKET", path)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	bin, err := os.Executable()
	require.NoError(t, err)
	a := New([]string{bin, "-test.run=^TestAppServerHelper$", "--", "app-server", "-c", "a=b c"}, true)
	p := &peer{T: t, opened: make(chan error, 1), compacted: make(chan struct{}, 2)}
	go func() {
		var err error
		p.s, err = a.Open(t.Context(), domain.ModelSessionConfig{
			Workdir: dir, SystemPrompt: "new instructions", ResumeToken: resume,
			ToolHub:          domain.MCPEndpoint{URL: "hub", BearerToken: "test-bearer"},
			OnCompactionDone: func() { p.compacted <- struct{}{} },
		})
		p.opened <- err
	}()
	p.conn, err = ln.Accept()
	require.NoError(t, err)
	p.dec = json.NewDecoder(p.conn)
	t.Cleanup(func() { p.conn.Close() })
	require.NoError(t, p.conn.SetDeadline(time.Now().Add(5*time.Second)))
	return p
}

func (p *peer) recv(method string) frame {
	p.Helper()
	var f frame
	require.NoError(p.T, p.dec.Decode(&f))
	require.Equal(p.T, method, f.Method)
	return f
}

func (p *peer) send(msg object) {
	p.Helper()
	require.NoError(p.T, json.NewEncoder(p.conn).Encode(msg))
}

func (p *peer) reply(f frame, result object) {
	p.Helper()
	p.send(object{"id": f.ID, "result": result})
}

func (p *peer) fail(f frame, message string) {
	p.Helper()
	p.send(object{"id": f.ID, "error": object{"code": -32600, "message": message}})
}

func (p *peer) init() {
	p.Helper()
	p.reply(p.recv("initialize"), object{})
	p.recv("initialized")
}

func (p *peer) open() {
	p.Helper()
	p.init()
	f := p.recv("thread/start")
	var params object
	require.NoError(p.T, json.Unmarshal(f.Params, &params))
	require.Len(p.T, params, 2)
	require.Contains(p.T, params["developerInstructions"], "new instructions")
	require.Contains(p.T, params, "cwd")
	p.reply(f, object{"thread": object{"id": threadID}})
	p.ready()
}

func (p *peer) ready() {
	p.Helper()
	select {
	case err := <-p.opened:
		require.NoError(p.T, err)
	case <-time.After(5 * time.Second):
		p.Fatal("Open timed out")
	}
	p.Cleanup(func() { p.conn.Close(); require.NoError(p.T, p.s.Close()) })
}

func (p *peer) event(kind domain.ModelEventKind) domain.ModelEvent {
	p.Helper()
	select {
	case e := <-p.s.Events():
		require.Equal(p.T, kind, e.Kind, "%v", e.Err)
		return e
	case <-time.After(5 * time.Second):
		p.Fatalf("no %s", kind)
		return domain.ModelEvent{}
	}
}

func (p *peer) note(method string, params object) {
	p.Helper()
	params["threadId"] = threadID
	p.send(object{"method": method, "params": params})
}

func (p *peer) item(phase, id string, item object) {
	p.Helper()
	p.note("item/"+phase, object{"turnId": id, "item": item})
}

func (p *peer) start(id string) {
	p.Helper()
	f := p.recv("turn/start")
	require.Contains(p.T, string(f.Params), `"cyberAccessProgram":"daybreakBlue"`)
	turn := object{"id": id}
	p.reply(f, object{"turn": turn})
	p.note("turn/started", object{"turn": turn})
	p.event(domain.ModelEventTurnStarted)
}

func (p *peer) finish(id string) {
	p.Helper()
	p.note("turn/completed", object{"turn": object{"id": id, "status": "completed"}})
}

func (p *peer) input(id int64) {
	p.Helper()
	require.NoError(p.T, p.s.Send(p.Context(), domain.UserInput{ID: id, Text: "hello"}))
}

func (p *peer) take(id string, input int64) {
	p.Helper()
	p.item("started", id, object{"type": "userMessage"})
	require.Equal(p.T, input, p.event(domain.ModelEventInputStarted).InputID)
}

func TestResume(t *testing.T) {
	for _, mode := range []string{"changed", "missing", "failed"} {
		t.Run(mode, func(t *testing.T) {
			p := launch(t, threadID+":old")
			p.init()
			p.reply(p.recv("config/read"), object{"config": object{
				"model": "m", "model_reasoning_effort": "low", "approval_policy": "never", "sandbox_mode": "read-only",
				"daybreak": false, "plugins": object{}}})
			f := p.recv("thread/resume")
			var params object
			require.NoError(t, json.Unmarshal(f.Params, &params))
			require.Equal(t, threadID, params["threadId"])
			require.Equal(t, object{"model": "m", "model_reasoning_effort": "low", "approval_policy": "never", "sandbox_mode": "read-only"}, params["config"])
			switch mode {
			case "changed":
				p.reply(f, object{"thread": object{"id": threadID}})
				inject := p.recv("thread/inject_items")
				require.Contains(t, string(inject.Params), "new instructions")
				p.reply(inject, object{})
			case "missing":
				p.fail(f, "no rollout found for thread id "+threadID)
				f = p.recv("thread/start")
				require.NotContains(t, string(f.Params), threadID)
				p.reply(f, object{"thread": object{"id": "fresh"}})
			case "failed":
				p.fail(f, "unreadable private data")
				require.EqualError(t, <-p.opened, "resume codex thread: codex RPC error -32600")
				return
			}
			p.ready()
			require.NotEqual(t, threadID+":old", p.s.ResumeToken())
		})
	}
}

func TestApprovals(t *testing.T) {
	p := launch(t, "")
	p.open()
	for _, method := range []string{"item/commandExecution/requestApproval", "item/fileChange/requestApproval", "item/permissions/requestApproval", "item/tool/requestUserInput"} {
		p.send(object{"method": method, "params": object{"permissions": object{"network": object{"enabled": true}}}, "id": "server"})
		f := p.recv("")
		require.JSONEq(t, `"server"`, string(f.ID))
		switch method {
		case "item/tool/requestUserInput":
			require.Equal(t, -32601, f.Error.Code)
		case "item/permissions/requestApproval":
			require.JSONEq(t, `{"permissions":{"network":{"enabled":true}},"scope":"turn"}`, string(f.Result))
		default:
			require.JSONEq(t, `{"decision":"accept"}`, string(f.Result))
		}
	}
}

func TestSteerAndClose(t *testing.T) {
	p := launch(t, "")
	p.open()
	p.input(1)
	p.start("one")
	p.take("one", 1)
	p.input(2)
	f := p.recv("turn/steer")
	require.Contains(t, string(f.Params), `"expectedTurnId":"one"`)
	p.reply(f, object{"turnId": "one"})
	p.item("started", "one", object{"type": "commandExecution", "id": "shell"})
	p.event(domain.ModelEventToolCall)
	done := make(chan error, 1)
	go func() { done <- p.s.Close() }()
	f = p.recv("turn/interrupt")
	p.item("started", "one", object{"type": "userMessage"})
	p.reply(f, object{})
	require.NoError(t, <-done)
	require.Equal(t, int64(2), p.event(domain.ModelEventInputStarted).InputID)
	_, ok := <-p.s.Events()
	require.False(t, ok)
}

func TestSteerRacesTurnEnd(t *testing.T) {
	p := launch(t, "")
	p.open()
	p.input(1)
	p.input(2)
	p.start("one")
	p.take("one", 1)
	f := p.recv("turn/steer")
	p.finish("one")
	p.fail(f, "no active turn")
	p.event(domain.ModelEventTurnFinished)
	p.start("two")
	p.take("two", 2)
	p.finish("two")
	p.event(domain.ModelEventTurnFinished)
	require.True(t, p.s.Idle())
}

func TestBackgroundReportsDuringCompaction(t *testing.T) {
	p := launch(t, "")
	p.open()
	p.input(1)
	p.start("one")
	p.take("one", 1)
	p.note("thread/tokenUsage/updated", object{"tokenUsage": object{"last": object{"totalTokens": 123}}})
	p.send(object{"method": "thread/tokenUsage/updated", "params": object{"threadId": "other", "tokenUsage": object{"last": object{"totalTokens": 900}}}})
	p.item("completed", "one", object{"type": "subAgentActivity", "kind": "started", "agentThreadId": "child"})
	p.item("started", "one", object{"type": "commandExecution", "id": "shell"})
	p.event(domain.ModelEventToolCall)
	require.Equal(t, 123, p.s.ContextTokens())
	require.True(t, p.s.BackgroundRunning())
	p.s.Compact()
	require.Zero(t, p.s.ContextTokens())
	p.finish("one")
	p.event(domain.ModelEventTurnFinished)
	p.reply(p.recv("thread/compact/start"), object{})
	p.note("turn/started", object{"turn": object{"id": "compact"}})
	p.item("started", "compact", object{"type": "fileChange", "id": "internal"})
	p.item("completed", "one", object{"type": "subAgentActivity", "kind": "completed", "agentThreadId": "child"})
	p.event(domain.ModelEventBackgroundDone)
	require.True(t, p.s.BackgroundRunning())
	p.item("completed", "one", object{"type": "commandExecution", "id": "shell", "status": "failed", "aggregatedOutput": "failed output test-bearer"})
	e := p.event(domain.ModelEventBackgroundDone)
	require.EqualError(t, e.Err, "failed output [redacted]")
	require.False(t, p.s.BackgroundRunning())
	require.False(t, p.s.Idle())
	p.input(2)
	p.note("thread/tokenUsage/updated", object{"tokenUsage": object{"last": object{"totalTokens": 42}}})
	p.finish("compact")
	p.start("wake")
	require.Len(t, p.compacted, 1)
	require.Equal(t, 42, p.s.ContextTokens())
	p.item("started", "wake", object{"type": "userMessage"})
	f := p.recv("turn/steer")
	require.Contains(t, string(f.Params), "failed output")
	p.item("started", "wake", object{"type": "userMessage"})
	p.recv("turn/steer")
	p.take("wake", 2)
	p.finish("wake")
	p.event(domain.ModelEventTurnFinished)
	require.True(t, p.s.Idle())
}

func TestFailureCauses(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	p := launch(t, "")
	p.open()
	p.s.Compact()
	p.fail(p.recv("thread/compact/start"), "private test-bearer")
	p.input(1)
	p.fail(p.recv("turn/start"), "private test-bearer")
	e := p.event(domain.ModelEventInputRefused)
	require.Equal(t, int64(1), e.InputID)
	require.EqualError(t, e.Err, "codex RPC error -32600")
	for _, tc := range []struct {
		info any
		want string
	}{
		{"usageLimitExceeded", ": usageLimitExceeded"},
		{object{"httpConnectionFailed": object{"httpStatusCode": 403}}, ": httpConnectionFailed HTTP 403"},
		{"private body", ""},
	} {
		p.input(2)
		p.start("fail")
		p.take("fail", 2)
		failure := object{"message": "server private test-bearer", "codexErrorInfo": tc.info}
		p.note("error", object{"error": failure})
		p.note("turn/completed", object{"turn": object{"id": "fail", "status": "failed", "error": failure}})
		require.EqualError(t, p.event(domain.ModelEventError).Err, "codex turn failed"+tc.want)
		p.event(domain.ModelEventTurnFinished)
	}
	require.Contains(t, logs.String(), "server private [redacted]")
	require.NotContains(t, logs.String(), "test-bearer")
}

func TestServerExit(t *testing.T) {
	t.Setenv("NOCTILUCA_TEST_CHILD", "1")
	p := launch(t, "")
	var pid int
	require.NoError(t, p.dec.Decode(&pid))
	p.open()
	p.input(1)
	p.input(2)
	p.recv("turn/start")
	p.conn.Close()
	for _, id := range []int64{1, 2} {
		e := p.event(domain.ModelEventInputRefused)
		require.Equal(t, id, e.InputID)
		require.Error(t, e.Err)
	}
	p.event(domain.ModelEventError)
	require.NoError(t, p.s.Close())
	require.Eventually(t, func() bool {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return true
		}
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		return err == nil && strings.Contains(string(data), ") Z ")
	}, time.Second, time.Millisecond)
}

func TestFailedWorkerWakesParent(t *testing.T) {
	p := launch(t, "")
	p.open()
	p.input(1)
	p.start("one")
	p.take("one", 1)
	p.item("completed", "one", object{"type": "subAgentActivity", "kind": "started", "agentThreadId": "worker"})
	p.finish("one")
	p.event(domain.ModelEventTurnFinished)
	require.True(t, p.s.BackgroundRunning())
	p.send(object{"method": "turn/completed", "params": object{"threadId": "worker", "turn": object{"status": "failed"}}})
	p.event(domain.ModelEventBackgroundDone)
	require.False(t, p.s.BackgroundRunning())
	p.start("report")
	p.item("started", "report", object{"type": "userMessage"})
	p.finish("report")
	p.event(domain.ModelEventTurnFinished)
}
