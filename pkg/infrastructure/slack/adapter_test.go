package slack

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	sdk "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

type storedHistory struct {
	domain.EventRepository
	domain.InboxRepository
}

func save(t *testing.T, a *adapter, event domain.InboundEvent) {
	t.Helper()
	_, err := a.history.(storedHistory).Receive(t.Context(), event, domain.InboxItem{SourceKey: cmp.Or(event.SourceKey, rand.Text()), Lane: domain.LaneConversation})
	require.NoError(t, err)
}

func apiAdapter(t *testing.T, handler http.HandlerFunc, user bool) *adapter {
	t.Helper()
	return apiInstance(t, "slack", handler, user)
}

func apiInstance(t *testing.T, name string, handler http.HandlerFunc, user bool) *adapter {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	config := Config{AppToken: "xapp-test", BotToken: "xoxb-test"}
	if user {
		config.UserToken = "xoxp-test"
	}
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "events.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	a, err := newAdapter(name, config, storedHistory{repository.NewEventRepository(db), repository.NewInboxRepository(db)}, sdk.OptionAPIURL(server.URL+"/"), sdk.OptionHTTPClient(server.Client()))
	require.NoError(t, err)
	return a
}

func TestSendAndGroups(t *testing.T) {
	const markdown = "「**bold**」と`code`\n- [link](https://example.test) & <plain>"
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		switch r.URL.Path {
		case "/chat.postMessage":
			require.Equal(t, "xoxb-test", r.Form.Get("token"))
			require.Equal(t, "CTEST", r.Form.Get("channel"))
			require.Equal(t, "123.000001", r.Form.Get("thread_ts"))
			require.Equal(t, markdown, r.Form.Get("markdown_text"))
			require.NotContains(t, r.Form, "text")
			require.NotContains(t, r.Form, "blocks")
			_, _ = w.Write([]byte(`{"ok":true,"channel":"CTEST","ts":"124.000001"}`))
		case "/usergroups.users.list":
			require.Equal(t, "xoxb-test", r.Form.Get("token"))
			require.Equal(t, "GTEST", r.Form.Get("usergroup"))
			_, _ = w.Write([]byte(`{"ok":true,"users":["UMEMBER"]}`))
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}, true)
	id, err := a.Send(t.Context(), domain.NewConversationRef("slack", "CTEST", "123.000001"), domain.OutboundMessage{Text: markdown})
	require.NoError(t, err)
	require.Equal(t, "124.000001", id)
	groups, err := a.UserGroups(t.Context(), []string{"GTEST"})
	require.NoError(t, err)
	require.Equal(t, []string{"UMEMBER"}, groups["GTEST"])
}

func TestReactionSenderClassification(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		cached         bool
		want           domain.SenderKind
	}{
		{"bot", `{"ok":true,"user":{"id":"UTEST","is_bot":true}}`, false, domain.SenderBot},
		{"human", `{"ok":true,"user":{"id":"UTEST"}}`, false, domain.SenderHuman},
		{"failed lookup", `{"ok":false,"error":"internal_error"}`, false, domain.SenderHuman},
		{"failed lookup of a known bot", `{"ok":false,"error":"internal_error"}`, true, domain.SenderBot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := tc.response
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/users.info", r.URL.Path)
				_, _ = w.Write([]byte(response))
			}, false)
			a.selfUser = "USELF"
			if tc.cached {
				response = `{"ok":true,"user":{"id":"UTEST","name":"helper","is_bot":true}}`
				a.RenderText(t.Context(), "<@UTEST>")
				response = tc.response
			}
			data, err := slackevents.ParseEvent(json.RawMessage(`{"type":"event_callback","event":{"type":"reaction_added","user":"UTEST","item_user":"USELF","reaction":"eyes","item":{"type":"message","channel":"CTEST","ts":"123.000001"}}}`), slackevents.OptionNoVerifyToken())
			require.NoError(t, err)
			event, accepted := a.inbound(t.Context(), data.InnerEvent.Data)
			require.True(t, accepted)
			require.Equal(t, tc.want, event.Sender.Kind)
		})
	}
}

func TestBotMessageClassification(t *testing.T) {
	event, accepted := (&adapter{name: "slack"}).inbound(t.Context(), &slackevents.MessageEvent{
		SubType: "bot_message", Channel: "CTEST", BotID: "BOTHER", Text: "alert", TimeStamp: "126.000001",
	})
	require.True(t, accepted)
	require.Equal(t, domain.SenderBot, event.Sender.Kind)
	require.Equal(t, "BOTHER", event.Sender.ID)
}

func TestMessageSourceReferences(t *testing.T) {
	a := &adapter{name: "slack", acceptConversation: func(_ domain.ConversationRef) bool { return false }}
	for _, tc := range []struct{ channel, thread string }{{"DTEST", ""}, {"CTEST", "1.2"}} {
		event, ok := a.inbound(t.Context(), &slackevents.MessageEvent{Channel: tc.channel, User: "U", TimeStamp: "2.3", ThreadTimeStamp: tc.thread})
		require.True(t, ok)
		require.Equal(t, tc.channel == "DTEST", event.Direct)
		require.Equal(t, domain.NewConversationRef("slack", tc.channel, "2.3"), event.MessageRef)
		require.Equal(t, domain.NewConversationRef("slack", tc.channel, tc.thread), event.Conversation)
	}
}

func TestDeletedMessageKeepsSenderAndThread(t *testing.T) {
	a := &adapter{name: "slack", selfUser: "UBOT", acceptConversation: func(_ domain.ConversationRef) bool { return false }}
	parsed, err := slackevents.ParseEvent(json.RawMessage(`{"type":"event_callback","event":{"type":"message","subtype":"message_deleted","channel":"CTEST","previous_message":{"user":"UMEMBER","text":"old body","ts":"2.000001","thread_ts":"1.000001"}}}`), slackevents.OptionNoVerifyToken())
	require.NoError(t, err)
	event, ok := a.inbound(t.Context(), parsed.InnerEvent.Data)
	require.True(t, ok)
	require.True(t, event.Deleted)
	require.Equal(t, domain.InboundEventMessageEdited, event.Kind)
	require.Equal(t, "UMEMBER", event.Sender.ID)
	require.Equal(t, domain.NewConversationRef("slack", "CTEST", "1.000001"), event.Conversation)
	require.Empty(t, event.Text)
}

func TestUnfurlEditsAreDropped(t *testing.T) {
	const oldTable = `"text":"same","blocks":[{"type":"table","rows":[[{"type":"raw_text","text":"old"}]]}]`
	const newTable = `"text":"same","blocks":[{"type":"table","rows":[[{"type":"raw_text","text":"new"}]]}]`
	for _, tc := range []struct {
		name, before, after string
		accepted            bool
	}{
		{"unfurl", `"text":"link","files":[]`, `"text":"link","files":[],"attachments":[{"title":"preview"}]`, false},
		{"text", `"text":"old"`, `"text":"new"`, true},
		{"file", `"text":"same","files":[{"id":"F1"}]`, `"text":"same","files":[{"id":"F2"}]`, true},
		{"file metadata", `"text":"same","files":[{"id":"F1","name":"old"}]`, `"text":"same","files":[{"id":"F1","name":"new","size":120}]`, false},
		{"table cell change", oldTable, newTable, true},
		{"table with added unfurl", oldTable, oldTable + `,"attachments":[{"title":"preview"}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"type":"event_callback","event":{"type":"message","subtype":"message_changed","channel":"CTEST","previous_message":{"user":"UMEMBER",` + tc.before + `},"message":{"user":"UMEMBER",` + tc.after + `}}}`
			parsed, err := slackevents.ParseEvent(json.RawMessage(raw), slackevents.OptionNoVerifyToken())
			require.NoError(t, err)
			_, accepted := (&adapter{name: "slack"}).inbound(t.Context(), parsed.InnerEvent.Data)
			require.Equal(t, tc.accepted, accepted)
		})
	}
}
