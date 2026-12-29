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

func (m *adapterNotesMessaging) DirectMessage(ctx context.Context, user string) (domain.ConversationRef, error) {
	return m.adapter.(domain.DirectMessageProvider).DirectMessage(ctx, user)
}

func (m *adapterNotesMessaging) ToolNotes(ownerDM string) string {
	return m.adapter.ToolNotes(ownerDM)
}

func TestPromptWithoutCompaction(t *testing.T) {
	f := setup(t, Config{}, []Messaging{{Owner: "owner", Rules: map[domain.ConversationRef]domain.AcceptRule{
		"test:room": {Users: []string{"owner"}},
	}}}, fixtureOptions{noCompaction: true})
	require.NotContains(t, f.hub.tools, "session_compact")
	f.messaging.in <- message("test:room", "owner", "hello")
	prompt := take(t, f.model.opened).config.SystemPrompt
	binary, err := os.Executable()
	require.NoError(t, err)
	require.Contains(t, prompt, binary+" tool list")
	require.Contains(t, prompt, "session_rest, watch_create")
	require.NotRegexp(t, `\bsession_compact\b`, prompt)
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
	adapter := slack.New("chat", slack.Config{AppToken: "app", BotToken: "bot", Owner: "owner"}, repository.NewEventRepository(db), sdk.OptionAPIURL(server.URL+"/"))
	m := &adapterNotesMessaging{namedMessaging: newNamedMessaging("chat"), adapter: adapter}
	f := setup(t, Config{}, []Messaging{{Name: "chat", Adapter: m, Owner: "owner", Rules: map[domain.ConversationRef]domain.AcceptRule{
		"chat:first": {Users: []string{"owner"}}, "chat:second": {Users: []string{"owner"}}, "chat:third": {Users: []string{"owner"}},
	}}}, fixtureOptions{})
	for i, text := range []string{"first", "second", "third"} {
		m.in <- message(domain.ConversationRef("chat:"+text), "owner", text)
		model := take(t, f.model.opened)
		require.Contains(t, take(t, model.inputs).Text, text)
		require.Contains(t, model.config.SystemPrompt, "chat_edit")
		if i == 0 {
			require.NotContains(t, model.config.SystemPrompt, "Owner DM:")
		} else {
			require.Contains(t, model.config.SystemPrompt, "channel=D_OWNER")
		}
		_, err := f.hub.tools["session_rest"].Handler(domain.WithToolSession(t.Context(), domain.ToolSession{Key: domain.MainSessionKey}), nil)
		require.NoError(t, err)
		model.idle.Store(true)
		model.events <- domain.ModelEvent{Kind: domain.ModelEventTurnFinished}
		take(t, model.closed)
	}
	require.EqualValues(t, 2, calls.Load())
}

func TestToolGuide(t *testing.T) {
	note := toolGuide("/my dir/noc", []domain.Tool{{Name: "read_message", Description: "Read a message"}, {Name: "send", Description: "Post a message"}, {Name: "external_tool", Description: "untrusted", OnDemand: true}}, []domain.Tool{{Name: "session_rest"}})
	for _, text := range []string{"'/my dir/noc' tool list", "'/my dir/noc' tool call NAME -", "read_message, send", "session_rest"} {
		require.Contains(t, note, text)
	}
	require.NotContains(t, note, "send, session_rest")
	require.NotContains(t, note, "external_tool")
	require.NotContains(t, note, "untrusted")
}

func TestToolGuidePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	binary := filepath.Join(dir, "running")
	path := filepath.Join(dir, "noctiluca")
	require.NoError(t, os.WriteFile(binary, nil, 0700))
	require.Contains(t, toolGuide(binary, nil, nil), "`"+binary+" tool list`")
	require.NoError(t, os.WriteFile(path, nil, 0700))
	require.Contains(t, toolGuide(binary, nil, nil), "`"+binary+" tool list`")
	require.NoError(t, os.Remove(path))
	alias := filepath.Join(dir, "alias")
	require.NoError(t, os.Symlink(binary, alias))
	require.NoError(t, os.Symlink(binary, path))
	guide := toolGuide(alias, nil, nil)
	require.Contains(t, guide, "`noctiluca tool list`")
	require.Contains(t, guide, "`noctiluca tool call NAME -`")
}
