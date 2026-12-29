package agy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/stretchr/testify/require"
)

const saved = "d87a2977-c478-45ef-a6af-44aabe90ba4a"
const token = "dummy-session-credential"

type invocation struct {
	Args   []string
	Dir    string
	Keys   []string
	Child  int
	HasHub bool
}

// The re-executed binary speaks ACP on stdio. A private socket lets each test drive its replies.
func TestACPHelper(t *testing.T) {
	path := os.Getenv("NOCTILUCA_ACP_SOCKET")
	if path == "" {
		return
	}
	conn, err := net.Dial("unix", path)
	require.NoError(t, err)
	dir, _ := os.Getwd()
	h := invocation{Args: os.Args[slices.Index(os.Args, "--")+1:], Dir: dir}
	h.HasHub = os.Getenv(domain.HubURLEnv) == "http://hub.invalid/mcp" && os.Getenv(domain.HubBearerEnv) == token
	for _, key := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS"} {
		if _, ok := os.LookupEnv(key); ok {
			h.Keys = append(h.Keys, key)
		}
	}
	orphan := os.Getenv("NOCTILUCA_ORPHAN")
	if os.Getenv("NOCTILUCA_STUBBORN_AGENT") == "1" || orphan != "" {
		signal.Ignore(syscall.SIGTERM)
		cmd := exec.Command("sleep", "60")
		cmd.Stdout = os.Stdout
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: orphan == "setsid"}
		require.NoError(t, cmd.Start())
		h.Child = cmd.Process.Pid
	}
	require.NoError(t, json.NewEncoder(conn).Encode(h))
	go func() { _, _ = io.Copy(conn, os.Stdin) }()
	_, _ = io.Copy(os.Stdout, conn)
	os.Exit(0)
}

type peer struct {
	*testing.T
	conn       net.Conn
	dec        *json.Decoder
	cmd        []string
	config     domain.ModelSessionConfig
	invocation invocation
	opened     chan openResult
	session    domain.ModelSession
}

type openResult struct {
	s   domain.ModelSession
	err error
}

func launch(t *testing.T, resume, model string, done func()) *peer {
	t.Helper()
	dir, err := os.MkdirTemp("", "acp-")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	dir, err = filepath.Abs(dir)
	require.NoError(t, err)
	path := filepath.Join(dir, "agent")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	require.NoError(t, err)
	defer ln.Close()
	require.NoError(t, ln.SetDeadline(time.Now().Add(5*time.Second)))
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("NOCTILUCA_ACP_SOCKET", path)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	bin, err := os.Executable()
	require.NoError(t, err)
	p := &peer{T: t,
		cmd: []string{bin, "-test.run=^TestACPHelper$", "--", "acp", "--custom", "a dir's name"}, opened: make(chan openResult, 1),
		config: domain.ModelSessionConfig{Workdir: dir, SystemPrompt: "session instructions", ResumeToken: resume,
			ToolHub: domain.MCPEndpoint{URL: "http://hub.invalid/mcp", BearerToken: token}, OnCompactionDone: done},
	}
	a := New(p.cmd, model)
	require.True(t, a.CanCompact())
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { s, e := a.Open(ctx, p.config); p.opened <- openResult{s, e} }()
	conn, err := ln.Accept()
	require.NoError(t, err)
	p.conn = conn
	p.dec = json.NewDecoder(conn)
	p.read(&p.invocation)
	t.Cleanup(func() {
		conn.Close()
		if p.session != nil {
			require.NoError(t, p.session.Close())
		}
	})
	return p
}

func (p *peer) read(v any) {
	p.Helper()
	require.NoError(p.T, p.conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	require.NoError(p.T, p.dec.Decode(v))
}

func (p *peer) recv(method string) frame {
	p.Helper()
	var f frame
	p.read(&f)
	require.Equal(p.T, "2.0", f.JSONRPC)
	require.Equal(p.T, method, f.Method)
	return f
}

func (p *peer) send(msg object) {
	p.Helper()
	msg["jsonrpc"] = "2.0"
	require.NoError(p.T, json.NewEncoder(p.conn).Encode(msg))
}

func (p *peer) ok(f frame, result object) { p.Helper(); p.send(object{"id": f.ID, "result": result}) }

func (p *peer) fail(f frame, code int, text string) {
	p.Helper()
	p.send(object{"id": f.ID, "error": object{"code": code, "message": text}})
}

const initializeAgy1525 = `{"jsonrpc":"2.0","result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"load_session":true,"promptCapabilities":{"image":true,"audio":false,"embeddedContext":true},"sessionCapabilities":{"resume":{},"close":{},"load":{},"list":{},"additionalDirectories":{},"fork":{}},"session_capabilities":{"resume":{},"close":{},"load":{},"list":{},"additionalDirectories":{},"fork":{}},"mcpCapabilities":{"http":true},"mcp_capabilities":{"http":true},"auth":{"logout":{}},"_meta":{"antigravity":{"tier":true,"systemPrompt":{"append":true},"autoReview":true}}},"agentInfo":{"name":"Antigravity ACP Server","version":"1.5.25"},"authMethods":[{"id":"oauth-personal","name":"Log in with Google","description":"Log in with your Google account"},{"id":"oauth-business","name":"Log in with Gemini Enterprise","description":"Log in with your Gemini Enterprise account"},{"id":"gemini-api-key","name":"Gemini API key","description":"Use an API key with Gemini Developer API"},{"id":"agent-platform","name":"Gemini Enterprise Agent Platform","description":"Use Gemini Enterprise Agent Platform (formerly Vertex AI) with Application Default Credentials"}]},"id":1}`

func initResponse(t *testing.T) object {
	t.Helper()
	var response struct{ Result object }
	require.NoError(t, json.Unmarshal([]byte(initializeAgy1525), &response))
	return response.Result
}

func (p *peer) init() {
	p.Helper()
	f := p.recv("initialize")
	require.JSONEq(p.T, `{"protocolVersion":1,"clientCapabilities":{}}`, string(f.Params))
	p.ok(f, initResponse(p.T))
}

func (p *peer) result() openResult {
	p.Helper()
	select {
	case r := <-p.opened:
		p.session = r.s
		return r
	case <-time.After(5 * time.Second):
		p.Fatal("Open did not return")
		return openResult{}
	}
}

func (p *peer) open() {
	p.Helper()
	p.init()
	p.ok(p.recv("session/new"), object{"sessionId": saved})
	require.NoError(p.T, p.result().err)
}

func (p *peer) input(id int64) {
	p.Helper()
	require.NoError(p.T, p.session.Send(p.Context(), domain.UserInput{ID: id, Text: fmt.Sprint(id)}))
}

func (p *peer) prompt(text string) frame {
	p.Helper()
	f := p.recv("session/prompt")
	var params struct {
		SessionID string
		Prompt    []struct{ Text, Type string }
	}
	require.NoError(p.T, json.Unmarshal(f.Params, &params))
	require.Equal(p.T, saved, params.SessionID)
	require.Len(p.T, params.Prompt, 1)
	require.Equal(p.T, "text", params.Prompt[0].Type)
	require.Equal(p.T, text, params.Prompt[0].Text)
	return f
}

func (p *peer) end(f frame) { p.Helper(); p.ok(f, object{"stopReason": "end_turn"}) }

func (p *peer) update(kind string, u object) {
	p.Helper()
	if u == nil {
		u = object{}
	}
	u["sessionUpdate"] = kind
	p.send(object{"method": "session/update", "params": object{"sessionId": saved, "update": u}})
}

func (p *peer) event(k domain.ModelEventKind, id int64) domain.ModelEvent {
	p.Helper()
	select {
	case e, ok := <-p.session.Events():
		require.True(p.T, ok)
		require.Equal(p.T, k, e.Kind)
		require.Equal(p.T, id, e.InputID)
		return e
	case <-time.After(3 * time.Second):
		p.Fatalf("no %s event for %d", k, id)
		return domain.ModelEvent{}
	}
}

func (p *peer) barrier() {
	p.Helper()
	p.send(object{"method": "unsupported/request", "id": "barrier"})
	f := p.recv("")
	require.Equal(p.T, `"barrier"`, string(f.ID))
	require.NotNil(p.T, f.Error)
	require.Equal(p.T, -32601, f.Error.Code)
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := slog.Default()
	var b bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &b
}

func TestOpen(t *testing.T) {
	for _, mode := range []string{"new", "invalid", "resume", "load", "missing", "load error"} {
		t.Run(mode, func(t *testing.T) {
			logs := captureLog(t)
			for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS"} {
				t.Setenv(k, "test")
			}
			resume := saved
			switch mode {
			case "new":
				t.Chdir(t.TempDir())
				t.Setenv("TMPDIR", ".")
				resume = ""
			case "invalid":
				resume = "not a uuid"
			}
			p := launch(t, resume, "custom-model", nil)
			require.True(t, p.invocation.HasHub)
			require.Len(t, p.invocation.Args, 6)
			workerDir := p.invocation.Args[5]
			require.True(t, filepath.IsAbs(workerDir), "--add-dir must resolve from the child workdir")
			require.Equal(t, []string{"acp", "--custom", "a dir's name", "--process-per-session", "--add-dir"}, p.invocation.Args[:5])
			require.Equal(t, []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS"}, p.invocation.Keys)
			require.Equal(t, p.config.Workdir, p.invocation.Dir)
			p.init()
			check := func(method string) frame {
				t.Helper()
				f := p.recv(method)
				var params object
				require.NoError(t, json.Unmarshal(f.Params, &params))
				expected := object{"cwd": p.config.Workdir, "_meta": object{"antigravity": object{"systemPrompt": object{"append": "session instructions\n\n" + harnessNotes}}}}
				if method != "session/new" {
					expected["sessionId"] = saved
				}
				want, _ := json.Marshal(expected)
				got, _ := json.Marshal(params)
				require.True(t, bytes.Equal(want, got), "session parameters differ")
				return f
			}
			if resume == saved {
				f := check("session/resume")
				if mode == "resume" {
					p.ok(f, object{})
				} else {
					p.fail(f, -32603, "read failed")
					f = check("session/load")
					switch mode {
					case "load":
						p.ok(f, object{})
					case "missing":
						p.fail(f, -32002, "missing")
					case "load error":
						p.fail(f, -32603, "storage unavailable")
						r := p.result()
						require.EqualError(t, r.err, "resume session: ACP -32603; load session: ACP -32603")
						require.Contains(t, logs.String(), "storage unavailable")
						require.Nil(t, r.s)
						require.DirExists(t, workerDir)
						return
					}
				}
			}
			id := saved
			if mode == "new" || mode == "invalid" || mode == "missing" {
				id = "6d446b7d-1938-4dc3-8a87-ab13d219889f"
				p.ok(check("session/new"), object{"sessionId": id, "_meta": object{"antigravity": object{"tier": object{"name": "starter"}}}})
			}
			f := p.recv("session/set_model")
			require.JSONEq(t, fmt.Sprintf(`{"sessionId":%q,"modelId":"custom-model"}`, id), string(f.Params))
			p.ok(f, object{})
			r := p.result()
			require.NoError(t, r.err)
			require.Equal(t, id, r.s.ResumeToken())
			if id != saved {
				require.Contains(t, logs.String(), "tier=starter")
			}
			if mode == "missing" {
				require.Contains(t, logs.String(), "WARN")
			}
			require.NotContains(t, logs.String(), token)
			info, err := os.Stat(workerDir)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0700), info.Mode().Perm())
			worker, err := os.ReadFile(filepath.Join(workerDir, ".agents", "agents", "worker.md"))
			require.NoError(t, err)
			require.Equal(t, workerFile, worker)
			require.Contains(t, string(worker), "\nname: worker\n")
			require.Contains(t, string(worker), "\nsubagent: true\n")
			require.Contains(t, string(worker), "\ntools: [read_file, run_command, manage_task, search_web]\n")
			require.NotContains(t, string(worker), "commandExecutionPolicy:")
		})
	}
}

func TestInitialize(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(object)
		msg    string
	}{
		{"protocol", func(r object) { r["protocolVersion"] = 2 }, "protocol version"},
		{"resume", func(r object) { delete(r["agentCapabilities"].(object), "sessionCapabilities") }, "resume"},
		{"append", func(r object) {
			caps := r["agentCapabilities"].(object)
			r["_meta"] = caps["_meta"]
			delete(caps, "_meta")
		}, "systemPrompt.append"},
		{"old", func(r object) {
			delete(r["agentCapabilities"].(object), "_meta")
			r["agentInfo"].(object)["version"] = "1.5.24"
		}, "1.5.25"},
		{"invalid", func(r object) { r["agentInfo"].(object)["version"] = "latest" }, "invalid"},
		{"patch", func(r object) { r["agentInfo"].(object)["version"] = "1.5.26" }, ""},
		{"new minor", func(r object) { r["agentInfo"].(object)["version"] = "1.6.0" }, ""},
		{"new major", func(r object) { r["agentInfo"].(object)["version"] = "2.0.0" }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLog(t)
			p := launch(t, "", "", nil)
			r := initResponse(t)
			tc.change(r)
			p.ok(p.recv("initialize"), r)
			if tc.msg != "" {
				err := p.result().err
				require.ErrorContains(t, err, tc.msg)
				if tc.name == "invalid" || tc.name == "old" {
					require.ErrorContains(t, err, r["agentInfo"].(object)["version"].(string))
					require.ErrorContains(t, err, "agy update")
				}
				return
			}
			p.ok(p.recv("session/new"), object{"sessionId": saved})
			require.NoError(t, p.result().err)
			require.Equal(t, tc.name != "patch", strings.Contains(logs.String(), "WARN"))
		})
	}
}

func TestEarlyExitAndLogin(t *testing.T) {
	for _, mode := range []string{"exit", "open", "prompt"} {
		t.Run(mode, func(t *testing.T) {
			logs := captureLog(t)
			p := launch(t, "", "", nil)
			var err error
			switch mode {
			case "exit":
				p.recv("initialize")
				p.conn.Close()
				err = p.result().err
				require.ErrorContains(t, err, "agy acp")
				require.ErrorContains(t, err, p.cmd[0])
				return
			case "open":
				p.init()
				p.fail(p.recv("session/new"), -32000, "Authentication required: "+token)
				err = p.result().err
			case "prompt":
				p.open()
				p.input(1)
				p.fail(p.prompt("1"), -32000, "Authentication required: "+token)
				err = p.event(domain.ModelEventInputRefused, 1).Err
				p.barrier()
				require.Empty(t, p.session.Events())
			}
			_, remedy, found := strings.Cut(err.Error(), "log in with ")
			require.True(t, found)
			output, shellErr := exec.Command("sh", "-c", `printf '%s\n' `+remedy).Output()
			require.NoError(t, shellErr)
			require.Equal(t, append(slices.Clone(p.cmd), "--login"), strings.Split(strings.TrimSuffix(string(output), "\n"), "\n"))
			require.ErrorContains(t, err, "ACP -32000; log in with ")
			require.NotContains(t, err.Error(), "Authentication required")
			require.Contains(t, logs.String(), "Authentication required: [redacted]")
			require.NotContains(t, logs.String(), token)
			require.NotContains(t, err.Error(), token)
		})
	}
}

func TestHandover(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprint("reject=", reject), func(t *testing.T) {
			p := launch(t, "", "", nil)
			p.open()
			p.input(1)
			a := p.prompt("1")
			p.update("agent_thought_chunk", object{"content": object{"type": "text", "text": "private thought"}})
			p.event(domain.ModelEventTurnStarted, 0)
			p.event(domain.ModelEventInputStarted, 1)
			p.input(2)
			b := p.prompt("2")
			p.input(3)
			p.update("tool_call", object{"toolCallId": "still A"})
			p.event(domain.ModelEventToolCall, 0)
			p.end(a)
			for _, kind := range []string{"config_option_update", "available_commands_update", "session_info_update", "usage_update"} {
				p.update(kind, nil)
			}
			p.barrier()
			require.False(t, p.session.Idle())
			if reject {
				p.fail(b, -32603, "quota exhausted: "+token)
				require.EqualError(t, p.event(domain.ModelEventInputRefused, 2).Err, "ACP -32603")
				p.event(domain.ModelEventTurnFinished, 0)
			} else {
				p.update("agent_thought_chunk", object{"content": object{"type": "text", "text": "private thought"}})
				p.event(domain.ModelEventInputStarted, 2)
			}
			c := p.prompt("3")
			if !reject {
				p.end(b)
			}
			p.end(c)
			if reject {
				p.event(domain.ModelEventTurnStarted, 0)
			}
			p.event(domain.ModelEventInputStarted, 3)
			p.event(domain.ModelEventTurnFinished, 0)
			require.True(t, p.session.Idle())
		})
	}
}

func TestPermissionAttachmentsAndTools(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	p.send(object{"id": 9, "method": "session/request_permission", "params": object{"options": []object{
		{"kind": "reject_once", "optionId": "no"}, {"kind": "allow_once", "optionId": "yes"}, {"kind": "allow_always", "optionId": "always"},
	}}})
	f := p.recv("")
	require.Equal(t, "9", string(f.ID))
	require.JSONEq(t, `{"outcome":{"outcome":"selected","optionId":"yes"}}`, string(f.Result))
	in := domain.UserInput{ID: 1, Text: "look", Attachments: []domain.Attachment{{Ref: "file-ref"}}}
	require.NoError(t, p.session.Send(t.Context(), in))
	want, err := domain.AppendAttachmentReferences(in.Text, in.Attachments)
	require.NoError(t, err)
	a := p.prompt(want)
	p.update("tool_call", object{"toolCallId": "tool", "name": "read", "rawInput": object{"q": "test"}, "status": "pending"})
	p.event(domain.ModelEventTurnStarted, 0)
	p.event(domain.ModelEventInputStarted, 1)
	call := p.event(domain.ModelEventToolCall, 0).ToolCall
	require.Equal(t, "read", call.Name)
	require.JSONEq(t, `{"q":"test"}`, string(call.Input))
	for _, status := range []string{"in_progress", "completed", "completed"} {
		p.update("tool_call_update", object{"toolCallId": "tool", "status": status, "rawOutput": status})
	}
	r := p.event(domain.ModelEventToolResult, 0)
	require.NoError(t, r.Err)
	require.Equal(t, call.ID, r.ToolCall.ID)
	require.JSONEq(t, `"completed"`, r.Text)
	p.update("tool_call_update", object{"toolCallId": "other", "status": "failed"})
	p.event(domain.ModelEventToolCall, 0)
	require.Error(t, p.event(domain.ModelEventToolResult, 0).Err)
	p.ok(a, object{"stopReason": "cancelled"})
	require.ErrorContains(t, p.event(domain.ModelEventError, 0).Err, "cancelled")
	p.event(domain.ModelEventTurnFinished, 0)
	p.update("agent_message_chunk", object{"content": object{"type": "text", "text": "daemon"}})
	p.barrier()
	require.Empty(t, p.session.Events())
	require.True(t, p.session.Idle())
}

func TestCompact(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("fail=", fail), func(t *testing.T) {
			logs := captureLog(t)
			done := make(chan struct{}, 2)
			p := launch(t, "", "", func() { done <- struct{}{} })
			p.open()
			p.input(1)
			a := p.prompt("1")
			p.update("usage_update", object{"used": 99})
			p.update("agent_thought_chunk", object{"content": object{"type": "text", "text": "private thought"}})
			p.event(domain.ModelEventTurnStarted, 0)
			p.event(domain.ModelEventInputStarted, 1)
			require.Equal(t, 99, p.session.ContextTokens())
			p.session.Compact()
			p.session.Compact()
			require.Zero(t, p.session.ContextTokens())
			p.input(2)
			b := p.prompt("2")
			p.input(3)
			p.end(a)
			p.update("usage_update", object{"used": 100})
			p.barrier()
			require.Zero(t, p.session.ContextTokens())
			p.end(b)
			p.event(domain.ModelEventInputStarted, 2)
			p.event(domain.ModelEventTurnFinished, 0)
			compact := p.prompt("/compact")
			p.input(4)
			p.update("usage_update", object{"used": 120})
			p.update("agent_message_chunk", object{"content": object{"type": "text", "text": "summary"}})
			p.barrier()
			require.Zero(t, p.session.ContextTokens())
			require.False(t, p.session.Idle())
			if fail {
				p.fail(compact, -1, "compact failed")
			} else {
				p.end(compact)
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("no compaction callback")
			}
			require.Equal(t, fail, strings.Contains(logs.String(), "compact failed"))
			require.Zero(t, p.session.ContextTokens())
			p.end(p.prompt("3"))
			p.event(domain.ModelEventTurnStarted, 0)
			p.event(domain.ModelEventInputStarted, 3)
			p.event(domain.ModelEventTurnFinished, 0)
			f := p.prompt("4")
			p.update("usage_update", object{"used": 20})
			p.end(f)
			p.event(domain.ModelEventTurnStarted, 0)
			p.event(domain.ModelEventInputStarted, 4)
			p.event(domain.ModelEventTurnFinished, 0)
			require.Equal(t, 20, p.session.ContextTokens())
			require.True(t, p.session.Idle())
			require.Empty(t, done)
		})
	}
}

func TestUnexpectedExit(t *testing.T) {
	for _, mode := range []string{"tool", "unstarted", "compact"} {
		t.Run(mode, func(t *testing.T) {
			p := launch(t, "", "", nil)
			p.open()
			switch mode {
			case "tool":
				p.input(7)
				p.prompt("7")
				p.update("tool_call", object{"toolCallId": "running"})
				p.event(domain.ModelEventTurnStarted, 0)
				p.event(domain.ModelEventInputStarted, 7)
				p.event(domain.ModelEventToolCall, 0)
			case "unstarted":
				p.input(1)
				p.prompt("1")
				p.input(2)
				p.barrier()
			case "compact":
				p.session.Compact()
				p.prompt("/compact")
				require.False(t, p.session.Idle())
				p.input(1)
			}
			p.conn.Close()
			switch mode {
			case "unstarted":
				require.Error(t, p.event(domain.ModelEventInputRefused, 1).Err)
				require.Error(t, p.event(domain.ModelEventInputRefused, 2).Err)
			case "compact":
				require.Error(t, p.event(domain.ModelEventInputRefused, 1).Err)
			}
			require.ErrorContains(t, p.event(domain.ModelEventError, 0).Err, "EOF")
			_, ok := <-p.session.Events()
			require.False(t, ok)
			require.Error(t, p.session.Send(t.Context(), domain.UserInput{}))
		})
	}
}

func TestClose(t *testing.T) {
	t.Setenv("NOCTILUCA_STUBBORN_AGENT", "1")
	p := launch(t, "", "", nil)
	p.open()
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- p.session.Close() }()
	f := p.recv("session/close")
	require.JSONEq(t, fmt.Sprintf(`{"sessionId":%q}`, saved), string(f.Params))
	p.ok(f, object{})
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3500 * time.Millisecond):
		t.Fatal("Close exceeded shutdown budget")
	}
	require.Less(t, time.Since(start), 3500*time.Millisecond)
	require.DirExists(t, p.invocation.Args[len(p.invocation.Args)-1])
	require.Positive(t, p.invocation.Child)
	require.Eventually(t, func() bool {
		return childExited(p.invocation.Child)
	}, time.Second, 10*time.Millisecond)
}

func TestOrphanHoldsStdout(t *testing.T) {
	for _, mode := range []string{"group", "setsid"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("NOCTILUCA_ORPHAN", mode)
			p := launch(t, "", "", nil)
			pid := p.invocation.Child
			require.Positive(t, pid)
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			p.open()
			p.input(1)
			p.prompt("1")
			p.input(2)
			p.barrier()
			p.conn.Close()
			for _, id := range []int64{1, 2} {
				require.Error(t, p.event(domain.ModelEventInputRefused, id).Err)
			}
			require.Error(t, p.event(domain.ModelEventError, 0).Err)
			_, ok := <-p.session.Events()
			require.False(t, ok)
			require.True(t, p.session.Idle())
			if mode == "group" {
				require.Eventually(t, func() bool { return childExited(pid) }, time.Second, 10*time.Millisecond)
			}
		})
	}
}
func childExited(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return errors.Is(err, os.ErrNotExist) || (err == nil && strings.Contains(string(data), ") Z "))
}
func TestOversizedFrame(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	_, _ = io.WriteString(p.conn, strings.Repeat("x", 16<<20))
	require.ErrorContains(t, p.event(domain.ModelEventError, 0).Err, "agy sent an ACP frame over 16 MiB")
}
func TestCloseWithoutAnswer(t *testing.T) {
	t.Setenv("NOCTILUCA_STUBBORN_AGENT", "1")
	p := launch(t, "", "", nil)
	p.open()
	done := make(chan error, 1)
	go func() { done <- p.session.Close() }()
	p.recv("session/close")
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3500 * time.Millisecond):
		t.Fatal("Close waited for unanswered request")
	}
}
func TestReusedToolID(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	for _, id := range []int64{1, 2} {
		p.input(id)
		f := p.prompt(fmt.Sprint(id))
		p.update("tool_call", object{"toolCallId": "reused"})
		p.event(domain.ModelEventTurnStarted, 0)
		p.event(domain.ModelEventInputStarted, id)
		p.end(f)
		p.event(domain.ModelEventToolCall, 0)
		p.event(domain.ModelEventTurnFinished, 0)
	}
}

func TestUsageDuringOpen(t *testing.T) {
	p := launch(t, saved, "custom-model", nil)
	p.init()
	f := p.recv("session/resume")
	p.update("usage_update", object{"used": 10})
	p.ok(f, object{})
	f = p.recv("session/set_model")
	p.update("usage_update", object{"used": 15})
	p.ok(f, object{})
	r := p.result()
	require.NoError(t, r.err)
	require.Equal(t, 15, r.s.ContextTokens())
	require.True(t, r.s.Idle())
}

func TestStartedPromptError(t *testing.T) {
	logs := captureLog(t)
	p := launch(t, "", "", nil)
	p.open()
	p.input(1)
	f := p.prompt("1")
	p.update("agent_thought_chunk", object{"content": object{"type": "text", "text": "private thought"}})
	p.event(domain.ModelEventTurnStarted, 0)
	p.event(domain.ModelEventInputStarted, 1)
	p.fail(f, -32603, "Quota exhausted: "+token)
	require.EqualError(t, p.event(domain.ModelEventError, 0).Err, "ACP -32603")
	require.Contains(t, logs.String(), "Quota exhausted: [redacted]")
	require.NotContains(t, logs.String(), token)
	p.event(domain.ModelEventTurnFinished, 0)
}

func TestUnstructuredStopReason(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	p.input(1)
	p.ok(p.prompt("1"), object{"stopReason": "private details"})
	p.event(domain.ModelEventTurnStarted, 0)
	p.event(domain.ModelEventInputStarted, 1)
	require.EqualError(t, p.event(domain.ModelEventError, 0).Err, "agy prompt stopped")
}

func TestEscapedBearer(t *testing.T) {
	logs := captureLog(t)
	p := launch(t, "", "", nil)
	p.open()
	p.input(1)
	f := p.prompt("1")
	_, err := fmt.Fprintf(p.conn, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32603,"message":"quota: \u0064ummy-session-credential"}}`+"\n", f.ID)
	require.NoError(t, err)
	require.EqualError(t, p.event(domain.ModelEventInputRefused, 1).Err, "ACP -32603")
	require.Contains(t, logs.String(), "quota: [redacted]")
	require.NotContains(t, logs.String(), token)
	p.barrier()
	require.Empty(t, p.session.Events())
}

func TestCloseWithBackpressure(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	require.NoError(t, p.session.Send(t.Context(), domain.UserInput{Text: strings.Repeat("x", 4<<20)}))
	var first [1]byte
	_, err := io.ReadFull(p.conn, first[:])
	require.NoError(t, err)
	start := time.Now()
	require.NoError(t, p.session.Close())
	require.Less(t, time.Since(start), 3500*time.Millisecond)
}

func TestMalformedResponseRefusesInput(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	p.input(1)
	f := p.prompt("1")
	p.send(object{"id": f.ID})
	require.ErrorContains(t, p.event(domain.ModelEventInputRefused, 1).Err, "invalid ACP frame")
	require.ErrorContains(t, p.event(domain.ModelEventError, 0).Err, "invalid ACP frame")
}

func TestWorkerReplacement(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	path := filepath.Join(p.invocation.Args[5], ".agents", "agents", "worker.md")
	require.NoError(t, os.WriteFile(path, []byte("older worker"), 0600))
	old := path + ".old"
	require.NoError(t, os.Link(path, old))

	a := New([]string{filepath.Join(p.config.Workdir, "missing")}, "")
	_, err := a.Open(t.Context(), p.config)
	require.Error(t, err)
	current, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, workerFile, current)
	previous, err := os.ReadFile(old)
	require.NoError(t, err)
	require.Equal(t, "older worker", string(previous))
}

func TestDaemonAcrossTurns(t *testing.T) {
	p := launch(t, "", "", nil)
	p.open()
	p.input(1)
	f := p.prompt("1")
	p.update("tool_call", object{"toolCallId": "cmd", "name": "run_command", "rawInput": object{"IsDaemon": true}, "status": "pending"})
	p.update("tool_call_update", object{"toolCallId": "cmd", "status": "in_progress"})
	p.event(domain.ModelEventTurnStarted, 0)
	p.event(domain.ModelEventInputStarted, 1)
	call := p.event(domain.ModelEventToolCall, 0).ToolCall
	p.update("tool_call", object{"toolCallId": "other", "name": "run_command", "rawInput": object{"IsDaemon": true}, "status": "in_progress"})
	p.event(domain.ModelEventToolCall, 0)
	p.end(f)
	p.event(domain.ModelEventTurnFinished, 0)
	require.True(t, p.session.BackgroundRunning())
	require.False(t, p.session.Idle())

	p.input(2)
	f = p.prompt("2")
	p.update("tool_call_update", object{"toolCallId": "other", "status": "failed"})
	require.Error(t, p.event(domain.ModelEventBackgroundDone, 0).Err)
	p.end(f)
	p.event(domain.ModelEventTurnStarted, 0)
	p.event(domain.ModelEventInputStarted, 2)
	p.event(domain.ModelEventTurnFinished, 0)
	require.True(t, p.session.BackgroundRunning())
	p.update("tool_call_update", object{"toolCallId": "cmd", "status": "completed", "rawOutput": object{"exit_code": 0}})
	done := p.event(domain.ModelEventBackgroundDone, 0)
	require.Equal(t, call, done.ToolCall)
	require.JSONEq(t, `{"exit_code":0}`, done.Text)
	p.update("agent_message_chunk", nil)
	p.update("usage_update", object{"used": 21556})
	p.barrier()
	require.Empty(t, p.session.Events())
	require.Equal(t, 21556, p.session.ContextTokens())
	require.False(t, p.session.BackgroundRunning())
	require.True(t, p.session.Idle())
}
