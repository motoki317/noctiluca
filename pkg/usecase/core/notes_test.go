package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/infrastructure/slack"
)

type adapterNotesMessaging struct {
	*namedMessaging
	adapter domain.MessagingAdapter
}

func (m *adapterNotesMessaging) ToolNotes(ctx context.Context) string {
	return m.adapter.ToolNotes(ctx)
}

func TestMainSessionNotes(t *testing.T) {
	router, err := newMessagingRouter([]Messaging{{Name: "entry", Adapter: newNamedMessaging("entry")}})
	require.NoError(t, err)
	notes := (&core{messaging: router}).toolNotes(t.Context())
	for _, rule := range []string{
		"This one session receives every conversation and runs one turn at a time, so keep each turn short.",
		"Serve the intent behind each request.",
		"Post only when someone addresses you (a mention, a request to you, or a DM) or to report requested work",
		"Post a scheduled task's report where its instructions say, or else in the owner DM. Handle an external event as your memory and the owner say, and post anything for the owner in the owner DM.\n",
		"external event bodies",
		"Share what you read only with people who are allowed to see it",
		"Write each post for a ten-second read: the result or the ask first, in the reader's words",
		"remove only what you know you made for it",
		"Delegate to a subagent a closed task with a defined result",
		"Keep open-ended work here, because this session must know the whole state to answer every message",
		"In a brief, state what to read (a subagent sees no chat but can read it)",
		"After either, show that you started, end the turn, and state the result only after the input that delivers it arrives.",
	} {
		require.Contains(t, notes, rule)
	}
	require.Contains(t, notes, "\n\nentry:\nUse entry_send with native IDs.")
	for _, name := range []string{"Claude", "Codex", "FreeHand", "Slack", "Discord", "traQ", "spawn_agent", "SendMessage"} {
		require.NotContains(t, notes, name)
	}
}

func TestPromptWithoutCompaction(t *testing.T) {
	f := setup(t, Config{}, []Messaging{{Owner: "owner", Rules: map[domain.ConversationRef]domain.AcceptRule{
		"test:room": {Users: []string{"owner"}},
	}}}, fixtureOptions{noCompaction: true})
	require.NotContains(t, f.hub.tools, "compact")
	f.messaging.in <- message("test:room", "owner", "hello")
	prompt := take(t, f.model.opened).config.SystemPrompt
	binary, err := os.Executable()
	require.NoError(t, err)
	require.Contains(t, prompt, binary+" tool list")
	require.Contains(t, prompt, ", wake_at, watch.")
	require.NotContains(t, prompt, "Long context")
	require.NotContains(t, prompt, "compact")
}

func TestOwnerDMFailureDoesNotBlockPrompt(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/conversations.open", r.URL.Path)
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"ok":false,"error":"missing_scope","needed":"im:write"}`)
			return
		}
		fmt.Fprint(w, `{"ok":true,"channel":{"id":"D_OWNER"}}`)
	}))
	t.Cleanup(server.Close)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "notes.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	adapter, err := slack.New("chat", slack.Config{AppToken: "app", BotToken: "bot", Owner: "owner"}, repository.NewEventRepository(db), sdk.OptionAPIURL(server.URL+"/"))
	require.NoError(t, err)
	m := &adapterNotesMessaging{namedMessaging: newNamedMessaging("chat"), adapter: adapter}
	f := setup(t, Config{}, []Messaging{{Name: "chat", Adapter: m, Owner: "owner", Rules: map[domain.ConversationRef]domain.AcceptRule{
		"chat:first": {Users: []string{"owner"}}, "chat:second": {Users: []string{"owner"}}, "chat:third": {Users: []string{"owner"}},
	}}}, fixtureOptions{})
	for i, text := range []string{"first", "second", "third"} {
		m.in <- message(domain.ConversationRef("chat:"+text), "owner", text)
		model := take(t, f.model.opened)
		require.Contains(t, take(t, model.inputs).Text, text)
		require.Contains(t, model.config.SystemPrompt, "Write chat_send and chat_edit text in the Markdown that chat_send describes")
		if i == 0 {
			require.NotContains(t, model.config.SystemPrompt, "Owner DM:")
		} else {
			require.Contains(t, model.config.SystemPrompt, "Owner DM: use chat_send with channel=D_OWNER and no thread_ts.")
		}
		_, err := f.hub.tools["rest"].Handler(domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey}), nil)
		require.NoError(t, err)
		model.idle.Store(true)
		model.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		take(t, model.closed)
	}
	require.EqualValues(t, 2, calls.Load())
}

func TestToolGuide(t *testing.T) {
	note := toolGuide("/my dir/noc", []domain.Tool{{Name: "read", Description: "Read a message"}, {Name: "send", Description: "Post a message", MainSessionOnly: true}, {Name: "external", Description: "untrusted", OnDemand: true}, {Name: "watch", MainSessionOnly: true}})
	for _, text := range []string{"'/my dir/noc' tool list", "'/my dir/noc' tool call NAME -", "external MCP", "lists tool names", "search names and descriptions", "Built-in tools: read. Main session only: send, watch. Subagents and delegated runs use only read tools."} {
		require.Contains(t, note, text)
	}
	require.NotContains(t, note, "untrusted")
}

func TestToolGuidePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	binary := filepath.Join(dir, "running")
	path := filepath.Join(dir, "noctiluca")
	require.NoError(t, os.WriteFile(binary, nil, 0700))
	require.Contains(t, toolGuide(binary, nil), "`"+binary+" tool list`")
	require.NoError(t, os.WriteFile(path, nil, 0700))
	require.Contains(t, toolGuide(binary, nil), "`"+binary+" tool list`")
	require.NoError(t, os.Remove(path))
	alias := filepath.Join(dir, "alias")
	require.NoError(t, os.Symlink(binary, alias))
	require.NoError(t, os.Symlink(binary, path))
	guide := toolGuide(alias, nil)
	require.Contains(t, guide, "`noctiluca tool list`")
	require.Contains(t, guide, "`noctiluca tool call NAME -`")
}
