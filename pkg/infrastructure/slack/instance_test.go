package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
	"github.com/stretchr/testify/require"
)

func TestInstanceReferencesAndTools(t *testing.T) {
	const name = "support_2"
	a := apiInstance(t, name, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		switch r.URL.Path {
		case "/conversations.open":
			fmt.Fprint(w, `{"ok":true,"channel":{"id":"D1"}}`)
		case "/chat.postMessage":
			require.Equal(t, "C1", r.Form.Get("channel"))
			require.Equal(t, "1.2", r.Form.Get("thread_ts"))
			fmt.Fprint(w, `{"ok":true,"ts":"2.3"}`)
		case "/conversations.replies":
			fmt.Fprint(w, `{"ok":true,"messages":[{"user":"USELF","ts":"1.2","text":"root"}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}, false)
	ref := domain.ConversationRef(name + ":C1:1.2")
	_, err := a.Send(t.Context(), ref, domain.OutboundMessage{Text: "hello"})
	require.NoError(t, err)
	_, err = a.Send(t.Context(), "other:C1:1.2", domain.OutboundMessage{})
	require.ErrorContains(t, err, "invalid Slack conversation reference")
	dm, err := a.DirectMessage(t.Context(), "U1")
	require.NoError(t, err)
	require.Equal(t, domain.ConversationRef(name+":D1:"), dm)
	a.selfUser = "USELF"
	var filtered domain.ConversationRef
	a.SetConversationFilter(func(ref domain.ConversationRef) bool { filtered = ref; return true })
	event, ok := a.inbound(t.Context(), &slackevents.MessageEvent{Channel: "C1", User: "U1", TimeStamp: "2.3", ThreadTimeStamp: "1.2"})
	require.True(t, ok)
	require.Equal(t, ref, event.Conversation)
	require.Equal(t, domain.ConversationRef(name+":C1:"), event.Parent)
	require.Equal(t, event.Parent, filtered)
	require.Equal(t, domain.ConversationRef(name+":C1:2.3"), event.MessageRef)
	require.Equal(t, name+":m:C1:2.3", event.SourceKey)
	a.SetConversationFilter(func(domain.ConversationRef) bool { return false })
	reaction, ok := a.inbound(t.Context(), &slackevents.ReactionAddedEvent{User: "U1", ItemUser: "USELF", Reaction: "eyes", Item: slackevents.Item{Type: "message", Channel: "C1", Timestamp: "3.4"}})
	require.True(t, ok)
	require.Equal(t, domain.InboundEventReaction, reaction.Kind)
	require.Equal(t, domain.ConversationRef(name+":C1:"), reaction.Conversation)
	require.Equal(t, domain.ConversationRef(name+":C1:3.4"), reaction.MessageRef)
	require.Empty(t, reaction.Parent)
	require.Equal(t, "U1", reaction.Sender.ID)
	require.Contains(t, reaction.Text, "eyes")
	tools := a.Tools()
	suffixes := []string{"read", "search", "download_file", "react", "set_status", "update_status", "send", "edit"}
	require.Len(t, tools, len(suffixes))
	for i, suffix := range suffixes {
		require.Equal(t, name+"_"+suffix, tools[i].Name)
	}
	edit := tools[len(tools)-1]
	require.Equal(t, `Rewrite a message that you posted as clean final text that reads as if first posted. Instead of text, set broadcast to also show your thread reply in the channel.`, edit.Description)
	require.JSONEq(t, `{
		"type":"object",
		"properties":{
			"channel":{"type":"string","minLength":1},
			"timestamp":{"type":"string","minLength":1},
			"text":{"type":"string","minLength":1},
			"broadcast":{"type":"boolean"}
		},
		"required":["channel","timestamp"],
		"additionalProperties":false
	}`, string(edit.InputSchema))
	a.owner = "U1"
	notes := a.ToolNotes(t.Context())
	require.Contains(t, notes, "Owner DM: use support_2_send with channel=D1 and no thread_ts.")
	require.Contains(t, notes, "for work, start a thread by setting thread_ts to its timestamp")
	require.Contains(t, notes, "Write support_2_send and support_2_edit text in the Markdown that support_2_send describes")
	require.Contains(t, namedTool(t, a, "support_2_send").Description, "@handle or with a <@U…|name> copied from an input")
	require.Contains(t, notes, "Before an answer uses any tool besides support_2_send and support_2_edit, call support_2_set_status.")
	status := namedTool(t, a, "support_2_set_status").Description
	require.Contains(t, status, "the thread_ts that support_2_send will use")
	require.Contains(t, status, "omit thread_ts and pass the input timestamp")
	require.Contains(t, status, `clear it with status="" if you decide not to answer`)
}

func TestInstanceSocketSourceKeys(t *testing.T) {
	const name = "support_2"
	a := apiInstance(t, name, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth.test":
			fmt.Fprint(w, `{"ok":true,"user_id":"USELF","bot_id":"BSELF"}`)
		case "/users.info":
			fmt.Fprint(w, `{"ok":true,"user":{"id":"U1","is_bot":false}}`)
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
		}
	}, false)
	stream := make(chan socketmode.Event)
	acks := make(chan string, 1)
	a.socketEvents = stream
	a.runSocket = func(ctx context.Context) error { <-ctx.Done(); return nil }
	a.ack = func(_ context.Context, id string, _ any) error { acks <- id; return nil }
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	events := make(chan domain.InboundEvent, 1)
	done := make(chan error, 1)
	go func() {
		done <- a.Start(ctx, func(_ context.Context, event domain.InboundEvent) error { events <- event; return nil })
	}()
	defer func() { cancel(); require.NoError(t, <-done) }()
	for _, tc := range []struct{ event, eventID, want string }{
		{`{"type":"message","channel":"D1","user":"U1","ts":"1.2"}`, "event-id", "m:D1:1.2"},
		{`{"type":"reaction_added","user":"U1","reaction":"eyes","item":{"type":"message","channel":"D1","ts":"1.2"}}`, "reaction-id", "reaction-id"},
		{`{"type":"reaction_added","user":"U1","reaction":"eyes","item":{"type":"message","channel":"D1","ts":"1.2"}}`, "", "envelope-id"},
		{`{"type":"message","channel":"D1","user":"USELF","ts":"1.2"}`, "dropped-id", ""},
	} {
		payload, err := slackevents.ParseEvent(json.RawMessage(fmt.Sprintf(`{"type":"event_callback","event_id":%q,"event":%s}`, tc.eventID, tc.event)), slackevents.OptionNoVerifyToken())
		require.NoError(t, err)
		select {
		case stream <- socketmode.Event{Type: socketmode.EventTypeEventsAPI, Data: payload, Request: &socketmode.Request{EnvelopeID: "envelope-id"}}:
		case <-ctx.Done():
			t.Fatal("socket did not start")
		}
		select {
		case id := <-acks:
			require.Equal(t, "envelope-id", id)
		case <-ctx.Done():
			t.Fatal("event was not acknowledged")
		}
		if tc.want == "" {
			require.Empty(t, events)
			continue
		}
		select {
		case event := <-events:
			require.Equal(t, name+":"+tc.want, event.SourceKey)
			require.Equal(t, domain.ConversationRef(name+":D1:"), event.Conversation)
			require.Equal(t, domain.ConversationRef(name+":D1:1.2"), event.MessageRef)
		case <-ctx.Done():
			t.Fatal("event was not delivered")
		}
	}
}
