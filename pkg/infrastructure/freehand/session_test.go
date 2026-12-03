package freehand

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const (
	fakeSession = `{"type":"session","schema":1,"id":"freehand-session"}`
	modelCall   = `{"type":"model_call","turn":1}`
	doneResult  = `{"type":"result","status":"done"}`
	replyResult = `{"type":"result","status":"replied"}`
)

type fakeStep struct {
	Stdout       []string
	Stderr       string
	ExitStatus   int
	FinalMeta    string
	Gate         string
	AfterGate    []string
	WaitForINT   bool
	IgnoreINT    bool
	OversizeLine bool
}

type invocation struct {
	Args   []string
	Stdin  string
	Bearer string
	Dir    string
}

func TestFreehandHelper(t *testing.T) {
	dir := os.Getenv("NOCTILUCA_FREEHAND_TEST_DIR")
	if dir == "" {
		return
	}
	args := os.Args[3:]
	if args[0] == "hold" {
		waitAtGate(t, args[1])
		os.Exit(0)
	}
	var input []byte
	if args[0] != "mcp" {
		var err error
		input, err = io.ReadAll(os.Stdin)
		require.NoError(t, err)
	}
	cwd, err := os.Getwd()
	require.NoError(t, err)
	calls := filepath.Join(dir, "calls.jsonl")
	stepIndex := len(readInvocations(t, calls))
	data, err := os.ReadFile(filepath.Join(dir, "steps.json"))
	require.NoError(t, err)
	var steps []fakeStep
	require.NoError(t, json.Unmarshal(data, &steps))
	require.Less(t, stepIndex, len(steps))
	step := steps[stepIndex]

	log, err := os.OpenFile(calls, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	require.NoError(t, err)
	require.NoError(t, json.NewEncoder(log).Encode(invocation{Args: args, Stdin: string(input),
		Bearer: os.Getenv("NOCTILUCA_HUB_BEARER"), Dir: cwd}))
	require.NoError(t, log.Close())

	var interrupt chan os.Signal
	var child *exec.Cmd
	switch {
	case step.WaitForINT:
		interrupt = make(chan os.Signal, 1)
		signal.Notify(interrupt, os.Interrupt)
		defer signal.Stop(interrupt)
	case step.IgnoreINT:
		signal.Ignore(os.Interrupt)
		child = exec.Command(os.Args[0], "-test.run=^TestFreehandHelper$", "--", "hold", step.Gate)
		require.NoError(t, child.Start())
	}
	for _, line := range step.Stdout {
		fmt.Fprintln(os.Stdout, line)
	}
	if step.Gate != "" && child == nil {
		waitAtGate(t, step.Gate)
		for _, line := range step.AfterGate {
			fmt.Fprintln(os.Stdout, line)
		}
	}
	if interrupt != nil {
		require.Equal(t, os.Interrupt, <-interrupt)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "interrupted"), nil, 0600))
		os.Exit(130)
	}
	if child != nil {
		require.NoError(t, child.Wait())
	}
	if step.OversizeLine {
		fmt.Fprintln(os.Stdout, strings.Repeat("x", (16<<20)+1))
	}
	if step.FinalMeta != "" {
		require.NoError(t, os.WriteFile(filepath.Join(".state", "meta.json"), []byte(step.FinalMeta), 0600))
	}
	fmt.Fprint(os.Stderr, step.Stderr)
	os.Exit(step.ExitStatus)
}

func waitAtGate(t *testing.T, address string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, 5*time.Second)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, conn)
	require.NoError(t, err)
	require.NoError(t, conn.Close())
}

func newGate(t *testing.T) *net.TCPListener {
	t.Helper()
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	require.NoError(t, listener.SetDeadline(time.Now().Add(5*time.Second)))
	return listener
}

func readInvocations(t *testing.T, path string) []invocation {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var calls []invocation
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	for decoder.More() {
		var call invocation
		require.NoError(t, decoder.Decode(&call))
		calls = append(calls, call)
	}
	return calls
}

func fakeFreehand(t *testing.T, steps ...fakeStep) (string, string) {
	t.Helper()
	dir := t.TempDir()
	testBinary, err := os.Executable()
	require.NoError(t, err)
	t.Setenv("NOCTILUCA_FREEHAND_TEST_BINARY", testBinary)
	t.Setenv("NOCTILUCA_FREEHAND_TEST_DIR", dir)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	path := filepath.Join(dir, "freehand")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nexec \"$NOCTILUCA_FREEHAND_TEST_BINARY\" -test.run='^TestFreehandHelper$' -- \"$@\"\n"), 0700))
	data, err := json.Marshal(steps)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "steps.json"), data, 0600))
	return path, filepath.Join(dir, "calls.jsonl")
}

func openSession(t *testing.T, adapter domain.ModelAdapter, config domain.ModelSessionConfig) domain.ModelSession {
	t.Helper()
	s, err := adapter.Open(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	return s
}

func nextEvent(t *testing.T, s domain.ModelSession, kind domain.ModelEventKind) domain.ModelEvent {
	t.Helper()
	select {
	case event, ok := <-s.Events():
		require.True(t, ok, "event channel closed")
		require.Equal(t, kind, event.Kind, "%+v", event)
		return event
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", kind)
		return domain.ModelEvent{}
	}
}

func sendInput(t *testing.T, s domain.ModelSession, id int64, text string) {
	t.Helper()
	require.NoError(t, s.Send(t.Context(), domain.UserInput{ID: id, Text: text}))
}

func expectStarted(t *testing.T, s domain.ModelSession, ids ...int64) {
	t.Helper()
	nextEvent(t, s, domain.ModelEventTurnStarted)
	for _, id := range ids {
		require.Equal(t, id, nextEvent(t, s, domain.ModelEventInputStarted).InputID)
	}
}

func TestFreshAndResumedSessions(t *testing.T) {
	path, log := fakeFreehand(t,
		fakeStep{},
		fakeStep{Stdout: []string{fakeSession, modelCall, doneResult}},
		fakeStep{},
		fakeStep{Stdout: []string{fakeSession, modelCall, replyResult}},
		fakeStep{},
		fakeStep{Stdout: []string{fakeSession, `{"type":"result","status":"stopped_max_turns","summary":"limit reached"}`}},
		fakeStep{Stdout: []string{fakeSession, modelCall, replyResult}},
	)
	const header = "Authorization=Bearer ${NOCTILUCA_HUB_BEARER}"
	a := New(path, "test-model", "xhigh")
	require.False(t, a.CanCompact())
	dir := filepath.Dir(path)
	config := domain.ModelSessionConfig{
		Workdir: dir, SystemPrompt: "Owner instructions",
		ToolHub: domain.MCPEndpoint{URL: "http://127.0.0.1:1000/mcp", BearerToken: "first-bearer"},
	}
	s := openSession(t, a, config)
	require.True(t, s.Idle())
	require.Empty(t, s.ResumeToken())
	require.Zero(t, s.ContextTokens())
	s.Compact()
	require.True(t, s.Idle())
	sendInput(t, s, 1, "first input")
	expectStarted(t, s, 1)
	token := s.ResumeToken()
	require.Regexp(t, `^freehand-session:[a-f0-9]{16}$`, token)
	nextEvent(t, s, domain.ModelEventTurnFinished)
	require.True(t, s.Idle())
	require.NoError(t, s.Close())

	config.ResumeToken = token
	config.ToolHub = domain.MCPEndpoint{URL: "http://127.0.0.1:2000/mcp", BearerToken: "second-bearer"}
	s = openSession(t, a, config)
	sendInput(t, s, 2, "same instructions")
	expectStarted(t, s, 2)
	nextEvent(t, s, domain.ModelEventTurnFinished)
	require.Equal(t, token, s.ResumeToken())
	require.NoError(t, s.Close())

	config.SystemPrompt = "Changed owner instructions"
	s = openSession(t, a, config)
	sendInput(t, s, 3, "third input")
	refused := nextEvent(t, s, domain.ModelEventInputRefused)
	require.EqualValues(t, 3, refused.InputID)
	require.ErrorContains(t, refused.Err, "stopped_max_turns")
	require.ErrorContains(t, refused.Err, "limit reached")
	nextEvent(t, s, domain.ModelEventTurnFinished)
	require.Equal(t, token, s.ResumeToken())

	sendInput(t, s, 3, "retried third input")
	expectStarted(t, s, 3)
	nextEvent(t, s, domain.ModelEventTurnFinished)
	require.Regexp(t, `^freehand-session:[a-f0-9]{16}$`, s.ResumeToken())
	require.NotEqual(t, token, s.ResumeToken())

	calls := readInvocations(t, log)
	require.Len(t, calls, 7)
	for i, endpoint := range map[int]domain.MCPEndpoint{
		0: {URL: "http://127.0.0.1:1000/mcp", BearerToken: "first-bearer"},
		2: config.ToolHub,
		4: config.ToolHub,
	} {
		require.Equal(t, invocation{Args: []string{"mcp", "add", "noctiluca", "--url", endpoint.URL, "--header", header},
			Bearer: endpoint.BearerToken, Dir: dir}, calls[i])
		require.Equal(t, endpoint.BearerToken, calls[i+1].Bearer)
		require.Equal(t, dir, calls[i+1].Dir)
	}
	args := []string{"--model", "test-model", "--effort", "xhigh", "-p", "-", "--json"}
	require.Equal(t, args, calls[1].Args)
	resume := append([]string{"--resume", "freehand-session"}, args...)
	for _, i := range []int{3, 5, 6} {
		require.Equal(t, resume, calls[i].Args)
	}
	require.True(t, strings.HasPrefix(calls[1].Stdin, "Owner instructions\n\nFreeHand harness notes:"))
	require.Contains(t, calls[1].Stdin, "`"+path+" mcp call noctiluca <tool> -`")
	require.Contains(t, calls[1].Stdin, "`"+path+" mcp tools noctiluca [<tool>]`")
	require.Contains(t, calls[1].Stdin, "`"+path+" -p - < brief.md > answer.md`")
	require.Contains(t, calls[1].Stdin, "Keep these instructions in the transcript.")
	require.True(t, strings.HasSuffix(calls[1].Stdin, "\n\nfirst input"))
	require.Equal(t, "same instructions", calls[3].Stdin)
	for _, i := range []int{5, 6} {
		require.True(t, strings.HasPrefix(calls[i].Stdin, "These instructions replace the earlier instructions.\n\nChanged owner instructions"))
	}
}

func TestRunRefreshesTurnBudget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		meta    string
		result  string
		wantCap int
	}{
		{name: "done", meta: `{"turn":42}`, result: doneResult, wantCap: 1042},
		{name: "stopped_max_turns", meta: `{"turn":1000}`,
			result: `{"type":"result","status":"stopped_max_turns"}`, wantCap: 2000},
		{name: "missing meta", result: doneResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const bearer = "test-hub-bearer"
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.json")
			const settings = `"model":"test-model","provider":"test-provider","extra":{"values":[null,true,3]}`
			config := "{" + settings
			if tc.result != doneResult {
				config += `,"max_turns":1000`
			}
			config += "}\n"
			require.NoError(t, os.WriteFile(configPath, []byte(config), 0600))
			require.NoError(t, os.Chmod(configPath, 0640))
			original, err := os.Stat(configPath)
			require.NoError(t, err)
			require.NoError(t, os.Mkdir(filepath.Join(dir, ".state"), 0700))

			eventPath, err := json.Marshal(dir)
			require.NoError(t, err)
			lines := []string{fmt.Sprintf(`{"type":"session","schema":1,"id":"freehand-session","path":%s}`, eventPath)}
			if tc.result == doneResult {
				lines = append(lines, modelCall)
			}
			gate := newGate(t)
			lines = append(lines, tc.result, `{"type":"text","delta":"waiting to exit"}`)
			path, _ := fakeFreehand(t, fakeStep{Stdout: lines, Gate: gate.Addr().String(), FinalMeta: tc.meta})
			s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{
				Workdir: dir,
				ToolHub: domain.MCPEndpoint{BearerToken: bearer},
			})
			sendInput(t, s, 1, "input")
			if tc.result == doneResult {
				expectStarted(t, s, 1)
			}
			nextEvent(t, s, domain.ModelEventText)
			conn, err := gate.Accept()
			require.NoError(t, err)
			require.NoError(t, conn.Close())
			if tc.result != doneResult {
				event := nextEvent(t, s, domain.ModelEventInputRefused)
				require.ErrorContains(t, event.Err, "stopped_max_turns")
			}
			nextEvent(t, s, domain.ModelEventTurnFinished)

			data, err := os.ReadFile(configPath)
			require.NoError(t, err)
			if tc.wantCap == 0 {
				require.Equal(t, config, string(data))
			} else {
				require.JSONEq(t, fmt.Sprintf(`{%s,"max_turns":%d}`, settings, tc.wantCap), string(data))
			}
			info, err := os.Stat(configPath)
			require.NoError(t, err)
			require.Equal(t, tc.wantCap == 0, os.SameFile(original, info))
			require.Equal(t, os.FileMode(0640), info.Mode())
		})
	}
}

func TestQueuesInputsDuringRun(t *testing.T) {
	listener := newGate(t)
	path, log := fakeFreehand(t,
		fakeStep{Gate: listener.Addr().String(), Stdout: []string{fakeSession, modelCall}, AfterGate: []string{doneResult}},
		fakeStep{Stdout: []string{
			fakeSession, modelCall, `{"type":"retry","status":429}`, `{"type":"reasoning","delta":"private"}`,
			`{"type":"text","delta":"hello"}`,
			`{"type":"tool_start","name":"bash","args":{"command":"echo 1"}}`,
			`{"type":"tool_end","name":"bash","result":"1"}`, modelCall,
			`{"type":"tool_start","name":"bash","args":{"command":"echo 2"}}`,
			`{"type":"tool_end","name":"bash","result":"2"}`, replyResult,
		}},
	)
	t.Setenv("PATH", filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := openSession(t, New("", "", ""), domain.ModelSessionConfig{Workdir: filepath.Dir(path)})
	sendInput(t, s, 1, "first")
	conn, err := listener.Accept()
	require.NoError(t, err)
	defer conn.Close()
	expectStarted(t, s, 1)
	require.False(t, s.Idle())
	require.NoError(t, s.Send(t.Context(), domain.UserInput{ID: 2, Text: "second", SentDuringTurn: true,
		Attachments: []domain.Attachment{{Name: "photo.png"}}}))
	sendInput(t, s, 3, "third")
	require.NoError(t, conn.Close())
	nextEvent(t, s, domain.ModelEventTurnFinished)
	expectStarted(t, s, 2, 3)
	require.Equal(t, "hello", nextEvent(t, s, domain.ModelEventText).Text)
	for i, command := range []string{"echo 1", "echo 2"} {
		call := nextEvent(t, s, domain.ModelEventToolCall).ToolCall
		require.NotNil(t, call)
		require.Equal(t, "bash", call.Name)
		require.JSONEq(t, fmt.Sprintf(`{"command":%q}`, command), string(call.Input))
		result := nextEvent(t, s, domain.ModelEventToolResult)
		require.Equal(t, &domain.ToolCall{ID: call.ID, Name: "bash"}, result.ToolCall)
		require.Equal(t, fmt.Sprint(i+1), result.Text)
		require.Equal(t, fmt.Sprint(i+1), call.ID)
	}
	nextEvent(t, s, domain.ModelEventTurnFinished)
	require.True(t, s.Idle())
	calls := readInvocations(t, log)
	require.Len(t, calls, 2)
	require.Equal(t, []string{"-p", "-", "--json"}, calls[0].Args)
	require.Contains(t, calls[0].Stdin, path+" mcp call noctiluca")
	require.Equal(t, []string{"--resume", "freehand-session", "-p", "-", "--json"}, calls[1].Args)
	text := calls[1].Stdin
	require.True(t, strings.HasPrefix(text, "This message was sent while your previous turn was running.\n\nsecond"))
	require.Contains(t, text, "Attachment references (use the messaging tools to download):\n")
	require.Contains(t, text, `"Name":"photo.png"`)
	require.True(t, strings.HasSuffix(text, "\n\n---\n\nthird"))
}

func TestSlowConsumerDrainsExitedProcess(t *testing.T) {
	const count = 100
	listener := newGate(t)
	lines := []string{fakeSession, modelCall}
	for range count {
		lines = append(lines, `{"type":"text","delta":"echo"}`)
	}
	path, _ := fakeFreehand(t, fakeStep{
		Stdout: lines, Gate: listener.Addr().String(), AfterGate: []string{doneResult},
	})
	s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{})
	sendInput(t, s, 1, "input")
	conn, err := listener.Accept()
	require.NoError(t, err)
	defer conn.Close()
	require.Eventually(t, func() bool { return len(s.Events()) == cap(s.Events()) }, time.Second, time.Millisecond)
	require.NoError(t, conn.Close())
	// Hold the event consumer until the process's I/O grace period has elapsed.
	<-time.After(2500 * time.Millisecond)
	expectStarted(t, s, 1)
	for range count {
		require.Equal(t, "echo", nextEvent(t, s, domain.ModelEventText).Text)
	}
	nextEvent(t, s, domain.ModelEventTurnFinished)
}

func TestRunFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		step fakeStep
		sent bool
		want string
	}{
		{name: "before model call", step: fakeStep{ExitStatus: 2, Stderr: "credentials unavailable"}, want: "credentials unavailable"},
		{name: "failed result", step: fakeStep{Stdout: []string{fakeSession, modelCall,
			`{"type":"result","status":"context_full","summary":"too many tokens"}`}}, sent: true, want: `freehand result "context_full": too many tokens`},
		{name: "nonzero after success", step: fakeStep{Stdout: []string{fakeSession, modelCall, doneResult}, ExitStatus: 1}, sent: true, want: "exit status 1"},
		{name: "no result", step: fakeStep{Stdout: []string{fakeSession, modelCall}}, sent: true, want: "without a result event"},
		{name: "unsupported schema", step: fakeStep{Stdout: []string{
			`{"type":"session","schema":2,"id":"different"}`, modelCall, doneResult}}, want: "schema 2, expected 1"},
		{name: "oversize event", step: fakeStep{Stdout: []string{fakeSession, modelCall}, OversizeLine: true}, sent: true, want: "token too long"},
		{name: "out of order", step: fakeStep{Stdout: []string{modelCall, fakeSession, doneResult}}, want: "model_call arrived before a session event"},
		{name: "missing diagnostic after session", step: fakeStep{Stdout: []string{fakeSession}, Stderr: "No single session matches", ExitStatus: 2},
			want: "No single session matches"},
		{name: "missing diagnostic with other exit status", step: fakeStep{Stderr: "No single session matches", ExitStatus: 1},
			want: "exit status 1: No single session matches"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, log := fakeFreehand(t, tc.step)
			const token = "known-session:old-hash"
			s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{ResumeToken: token})
			sendInput(t, s, 1, "input")
			if tc.sent {
				expectStarted(t, s, 1)
				require.ErrorContains(t, nextEvent(t, s, domain.ModelEventError).Err, tc.want)
			} else {
				event := nextEvent(t, s, domain.ModelEventInputRefused)
				require.EqualValues(t, 1, event.InputID)
				require.ErrorContains(t, event.Err, tc.want)
				require.Equal(t, token, s.ResumeToken())
			}
			nextEvent(t, s, domain.ModelEventTurnFinished)
			require.True(t, s.Idle())
			require.Len(t, readInvocations(t, log), 1)
		})
	}
}

func TestMissingSessionFallsBack(t *testing.T) {
	listener := newGate(t)
	path, log := fakeFreehand(t,
		fakeStep{Gate: listener.Addr().String(), Stderr: "No single session matches 'old-session' (see `freehand sessions --all`).\n", ExitStatus: 2},
		fakeStep{Stdout: []string{fakeSession, modelCall, doneResult}},
	)
	s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{ResumeToken: "old-session",
		SystemPrompt: "Instructions for all sessions"})
	sendInput(t, s, 1, "keep this input")
	conn, err := listener.Accept()
	require.NoError(t, err)
	defer conn.Close()
	sendInput(t, s, 2, "new input")
	require.NoError(t, conn.Close())
	expectStarted(t, s, 1, 2)
	require.Regexp(t, `^freehand-session:[a-f0-9]{16}$`, s.ResumeToken())
	nextEvent(t, s, domain.ModelEventTurnFinished)
	calls := readInvocations(t, log)
	require.Len(t, calls, 2)
	require.Equal(t, []string{"--resume", "old-session", "-p", "-", "--json"}, calls[0].Args)
	require.Equal(t, []string{"-p", "-", "--json"}, calls[1].Args)
	require.True(t, strings.HasPrefix(calls[1].Stdin, "Instructions for all sessions"))
	require.True(t, strings.HasSuffix(calls[1].Stdin, "keep this input\n\n---\n\nnew input"))
	require.NotContains(t, calls[1].Stdin, "replace the earlier")
}

func TestBearerRedaction(t *testing.T) {
	const secret = "test-hub-bearer"
	path, _ := fakeFreehand(t, fakeStep{Stdout: []string{
		fakeSession, modelCall,
		`{"type":"text","delta":"` + secret + `"}`,
		`{"type":"tool_start","name":"bash","args":{"command":"` + secret + `"}}`,
		`{"type":"tool_end","name":"bash","result":"` + secret + `"}`,
		`{"type":"result","status":"error","summary":"problem ` + secret + `"}`,
	}, Stderr: strings.Repeat("old diagnostic ", 400) + secret + strings.Repeat("x", 4090) + "\n", ExitStatus: 1})
	s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{ToolHub: domain.MCPEndpoint{BearerToken: secret}})
	sendInput(t, s, 1, "test")
	expectStarted(t, s, 1)
	require.Equal(t, "[redacted]", nextEvent(t, s, domain.ModelEventText).Text)
	require.JSONEq(t, `{"command":"[redacted]"}`, string(nextEvent(t, s, domain.ModelEventToolCall).ToolCall.Input))
	require.Equal(t, "[redacted]", nextEvent(t, s, domain.ModelEventToolResult).Text)
	err := nextEvent(t, s, domain.ModelEventError).Err
	require.ErrorContains(t, err, "problem [redacted]")
	require.ErrorContains(t, err, "exit status 1: [redacted]xx")
	require.NotContains(t, err.Error(), "bearer")
	require.NotContains(t, err.Error(), "old diagnostic")
	nextEvent(t, s, domain.ModelEventTurnFinished)
}

func TestOpenFailsWhenMCPRegistrationFails(t *testing.T) {
	path, _ := fakeFreehand(t, fakeStep{ExitStatus: 2, Stderr: "invalid settings: test-hub-bearer"})
	s, err := New(path, "", "").Open(t.Context(), domain.ModelSessionConfig{
		ToolHub: domain.MCPEndpoint{URL: "http://localhost/mcp", BearerToken: "test-hub-bearer"},
	})
	require.Nil(t, s)
	require.ErrorContains(t, err, "freehand mcp add: exit status 2: invalid settings: [redacted]")
}

func TestCloseInterruptsProcess(t *testing.T) {
	path, _ := fakeFreehand(t, fakeStep{Stdout: []string{fakeSession, modelCall}, WaitForINT: true})
	s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{})
	sendInput(t, s, 1, "input")
	expectStarted(t, s, 1)
	require.False(t, s.Idle())
	require.NoError(t, s.Close())
	require.FileExists(t, filepath.Join(filepath.Dir(path), "interrupted"))
	require.True(t, s.Idle())
	for range s.Events() {
	}
	require.ErrorContains(t, s.Send(context.Background(), domain.UserInput{}), "session is closed")
}

func TestCloseKillsUnresponsiveProcessGroup(t *testing.T) {
	listener := newGate(t)
	path, _ := fakeFreehand(t, fakeStep{Stdout: []string{fakeSession, modelCall},
		IgnoreINT: true, Gate: listener.Addr().String()})
	s := openSession(t, New(path, "", ""), domain.ModelSessionConfig{})
	sendInput(t, s, 1, "input")
	expectStarted(t, s, 1)
	conn, err := listener.Accept()
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, s.Close())
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Second)))
	_, err = conn.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
}
