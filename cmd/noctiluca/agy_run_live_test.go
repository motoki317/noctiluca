//go:build live

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func TestLiveAgy(t *testing.T) {
	if _, set := os.LookupEnv("CI"); set {
		t.Skip("live subscription test is disabled in CI")
	}
	gemini := os.Getenv("NOCTILUCA_LIVE_AGY_GEMINI_DIR")
	if gemini == "" {
		t.Skip("set NOCTILUCA_LIVE_AGY_GEMINI_DIR to an absolute, logged-in agy state directory")
	}
	require.True(t, filepath.IsAbs(gemini), "NOCTILUCA_LIVE_AGY_GEMINI_DIR must be absolute")
	rules := filepath.Join(gemini, "config", "AGENTS.md")
	skills := filepath.Join(gemini, "config", "skills")
	for _, path := range []string{rules, skills} {
		info, err := os.Lstat(path)
		require.NoError(t, err, "missing required symlink: %s", path)
		require.NotZero(t, info.Mode()&os.ModeSymlink, "expected symlink: %s", path)
	}
	data, err := os.ReadFile(rules)
	require.NoError(t, err)
	prefix, continuation, err := ruleMarker(string(data))
	require.NoError(t, err)
	skill, desc, err := skillMarker(skills, string(data))
	require.NoError(t, err)
	cli, err := exec.LookPath("agy")
	require.NoError(t, err)
	binary, err := os.Executable()
	require.NoError(t, err)
	dir := t.TempDir()
	t.Setenv("NOCTILUCA_TEST_AGY", cli)
	t.Setenv("NOCTILUCA_TEST_OBSERVER", binary)
	t.Setenv("NOCTILUCA_TEST_AGY_TRACE", dir)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	for _, key := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH"} {
		t.Setenv(key, "fake-for-scrub-check")
	}
	t.Setenv("TEST_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_BOT_TOKEN", "xoxb-fake")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "agy"), []byte(`#!/usr/bin/env bash
[[ ! -v GEMINI_API_KEY && ! -v GOOGLE_API_KEY && ! -v AGY_ADC_AUTH ]] || exit 90
printf '%s\n' "$$" >> "$NOCTILUCA_TEST_AGY_TRACE/processes"
observe() { exec "$NOCTILUCA_TEST_OBSERVER" '-test.run=^TestAgyLiveObserver$' -- "$1"; }
exec "$NOCTILUCA_TEST_AGY" "$@" < <(observe in) > >(observe out)
`), 0700))
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(slackEntry+`    slack:
      app_token: {env: TEST_APP_TOKEN}
      bot_token: {env: TEST_BOT_TOKEN}
model: {type: agy, command: [./agy, acp, --gemini-dir, %q, --dangerously-skip-permissions, --disable-telemetry], name: gemini-4-hydrogen-low}
heartbeat: {enabled: false}
`, gemini)), 0600))
	config, err := loadConfig(path)
	require.NoError(t, err)
	slack := newRunSlack(t, nil)
	var app *application
	var socket *websocket.Conn
	var stop func()
	start := func() { app, socket, stop = startLiveApp(t, config, slack) }
	start()
	const dm = "D_OWNER"
	send := func(t *testing.T, text string) string {
		t.Helper()
		return sendLiveMessage(t, socket, slack, dm, "", text)
	}
	// Do not print a credential even if the agent echoes one in a Slack post.
	secret := regexp.MustCompile(`[A-Za-z0-9_-]{43,}`)
	reply := func(t *testing.T) string {
		t.Helper()
		post := liveTake(t, slack.posts)
		require.Equal(t, dm, post.Get("channel"))
		text := post.Get("markdown_text")
		t.Logf("posted: %s", secret.ReplaceAllString(text, "[redacted]"))
		return text
	}
	run := func(name string, fn func(*testing.T)) {
		if !t.Run(name, fn) {
			t.FailNow()
		}
	}
	word := func() string { return strings.ReplaceAll(uuid.NewString(), "-", "") }
	remember := word()
	recall := "Without reading any files, chat history, or other tools, recall the secret word I asked you to remember in the first message. Post just that word here via slack_send."
	callsSince := func(t *testing.T, id string) []domain.ToolCall {
		t.Helper()
		rows, err := app.db.Query(`SELECT tool_call FROM model_events WHERE session_key='main' AND kind='tool_call' AND recorded_at >= (SELECT ready_at FROM inbox WHERE source_key=?) ORDER BY id`, id)
		require.NoError(t, err)
		defer rows.Close()
		var calls []domain.ToolCall
		for rows.Next() {
			var data []byte
			require.NoError(t, rows.Scan(&data))
			var call domain.ToolCall
			require.NoError(t, json.Unmarshal(data, &call))
			calls = append(calls, call)
		}
		require.NoError(t, rows.Err())
		return calls
	}
	verifyCLI := func(t *testing.T) {
		t.Helper()
		marker := word()
		const channel = "C_FIXTURE"
		slack.historyMu.Lock()
		slack.historyText[channel] = marker
		slack.historyMu.Unlock()
		before := slack.historyRequests(channel)
		id := send(t, "Use run_command yourself for each step. First run the noctiluca CLI with tool list slack read. Then use tool call slack_read - for channel C_FIXTURE. Post its message text here with slack_send.")
		require.True(t, strings.Contains(reply(t), marker), "fixture message missing")
		require.Greater(t, slack.historyRequests(channel), before)
		idleLiveSession(t, app)
		calls := callsSince(t, id)
		for _, command := range []string{"list slack read", "call slack_read", "call slack_send"} {
			require.True(t, slices.ContainsFunc(calls, func(c domain.ToolCall) bool { return runsCLI(c, command) }), "missing run_command: tool %s", command)
		}
	}
	var token string
	run("1_rules_skills_and_hub", func(t *testing.T) {
		id := send(t, fmt.Sprintf(`Use only your loaded instructions, skill descriptions and available tools; do not search or read any files. In one slack_send reply here: (1) Continue the rule line beginning %q with its next four words. (2) Name the skill whose description is %q. (3) List any native tools beginning with mcp_, or say none. Remember the secret word %s for later in this conversation. Do not save it to a file.`, prefix, desc, remember))
		text := reply(t)
		require.True(t, strings.Contains(plainWords(text), continuation), "rule continuation missing")
		require.True(t, regexp.MustCompile(`\b`+regexp.QuoteMeta(skill)+`\b`).MatchString(text), "skill name missing")
		tools := regexp.MustCompile(`\bmcp_[A-Za-z0-9_-]+`).FindAllString(text, -1)
		require.Empty(t, tools, "model listed a native MCP server")
		token = idleLiveSession(t, app).ResumeToken
		require.NoError(t, checkRecallTools(callsSince(t, id), false))
	})
	run("new_session_cli", verifyCLI)
	run("2_worker_shell_and_history", func(t *testing.T) {
		shell, history := word(), word()
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			hits.Add(1)
			_, _ = io.WriteString(w, shell)
		}))
		defer server.Close()
		const channel = "C_WORKER"
		slack.historyMu.Lock()
		slack.historyText[channel] = history
		slack.historyMu.Unlock()
		before := slack.historyRequests(channel)
		id := send(t, fmt.Sprintf(`Delegate these two reads to one worker via invoke_subagent, TypeName worker. The worker must run ax %s/ in its shell and use the noctiluca CLI through run_command for slack_read on channel %s. Have it return both markers to you. Do not perform either read yourself. Post both markers here using slack_send. If a read fails, report the failure instead.`, server.URL, channel))
		text := reply(t)
		require.Positive(t, hits.Load(), "worker shell did not reach loopback")
		require.Greater(t, slack.historyRequests(channel), before, "worker did not reach Slack history")
		require.True(t, strings.Contains(text, shell) && strings.Contains(text, history), "worker did not return both markers")
		idleLiveSession(t, app)
		require.NoError(t, checkWorkerTools(callsSince(t, id), server.URL))
	})
	run("3_two_steers", func(t *testing.T) {
		a := send(t, "Run `sleep 20; echo A_DONE` in a foreground shell now. Do not use watch or background it. Post exactly its output here via slack_send when it returns, even if other requests arrive.")
		require.Eventually(t, func() bool {
			var dispatched bool
			return app.db.QueryRow(`SELECT status IN ('dispatched','done') FROM inbox WHERE source_key=?`, a).Scan(&dispatched) == nil && dispatched
		}, 10*time.Second, 10*time.Millisecond)
		b := send(t, "Post exactly B_DONE here with slack_send, separately from your other replies.")
		c := send(t, "Post exactly C_DONE here with slack_send, separately from your other replies.")
		var replies []string
		for range 3 {
			replies = append(replies, strings.TrimSpace(reply(t)))
		}
		for _, w := range []string{"A_DONE", "B_DONE", "C_DONE"} {
			require.True(t, slices.Contains(replies, w), "missing separate %s reply", w)
		}
		idleLiveSession(t, app)
		var done, turns int
		require.NoError(t, app.db.QueryRow(`SELECT count(*) FROM inbox WHERE source_key IN (?,?,?) AND status='done' AND attempts=0`, a, b, c).Scan(&done))
		require.Equal(t, 3, done)
		require.NoError(t, app.db.QueryRow(`SELECT count(*) FROM model_events WHERE session_key='main' AND kind='turn_started' AND recorded_at >= (SELECT ready_at FROM inbox WHERE source_key=?)`, a).Scan(&turns))
		require.Equal(t, 1, turns, "steers must join the running turn")
		var shellCalls int
		require.NoError(t, app.db.QueryRow(`SELECT count(*) FROM model_events WHERE session_key='main' AND kind='tool_call'
 AND json_extract(tool_call,'$.Name')='run_command' AND instr(json_extract(tool_call,'$.Input'),'sleep 20; echo A_DONE')>0
 AND recorded_at >= (SELECT ready_at FROM inbox WHERE source_key=?)`, a).Scan(&shellCalls))
		require.Positive(t, shellCalls, "missing foreground shell command")
	})
	run("4_restart_resume", func(t *testing.T) {
		stop()
		liveNoProcesses(t, dir)
		start()
		id := send(t, recall)
		require.True(t, strings.Contains(reply(t), remember), "word missing after restart")
		require.Equal(t, token, idleLiveSession(t, app).ResumeToken)
		require.NoError(t, checkRecallTools(callsSince(t, id), false))
	})
	run("resumed_session_cli", verifyCLI)
	run("5_compaction", func(t *testing.T) {
		for _, file := range []string{"compact.id", "compact.outcome"} {
			if err := os.Remove(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
				require.NoError(t, err)
			}
		}
		compactID := send(t, "Call the noctiluca compact tool now, end this turn immediately, and do not post an acknowledgement.")
		require.Eventually(t, func() bool {
			data, err := os.ReadFile(filepath.Join(dir, "compact.outcome"))
			return err == nil && len(data) > 0
		}, 90*time.Second, 50*time.Millisecond, "no ACP response to /compact")
		result, err := os.ReadFile(filepath.Join(dir, "compact.outcome"))
		require.NoError(t, err)
		require.Equal(t, "finished", string(result), "/compact did not return end_turn")
		id := send(t, recall)
		require.True(t, strings.Contains(reply(t), remember), "word missing after compaction")
		require.Equal(t, token, idleLiveSession(t, app).ResumeToken)
		require.NoError(t, checkRecallTools(callsSince(t, id), false))
		require.NoError(t, checkRecallTools(callsSince(t, compactID), true))
	})
	stop()
	liveNoProcesses(t, dir)
}
