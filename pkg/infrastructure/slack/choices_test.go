package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

func TestChoiceLimits(t *testing.T) {
	label := strings.Repeat("界", 75)
	b, err := choiceBlock([]string{"A", "B", "C", "D", label})
	require.NoError(t, err)
	require.Len(t, b.Elements.ElementSet, 5)
	require.Equal(t, label, b.Elements.ElementSet[4].(*sdk.ButtonBlockElement).Text.Text)
	a := apiAdapter(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("invalid choice called %s", r.URL.Path) }, false)
	_, err = a.sendTool(t.Context(), toolInput{Channel: "C", Text: strings.Repeat("界", 12001), Choices: []string{"A"}})
	require.ErrorContains(t, err, "12000")
	send := namedTool(t, a, "slack_send")
	for _, args := range []string{`"choices":["  "]`, `"choices":[" "],"paths":["file"]`} {
		_, err := send.Handler(t.Context(), json.RawMessage(`{"channel":"C","text":"Choose @peer",`+args+`}`))
		require.ErrorContains(t, err, "nonblank")
	}
	schema := inputSchema(t, send)
	require.NoError(t, schema.Validate(map[string]any{"channel": "C", "choices": []any{"1", "2", "3", "4", label}}))
	for _, choices := range []any{nil, []any{1}, []any{}, []any{"1", "2", "3", "4", "5", "6"}, []any{label + "x"}} {
		require.Error(t, schema.Validate(map[string]any{"channel": "C", "choices": choices}))
	}
}

const buttons = `{"type":"actions","block_id":"noctiluca_choices","elements":[{"type":"button","action_id":"0","value":"Review","text":{"type":"plain_text","text":"Review","emoji":false}},{"type":"button","action_id":"1","value":"Wait","text":{"type":"plain_text","text":"Wait","emoji":false}}]}`

func TestChoiceLifecycle(t *testing.T) {
	for _, tc := range []struct{ channel, thread, wantThread string }{{"C1", "", "2.0"}, {"C1", "1.0", "1.0"}, {"D1", "", "2.0"}} {
		t.Run(tc.channel+"/"+tc.wantThread, func(t *testing.T) {
			var blocks string
			var acks atomic.Int32
			allAcked := make(chan struct{})
			var updates int
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users.info":
					fmt.Fprint(w, `{"ok":true,"user":{"name":"member"}}`)
				case "/auth.test":
					fmt.Fprint(w, `{"ok":true,"user_id":"USELF"}`)
				case "/conversations.info":
					fmt.Fprint(w, `{"ok":true,"channel":{"name":"test"}}`)
				case "/conversations.replies":
					fmt.Fprint(w, `{"ok":true,"messages":[]}`)
				case "/chat.postMessage":
					assert.Empty(t, r.FormValue("markdown_text"))
					assert.Equal(t, tc.thread, r.FormValue("thread_ts"))
					blocks = r.FormValue("blocks")
					fmt.Fprint(w, `{"ok":true,"ts":"2.0"}`)
				case "/reactions.get":
					assert.Equal(t, tc.channel, r.FormValue("channel"))
					assert.Equal(t, "2.0", r.FormValue("timestamp"))
					if updates == 1 {
						select {
						case <-allAcked:
						case <-time.After(time.Second):
							t.Error("a slower Slack read blocked the next ack")
						}
					}
					fmt.Fprintf(w, `{"ok":true,"type":"message","message":{"user":"USELF","ts":"2.0","thread_ts":%q,"blocks":%s}}`, tc.thread, blocks)
				case "/chat.update":
					updates++
					assert.Equal(t, tc.channel, r.FormValue("channel"))
					assert.Equal(t, "2.0", r.FormValue("ts"))
					blocks = r.FormValue("blocks")
					fmt.Fprint(w, `{"ok":true}`)
				default:
					t.Errorf("unexpected %s", r.URL.Path)
				}
			}, false)
			args := map[string]any{"channel": tc.channel, "text": "Next?", "choices": []string{"Review", "Wait"}}
			if tc.thread != "" {
				args["thread_ts"] = tc.thread
			}
			invoke(t, a, "slack_send", args)
			require.JSONEq(t, `[{"type":"markdown","text":"Next?"},`+buttons+`]`, blocks)
			var images string
			if tc.thread != "" {
				images = `{"type":"image","slack_file":{"id":"F1","url":"https://example.test/1"},"alt_text":"one"},{"type":"image","slack_file":{"id":"F2"},"alt_text":"two"},`
				blocks = `[` + images + buttons + `]`
			}
			edit := map[string]string{"channel": tc.channel, "timestamp": "2.0", "text": "**Next?**"}
			invoke(t, a, "slack_edit", edit)
			require.JSONEq(t, `[{"type":"markdown","text":"**Next?**"},`+images+buttons+`]`, blocks)
			stream := make(chan socketmode.Event, 4)
			a.socketEvents = stream
			a.runSocket = func(ctx context.Context) error { <-ctx.Done(); return nil }
			a.ack = func(_ context.Context, id string, _ any) error {
				assert.Equal(t, fmt.Sprint(acks.Add(1)), id)
				if acks.Load() == 4 {
					close(allAcked)
				}
				return nil
			}
			for i, user := range []string{"OTHER", "DENIED", "MEMBER", "STALE"} {
				raw := fmt.Sprintf(`{"type":"block_actions","user":{"id":%q},"channel":{"id":%q},"message":{"ts":"2.0","blocks":%s},"actions":[{"block_id":"noctiluca_choices","type":"button","action_id":"1","value":"Wait"}]}`, user, tc.channel, blocks)
				if i == 0 {
					raw = strings.ReplaceAll(raw, "noctiluca_choices", "unrelated")
				}
				var cb sdk.InteractionCallback
				require.NoError(t, json.Unmarshal([]byte(raw), &cb))
				stream <- socketmode.Event{Type: socketmode.EventTypeInteractive, Data: cb, Request: &socketmode.Request{EnvelopeID: fmt.Sprint(i + 1)}}
			}
			close(stream)
			var users []string
			err := a.Start(t.Context(), func(_ context.Context, e domain.InboundEvent) error {
				users = append(users, e.Sender.ID)
				assert.EqualValues(t, 4, acks.Load())
				assert.Equal(t, domain.SenderHuman, e.Sender.Kind)
				assert.Equal(t, domain.InboundEventMessage, e.Kind)
				assert.Equal(t, "slack:choice:"+tc.channel+":2.0", e.SourceKey)
				assert.Equal(t, domain.NewConversationRef("slack", tc.channel, tc.wantThread), e.Conversation)
				assert.Equal(t, domain.NewConversationRef("slack", tc.channel, ""), e.Parent)
				assert.Equal(t, tc.channel == "D1", e.Direct)
				assert.False(t, e.MentionsMe)
				assert.NotEqual(t, e.MessageRef, e.Conversation)
				info := a.SourceInfo(t.Context(), e, false)
				assert.Equal(t, "slack: channel="+tc.channel+" thread_ts="+tc.wantThread+" timestamp=2.0", info.Location)
				assert.Equal(t, `<@`+e.Sender.ID+`> clicked "Wait" on message 2.0.`, e.Text)
				*e.Accepted = e.Sender.ID == "MEMBER"
				return nil
			})
			require.ErrorContains(t, err, "stream closed")
			require.EqualValues(t, 4, acks.Load())
			require.Equal(t, []string{"DENIED", "MEMBER"}, users)
			require.Equal(t, 2, updates)
			const chosen = `{"type":"context","block_id":"noctiluca_chosen","elements":[{"type":"mrkdwn","text":"<@MEMBER> chose","verbatim":true},{"type":"plain_text","text":"Wait","emoji":false}]}`
			require.JSONEq(t, `[{"type":"markdown","text":"**Next?**"},`+images+chosen+`]`, blocks)
			var resolved sdk.Blocks
			require.NoError(t, json.Unmarshal([]byte(blocks), &resolved))
			require.Contains(t, messageBodyText("", resolved), "**Next?**")
			edit["text"] = "Done"
			invoke(t, a, "slack_edit", edit)
			require.JSONEq(t, `[{"type":"markdown","text":"Done"},`+images+chosen+`]`, blocks)
		})
	}
}
