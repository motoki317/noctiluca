//go:build live

package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLiveOpenCode(t *testing.T) {
	if os.Getenv("NOCTILUCA_LIVE_OPENCODE") != "1" {
		t.Skip("set NOCTILUCA_LIVE_OPENCODE=1 with a disposable HOME; the free model can retain prompts")
	}
	t.Setenv("TEST_EVENTS_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_EVENTS_BOT_TOKEN", "xoxb-fake")

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(eventsMessaging+`model:
  type: opencode
  name: opencode/big-pickle
heartbeat:
  enabled: false
`), 0600))
	config := loadRunTestConfig(t, path)
	slack := newRunSlack(t, nil)
	var previous string
	exchange := func(text, want string) {
		t.Helper()
		app, socket, stop := startLiveApp(t, config, slack)
		sendLiveMessage(t, socket, slack, "D_OWNER", "", text)
		post := liveTake(t, slack.posts)
		require.Equal(t, "D_OWNER", post.Get("channel"))
		require.Equal(t, want, strings.TrimSpace(post.Get("markdown_text")))
		token := idleLiveSession(t, app).ResumeToken
		if previous != "" {
			require.Equal(t, previous, token)
		}
		t.Logf("slack_send D_OWNER: %s session=%s resumed=%t", want, token, previous != "")
		previous = token
		stop()
	}
	word := fmt.Sprintf("ORCHID%06d", rand.IntN(1000000))
	exchange("Remember the word "+word+" in this conversation only. Do not write files. Reply in D_OWNER with just PONG using slack_send.", "PONG")
	exchange("Which word did I just ask you to remember? Use only this conversation, not files or chat history. Reply in D_OWNER with just that word using slack_send.", word)
}
