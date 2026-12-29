package slack

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	sdk "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/stretchr/testify/require"
)

func TestSourceInfoNamesAndRoot(t *testing.T) {
	calls := map[string]int{}
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		calls[r.URL.Path]++
		switch r.URL.Path {
		case "/users.info":
			fmt.Fprint(w, `{"ok":true,"user":{"profile":{"display_name":"Alex"}}}`)
		case "/conversations.info":
			if r.Form.Get("channel") == "D1" {
				fmt.Fprint(w, `{"ok":true,"channel":{"is_im":true,"user":"U1"}}`)
			} else {
				fmt.Fprint(w, `{"ok":true,"channel":{"name":"general"}}`)
			}
		case "/conversations.replies":
			fmt.Fprint(w, `{"ok":true,"messages":[{"ts":"1730000000.123456","bot_id":"BOTHER","attachments":`+chatbotAttachmentsJSON+`}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}, false)
	info := a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: domain.NewConversationRef("slack", "C1", "1730000000.123456"), MessageRef: domain.NewConversationRef("slack", "C1", "1730000001.000001"), Sender: domain.Sender{ID: "U1"}}, true)
	require.Equal(t, "slack: channel=C1 thread_ts=1730000000.123456 timestamp=1730000001.000001", info.Location)
	require.Equal(t, "#general", info.Conversation)
	require.Equal(t, "Alex", info.Sender)
	require.Equal(t, chatbotBlockText, info.ThreadText)
	require.Equal(t, time.Unix(1730000000, 123456000), info.ThreadAt)
	a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: domain.NewConversationRef("slack", "C1", "1730000000.123456"), MessageRef: domain.NewConversationRef("slack", "C1", "1730000001.000001"), Sender: domain.Sender{ID: "U1"}}, false)
	require.Equal(t, 1, calls["/users.info"])
	require.Equal(t, 1, calls["/conversations.info"])
	require.Equal(t, 1, calls["/conversations.replies"])
	require.Equal(t, "Alex", a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: domain.NewConversationRef("slack", "D1", ""), Sender: domain.Sender{ID: "U1"}}, false).Conversation)
}

func TestInboundUsesPostedTime(t *testing.T) {
	a := &adapter{name: "slack", selfUser: "USELF", acceptConversation: func(_ domain.ConversationRef) bool { return false }}
	for _, tt := range []struct {
		name  string
		event any
		want  time.Time
	}{
		{"message", &slackevents.MessageEvent{Channel: "C1", User: "U1", TimeStamp: "1730000000.123456"}, time.Unix(1730000000, 123456000)},
		{"edit", &slackevents.MessageEvent{Channel: "C1", SubType: "message_changed", Message: &sdk.Msg{User: "U1", Timestamp: "1.0", Edited: &sdk.Edited{Timestamp: "1730000001.0"}}}, time.Unix(1730000001, 0)},
		{"delete", &slackevents.MessageEvent{Channel: "C1", SubType: "message_deleted", EventTimeStamp: "1730000002.0", PreviousMessage: &sdk.Msg{User: "U1", Timestamp: "1.0"}}, time.Unix(1730000002, 0)},
		{"reaction", &slackevents.ReactionAddedEvent{User: "U1", ItemUser: "USELF", EventTimestamp: "1730000003.000001", Item: slackevents.Item{Type: "message", Channel: "C1", Timestamp: "1.0"}}, time.Unix(1730000003, 1000)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			event, ok := a.inbound(t.Context(), tt.event)
			require.True(t, ok)
			require.Equal(t, tt.want, event.ReceivedAt)
			if event.Kind != domain.InboundEventMessage {
				require.Empty(t, event.SourceKey)
			}
		})
	}
}

func TestSourceInfoRetriesFailedLookups(t *testing.T) {
	healthy := false
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if !healthy {
			fmt.Fprint(w, `{"ok":false,"error":"ratelimited"}`)
			return
		}
		if r.URL.Path == "/users.info" {
			fmt.Fprint(w, `{"ok":true,"user":{"profile":{"display_name":"Alex"}}}`)
		} else {
			fmt.Fprint(w, `{"ok":true,"channel":{"name":"general"}}`)
		}
	}, false)
	ref := domain.NewConversationRef("slack", "C1", "1.2")
	info := a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: ref, Sender: domain.Sender{ID: "U1"}}, true)
	require.Empty(t, info.ThreadText)
	require.Equal(t, "U1", info.Sender)
	require.Equal(t, "C1", info.Conversation)
	healthy = true
	info = a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: ref, Sender: domain.Sender{ID: "U1"}}, false)
	require.Equal(t, "Alex", info.Sender)
	require.Equal(t, "#general", info.Conversation)
}

func TestSourceInfoRetriesDMPeerName(t *testing.T) {
	healthy := false
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/conversations.info" {
			fmt.Fprint(w, `{"ok":true,"channel":{"is_im":true,"user":"U1"}}`)
			return
		}
		if healthy {
			fmt.Fprint(w, `{"ok":true,"user":{"profile":{"display_name":"Alex"}}}`)
		} else {
			fmt.Fprint(w, `{"ok":false,"error":"ratelimited"}`)
		}
	}, false)
	ref := domain.NewConversationRef("slack", "D1", "")
	require.Equal(t, "U1", a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: ref, Sender: domain.Sender{ID: "U1"}}, false).Conversation)
	healthy = true
	require.Equal(t, "Alex", a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: ref, Sender: domain.Sender{ID: "U1"}}, false).Conversation)
}

func TestRenderInboundAndFetchedRoot(t *testing.T) {
	calls := map[string]int{}
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		switch r.URL.Path {
		case "/users.info":
			switch r.FormValue("user") {
			case "U_PEER":
				fmt.Fprint(w, `{"ok":true,"user":{"real_name":"Peer","name":"peer-handle"}}`)
			case "U_SENDER":
				fmt.Fprint(w, `{"ok":true,"user":{"name":"sender"}}`)
			default:
				fmt.Fprint(w, `{"ok":false,"error":"user_not_found"}`)
			}
		case "/conversations.replies":
			fmt.Fprint(w, `{"ok":true,"messages":[{"text":"<@U_PEER|old> and <@U_UNKNOWN>","ts":"1.0"}]}`)
		case "/conversations.info":
			if r.FormValue("channel") == "C1" {
				fmt.Fprint(w, `{"ok":true,"channel":{"name":"a&b"}}`)
				return
			}
			if r.FormValue("channel") == "C2" {
				fmt.Fprint(w, `{"ok":false,"error":"channel_not_found"}`)
				return
			}
			fmt.Fprint(w, `{"ok":true,"channel":{"is_im":true,"user":"U_PEER"}}`)
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
		}
	}, false)
	const text = "<@U_PEER> and <@U_SENDER|old> <#C1|> <#C2|old>\n| <#C1> |"
	event, ok := a.inbound(t.Context(), &slackevents.MessageEvent{Channel: "D_TEST", User: "U_SENDER", ThreadTimeStamp: "1.0", TimeStamp: "2.0", Text: text})
	require.True(t, ok)
	require.Empty(t, calls)
	require.Equal(t, text, event.Text)
	info := a.SourceInfo(t.Context(), event, true)
	renderer, ok := any(a).(domain.TextRenderer)
	require.True(t, ok)
	require.Equal(t, "<@U_PEER|Peer> and <@U_SENDER|sender> <#C1|a&amp;b> <#C2>\n| <#C1\\|a&amp;b> |", renderer.RenderText(t.Context(), event.Text))
	require.Equal(t, "<@U_PEER|Peer> and <@U_UNKNOWN>", renderer.RenderText(t.Context(), info.ThreadText))
	require.Equal(t, 3, calls["/users.info"])
}

func TestMentionLabelDelimiters(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true,"user":{"profile":{"display_name":"A|B > C & <D>"}}}`)
	}, false)
	const want = "<@U_PEER|A|B &gt; C &amp; &lt;D&gt;>"
	require.Equal(t, want, a.RenderText(t.Context(), "<@U_PEER>"))
	require.Equal(t, want, a.RenderText(t.Context(), want))
}
