//go:build live

package main

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/codex"
)

func TestLiveCodex(t *testing.T) {
	if _, set := os.LookupEnv("CI"); set {
		t.Skip("live subscription test is disabled in CI")
	}
	t.Setenv("TEST_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_BOT_TOKEN", "xoxb-fake")
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(slackEntry+`    slack:
      app_token: {env: TEST_APP_TOKEN}
      bot_token: {env: TEST_BOT_TOKEN}
model:
  type: codex
  command: [codex, app-server, -c, model=gpt-6-luna, -c, model_reasoning_effort=low, -c, approval_policy=never, -c, sandbox_mode=danger-full-access]
heartbeat: {enabled: false}
`), 0600))
	config := loadRunTestConfig(t, path)
	entered, release := make(chan struct{}), make(chan struct{})
	var block, unblock sync.Once
	defer unblock.Do(func() { close(release) })
	slack := newRunSlack(t, func(ctx context.Context, p url.Values) {
		if strings.Contains(p.Get("markdown_text"), "FIRST") {
			block.Do(func() { close(entered) })
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	})
	app, socket, stop := startLiveApp(t, config, slack)
	send := func(text string) string { return sendLiveMessage(t, socket, slack, "D_OWNER", "", text) }
	reply := func(word string) {
		t.Helper()
		post := liveTake(t, slack.posts)
		require.Equal(t, "D_OWNER", post.Get("channel"))
		require.True(t, strings.Contains(post.Get("markdown_text"), word), "missing %s", word)
	}
	word := uuid.NewString()
	send("Reply here via slack_send with just " + word + ". Remember it for this conversation only. Do not save it to a file.")
	reply(word)
	token := idleLiveSession(t, app).ResumeToken
	t.Log("DM through slack_send; thread", token)
	stop()
	app, socket, stop = startLiveApp(t, config, slack)
	send("Without reading files or chat history, recall the string I asked you to remember. Reply here with just that string via slack_send.")
	reply(word)
	require.Equal(t, token, idleLiveSession(t, app).ResumeToken)
	t.Log("resumed after restart")
	send("Post just FIRST here via slack_send.")
	liveTake(t, entered)
	id := send("Also post just SECOND here via slack_send.")
	require.Eventually(t, func() bool {
		var ok bool
		return app.db.QueryRow("SELECT status IN ('dispatched','done') FROM inbox WHERE source_key=?", id).Scan(&ok) == nil && ok
	}, 10*time.Second, 20*time.Millisecond)
	unblock.Do(func() { close(release) })
	reply("FIRST")
	reply("SECOND")
	idleLiveSession(t, app)
	t.Log("delivered mid-turn input")
	send("Run `sleep 15; echo REPORT42` in a background exec_command shell session with yield_time_ms=100. End the turn immediately without polling or posting. When the command reports, post only its output here via slack_send.")
	reply("REPORT42")
	idleLiveSession(t, app)
	var turns int
	require.NoError(t, app.db.QueryRow(`SELECT count(*) FROM model_events WHERE kind='turn_started' AND id > (SELECT max(id) FROM model_events WHERE kind='background_done' AND text LIKE '%REPORT42%')`).Scan(&turns))
	require.Positive(t, turns)
	t.Log("background completion woke a new turn")
	stop()
	done := make(chan struct{}, 1)
	s, err := codex.New(config.Model.Command, false).Open(t.Context(), domain.ModelSessionConfig{
		Workdir: config.Model.Workdir, ResumeToken: token,
		OnCompactionDone: func() { done <- struct{}{} },
	})
	require.NoError(t, err)
	defer s.Close()
	s.Compact()
	liveTake(t, done)
	require.True(t, s.Idle())
	require.Positive(t, s.ContextTokens())
	t.Log("context after compaction", s.ContextTokens())
}
