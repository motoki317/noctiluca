package discord

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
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

func testAdapter(t *testing.T, config Config, handle func(http.ResponseWriter, *http.Request) bool) *adapter {
	t.Helper()
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "events.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bot fake-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if handle != nil && handle(w, r) {
			return
		}
		switch {
		case r.URL.Path == "/guilds/500/members/200":
			writeJSON(t, w, sdk.Member{User: sdk.User{ID: 200, Username: "reader"}})
		case r.URL.Path == "/guilds/500/channels":
			writeJSON(t, w, []any{})
		case r.URL.Path == "/guilds/500/roles/500":
			writeJSON(t, w, sdk.Role{ID: 500, Permissions: sdk.PermissionViewChannel})
		case r.URL.Path == "/users/@me/channels":
			writeJSON(t, w, map[string]any{"id": "900", "type": 1})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			writeJSON(t, w, []any{})
		case strings.HasPrefix(r.URL.Path, "/channels/"):
			id := strings.TrimPrefix(r.URL.Path, "/channels/")
			typ := 0
			if id == "900" {
				typ = 1
			}
			writeJSON(t, w, map[string]any{"id": id, "type": typ, "name": "room", "guild_id": "500"})
		case strings.HasPrefix(r.URL.Path, "/users/"):
			writeJSON(t, w, map[string]any{"id": strings.TrimPrefix(r.URL.Path, "/users/"), "username": "reader"})
		default:
			t.Errorf("unexpected REST request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	config.Token = "fake-token"
	config.Owner = "200"
	a, err := newAdapter("chat", config, storedHistory{repository.NewEventRepository(db), repository.NewInboxRepository(db)}, rest.WithURL(server.URL), rest.WithHTTPClient(server.Client()))
	require.NoError(t, err)
	a.self.Store(100)
	t.Cleanup(func() { require.NoError(t, a.Shutdown(context.Background())) })
	return a
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	require.NoError(t, json.NewEncoder(w).Encode(value))
}
func message(id, channel snowflake.ID) sdk.Message {
	return sdk.Message{ID: id, ChannelID: channel, Author: sdk.User{ID: 200, Username: "reader"}, Content: "hello", CreatedAt: time.Now().UTC()}
}

func seedConversations(t *testing.T, a *adapter, channels ...string) {
	t.Helper()
	for _, channel := range channels {
		accepted := true
		save(t, a, domain.InboundEvent{
			Kind: domain.InboundEventMessage, Conversation: domain.NewConversationRef(a.name, channel, ""), Accepted: &accepted,
			Sender: domain.Sender{ID: "200", Kind: domain.SenderHuman}, Text: "stored message", ReceivedAt: time.Now().Add(-25 * time.Hour),
		})
	}
}

func TestMessagesAndThreadParticipation(t *testing.T) {
	for _, mode := range []string{"mention", "reply", "thread starter", "own"} {
		t.Run(mode, func(t *testing.T) {
			a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == "/channels/300" {
					writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400", "guild_id": "500", "owner_id": "201"})
					return true
				}
				return false
			})
			m := message(600, 300)
			if mode == "reply" {
				m.Type = sdk.MessageTypeReply
				m.ChannelID = 400
			}
			if mode == "thread starter" {
				m.Type, m.Content = sdk.MessageTypeThreadStarterMessage, ""
			}
			if mode == "own" {
				m.ChannelID = 400
			}
			if mode == "mention" {
				m.Mentions = []sdk.User{{ID: 100}}
			}
			if mode == "own" {
				m.Author.ID = 100
			}
			if mode != "thread starter" {
				m.Attachments = []sdk.Attachment{{ID: 700, Filename: "txt.txt", Title: new("見積書.txt")}}
			}
			e, err := a.message(t.Context(), m, false)
			require.NoError(t, err)
			if mode == "own" || mode == "thread starter" {
				require.Nil(t, e)
				return
			}
			require.NotNil(t, e)
			assert.Equal(t, "chat:m:600", e.SourceKey)
			assert.Equal(t, domain.NewConversationRef("chat", m.ChannelID.String(), "600"), e.MessageRef)
			assert.False(t, e.Direct)
			assert.Equal(t, mode == "mention", e.MentionsMe)
			if m.ChannelID == 300 {
				assert.Equal(t, domain.ConversationRef("chat:400:300"), e.Conversation)
				assert.Equal(t, domain.ConversationRef("chat:400:"), e.Parent)
			}
			assert.Equal(t, fmt.Sprintf("chat:%s:600:700", m.ChannelID), e.Attachments[0].Ref)
			assert.Equal(t, "見積書.txt.txt", e.Attachments[0].Name)
		})
	}
}

func TestEditsDeletesAndReactions(t *testing.T) {
	updated := message(600, 400)
	at := time.Now().UTC()
	updated.EditedTimestamp = &at
	updated.Content = "edited"
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/channels/400/messages/600" {
			writeJSON(t, w, updated)
			return true
		}
		return false
	})
	var events []domain.InboundEvent
	consume := func(_ context.Context, e domain.InboundEvent) error {
		events = append(events, e)
		save(t, a, e)
		return nil
	}
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageUpdate{Message: sdk.Message{ID: 600, ChannelID: 400}}, consume))
	old := at.Add(-domain.Retention - time.Minute)
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageUpdate{Message: sdk.Message{ID: 600, ChannelID: 400, EditedTimestamp: &old}}, consume))
	require.Empty(t, events, "the inbox no longer recognizes an edit that is older than the retention")
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageUpdate{Message: sdk.Message{ID: 600, ChannelID: 400, EditedTimestamp: &at}}, consume))
	require.Len(t, events, 1)
	assert.Equal(t, domain.InboundEventMessageEdited, events[0].Kind)
	assert.Equal(t, "edited", events[0].Text)
	assert.Equal(t, "chat:e:600:"+at.Format(time.RFC3339Nano), events[0].SourceKey)
	for _, emoji := range []string{"👍", "dislike"} {
		self := snowflake.ID(100)
		e := gateway.EventMessageReactionAdd{UserID: 201, ChannelID: 400, MessageID: 600, MessageAuthorID: &self, Emoji: sdk.PartialEmoji{Name: &emoji}}
		want := emoji
		if emoji == "dislike" {
			e.Emoji.ID = new(snowflake.ID(700))
			want += ":700"
		}
		require.NoError(t, a.dispatch(t.Context(), e, consume))
		assert.Equal(t, domain.InboundEventReaction, events[len(events)-1].Kind)
		assert.Contains(t, events[len(events)-1].Text, want)
		self = 200
		before := len(events)
		require.NoError(t, a.dispatch(t.Context(), e, consume))
		assert.Len(t, events, before)
	}
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageDeleteBulk{ChannelID: 400, IDs: []snowflake.ID{600, 601}}, consume))
	last := events[len(events)-1]
	assert.Equal(t, domain.InboundEventMessageEdited, last.Kind)
	assert.True(t, last.Deleted)
	assert.Empty(t, last.Text)
	assert.Equal(t, "200", last.Sender.ID)
	assert.Equal(t, "chat:d:600", last.SourceKey)
	a.SetConversationFilter(func(domain.ConversationRef) bool { return false })
	self := snowflake.ID(100)
	emoji := "x"
	before := len(events)
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageReactionAdd{UserID: 201, ChannelID: 400, MessageID: 600, MessageAuthorID: &self, Emoji: sdk.PartialEmoji{Name: &emoji}}, consume))
	assert.Len(t, events, before)
}

func TestBackfillCursorCapsAndKeys(t *testing.T) {
	now := time.Now().UTC()
	var pages int
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/channels/400/messages" {
			return false
		}
		pages++
		assert.Equal(t, "100", r.URL.Query().Get("limit"))
		offset := 0
		if r.URL.Query().Get("before") != "" {
			offset = 100
		}
		var ms []sdk.Message
		for i := 0; i < 100; i++ {
			at := now.Add(-time.Duration(offset+i) * time.Minute)
			m := message(snowflake.New(at), 400)
			m.CreatedAt = at
			ms = append(ms, m)
		}
		writeJSON(t, w, ms)
		return true
	})
	seedConversations(t, a, "400", "400")
	var got []domain.InboundEvent
	consume := func(_ context.Context, e domain.InboundEvent) error { got = append(got, e); return nil }
	require.NoError(t, a.backfill(t.Context(), consume))
	require.Len(t, got, 200)
	assert.Equal(t, 2, pages)
	assert.True(t, got[0].ReceivedAt.Before(got[199].ReceivedAt))
	live, err := a.message(t.Context(), message(snowflake.New(now), 400), false)
	require.NoError(t, err)
	assert.Equal(t, live.SourceKey, got[199].SourceKey)
	save(t, a, got[198])
	got = nil
	pages = 0
	require.NoError(t, a.backfill(t.Context(), consume))
	assert.Len(t, got, 2)
	assert.Equal(t, 2, pages)
	stop := errors.New("inbox unavailable")
	require.ErrorIs(t, a.backfill(t.Context(), func(context.Context, domain.InboundEvent) error { return stop }), stop)
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(10 * time.Second):
		t.Fatal("timed out")
		var zero T
		return zero
	}
}

func TestShutdownJoinsConsumption(t *testing.T) {
	a := testAdapter(t, Config{}, nil)
	listeners := make(chan gateway.EventHandlerFunc, 1)
	closed := make(chan struct{})
	a.createGateway = func(_ string, listener gateway.EventHandlerFunc, _ gateway.CloseHandlerFunc, _ ...gateway.ConfigOpt) gateway.Gateway {
		listeners <- listener
		return &stubGateway{onClose: func() { close(closed) }}
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- a.Start(t.Context(), func(ctx context.Context, _ domain.InboundEvent) error {
			close(entered)
			<-ctx.Done()
			<-release
			return nil
		})
	}()
	listener := receive(t, listeners)
	listener(nil, gateway.EventTypeMessageCreate, 1, gateway.EventMessageCreate{Message: message(600, 400)})
	receive(t, entered)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, a.Shutdown(ctx), context.DeadlineExceeded)
	receive(t, closed)
	close(release)
	require.NoError(t, a.Shutdown(t.Context()))
	require.NoError(t, receive(t, done))
	require.Error(t, a.Start(t.Context(), func(context.Context, domain.InboundEvent) error { t.Fatal("consume after shutdown"); return nil }))
}

func TestGatewayStartShutdown(t *testing.T) {
	a := testAdapter(t, Config{}, nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		require.NoError(t, err)
		defer conn.Close()
		require.NoError(t, conn.WriteJSON(map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{
			"v": 10, "session_id": "fake", "user": map[string]any{"id": "100", "username": "fake", "bot": true}, "guilds": []any{},
		}}))
		require.NoError(t, conn.WriteJSON(map[string]any{"op": 0, "s": 2, "t": "MESSAGE_CREATE", "d": message(600, 400)}))
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	a.createGateway = func(token string, listener gateway.EventHandlerFunc, closed gateway.CloseHandlerFunc, opts ...gateway.ConfigOpt) gateway.Gateway {
		opts = append(opts, gateway.WithURL("ws"+strings.TrimPrefix(server.URL, "http")), gateway.WithCompression(gateway.CompressionNone))
		return gateway.New(token, listener, closed, opts...)
	}
	consumed := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- a.Start(t.Context(), func(context.Context, domain.InboundEvent) error { consumed <- struct{}{}; return nil })
	}()
	receive(t, consumed)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	require.NoError(t, a.Shutdown(ctx))
	require.NoError(t, receive(t, done))
}

type stubGateway struct {
	gateway.Gateway
	openErr error
	onOpen  func(context.Context) error
	status  func() gateway.Status
	onClose func()
}

func (s *stubGateway) Open(ctx context.Context) error {
	if s.onOpen != nil {
		return s.onOpen(ctx)
	}
	return s.openErr
}
func (s *stubGateway) Status() gateway.Status {
	if s.status != nil {
		return s.status()
	}
	return gateway.StatusReady
}
func (s *stubGateway) Close(context.Context) {
	if s.onClose != nil {
		s.onClose()
	}
}

func TestLiveAndBackfillShareEditKey(t *testing.T) {
	m := message(600, 400)
	edit := m.CreatedAt.Add(time.Second)
	m.EditedTimestamp = &edit
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/channels/400/messages":
			writeJSON(t, w, []sdk.Message{m})
			return true
		case "/channels/400/messages/600":
			writeJSON(t, w, m)
			return true
		}
		return false
	})
	var live domain.InboundEvent
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageUpdate{Message: m}, func(_ context.Context, e domain.InboundEvent) error {
		live = e
		return nil
	}))
	events, err := a.backfillChannel(t.Context(), "chat:400:")
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.NotEmpty(t, live.SourceKey)
	assert.Equal(t, live.SourceKey, events[1].SourceKey)
}

func TestBackfillOrdersEditsByReceivedAt(t *testing.T) {
	now := time.Now().UTC()
	first := message(snowflake.New(now.Add(-3*time.Minute)), 400)
	first.CreatedAt = now.Add(-3 * time.Minute)
	editedAt := now.Add(-1 * time.Minute)
	first.EditedTimestamp = &editedAt
	second := message(snowflake.New(now.Add(-2*time.Minute)), 400)
	second.CreatedAt = now.Add(-2 * time.Minute)
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/channels/400/messages" {
			return false
		}
		writeJSON(t, w, []sdk.Message{second, first})
		return true
	})
	events, err := a.backfillChannel(t.Context(), "chat:400:")
	require.NoError(t, err)
	require.Len(t, events, 3)
	assert.Equal(t, domain.InboundEventMessage, events[0].Kind)
	assert.True(t, events[0].ReceivedAt.Equal(first.CreatedAt))
	assert.Equal(t, domain.InboundEventMessage, events[1].Kind)
	assert.True(t, events[1].ReceivedAt.Equal(second.CreatedAt))
	assert.Equal(t, domain.InboundEventMessageEdited, events[2].Kind)
	assert.True(t, events[2].ReceivedAt.Equal(editedAt))
}

func TestEmbedsAndForwardsAsText(t *testing.T) {
	alert := sdk.Embed{
		Type: sdk.EmbedTypeRich, Author: &sdk.EmbedAuthor{Name: "Monitor"}, Title: "High error rate", Description: "5% of requests fail",
		Fields: []sdk.EmbedField{{Name: "service", Value: "web"}}, Footer: &sdk.EmbedFooter{Text: "rule 7"},
	}
	const alertText = "Monitor\nHigh error rate\n5% of requests fail\nservice: web\nrule 7"
	for _, tc := range []struct {
		name, want string
		edit       func(*sdk.Message)
	}{
		{"components", "Report\nReady", func(m *sdk.Message) {
			m.Content = ""
			m.Flags = sdk.MessageFlagIsComponentsV2
			m.Components = []sdk.LayoutComponent{sdk.NewContainer(sdk.NewTextDisplay("Report"), sdk.NewSection(sdk.NewTextDisplay("Ready")))}
		}},
		{"stickers", "[sticker] Wave\n[sticker] Cheer", func(m *sdk.Message) {
			m.Content = ""
			m.StickerItems = []sdk.MessageSticker{{Name: "Wave"}, {Name: "Cheer"}}
		}},
		{"poll", "[poll] Which day?", func(m *sdk.Message) {
			m.Content = ""
			m.Poll = &sdk.Poll{Question: sdk.PollMedia{Text: new("Which day?")}}
		}},
		{"alert", alertText, func(m *sdk.Message) { m.Content, m.Embeds = "", []sdk.Embed{alert} }},
		{"content and alert", "hello\n" + alertText, func(m *sdk.Message) { m.Embeds = []sdk.Embed{alert} }},
		{"forward", "original\n" + alertText + "\nMore", func(m *sdk.Message) {
			m.Content = ""
			m.MessageSnapshots = []sdk.MessageSnapshot{{Message: sdk.PartialMessage{Content: "original", Embeds: []sdk.Embed{alert}, Components: []sdk.LayoutComponent{sdk.NewTextDisplay("More")}}}}
		}},
		{"link preview", "hello", func(m *sdk.Message) {
			m.Embeds = []sdk.Embed{{Type: sdk.EmbedTypeArticle, Title: "Page", Description: "Summary"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := message(600, 400)
			tc.edit(&m)
			a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/channels/400/messages":
					writeJSON(t, w, []sdk.Message{m})
				case "/channels/400/messages/600":
					writeJSON(t, w, m)
				case "/guilds/500/messages/search":
					writeJSON(t, w, map[string]any{"total_results": 1, "messages": [][]sdk.Message{{m}}})
				default:
					return false
				}
				return true
			})
			var got []string
			require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageCreate{Message: m}, func(_ context.Context, e domain.InboundEvent) error {
				got = append(got, e.Text)
				return nil
			}))
			for tool, args := range map[string]map[string]any{"read": {"channel": "400"}, "search": {"channel": "400", "query": "error"}} {
				raw, err := callTool(t, a, tool, args)
				require.NoError(t, err)
				var result struct{ Messages []messageView }
				require.NoError(t, json.Unmarshal(raw, &result))
				require.Len(t, result.Messages, 1)
				got = append(got, result.Messages[0].Text)
			}
			got = append(got, a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: "chat:400:600"}, true).ThreadText)
			assert.Equal(t, []string{tc.want, tc.want, tc.want, tc.want}, got)
		})
	}
}

func TestMessageNamesAndReply(t *testing.T) {
	lookups := 0
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/guilds/500/members/200":
			t.Error("gateway author needs no lookup")
			return false
		case "/guilds/500/members/202":
			w.WriteHeader(404)
			writeJSON(t, w, map[string]int{"code": 10007})
		case "/channels/401":
			writeJSON(t, w, map[string]any{"id": "401", "type": 0, "guild_id": "501"})
		case "/guilds/501/members/201":
			writeJSON(t, w, sdk.Member{User: sdk.User{ID: 201, Username: "helper"}, Nick: new("Other")})
		case "/guilds/500/members/201":
			lookups++
			writeJSON(t, w, sdk.Member{User: sdk.User{ID: 201, Username: "helper", GlobalName: new("Helper")}})
		case "/guilds/500/roles/700":
			writeJSON(t, w, sdk.Role{ID: 700, Name: "team"})
		case "/channels/400/messages":
			writeJSON(t, w, []sdk.Message{message(599, 400)})
		case "/channels/400/messages/300":
			w.WriteHeader(404)
			writeJSON(t, w, map[string]int{"code": 10008})
		case "/channels/300":
			writeJSON(t, w, map[string]any{"id": "300", "type": 11, "name": "Discussion", "parent_id": "400"})
		default:
			return false
		}
		return true
	})
	var e domain.InboundEvent
	deliver := func(m sdk.Message) {
		require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageCreate{Message: m}, func(_ context.Context, event domain.InboundEvent) error { e = event; return nil }))
	}
	m := message(600, 400)
	m.GuildID = new(snowflake.ID(500))
	deliver(m)
	m.Member = &sdk.Member{Nick: new("<N|ick>\n")}
	m.Content = "<@!201> <#400> <@&700> <@201> <@202>"
	m.Type = sdk.MessageTypeReply
	root := message(599, 400)
	root.Author.ID = 201
	root.Content = "First\nline"
	m.ReferencedMessage = &root
	deliver(m)
	assert.Equal(t, "<@200|Nick>", a.SourceInfo(t.Context(), e, false).Sender)
	assert.Contains(t, e.Text, "<@201|Helper> <#400|room> <@&700|team> <@201|Helper> <@202>")
	first, _, _ := strings.Cut(e.Text, "\n")
	for _, s := range []string{"599", "<@201|Helper>", "First line"} {
		assert.Contains(t, first, s)
	}
	assert.Equal(t, 1, lookups)
	hook := message(601, 400)
	hook.GuildID = m.GuildID
	hook.WebhookID = &hook.Author.ID
	hook.Author.Username = "Alerts"
	deliver(hook)
	assert.Equal(t, "Alerts (webhook)", a.SourceInfo(t.Context(), e, false).Sender)
	raw, err := callTool(t, a, "read", map[string]string{"channel": "400"})
	require.NoError(t, err)
	var page struct{ Messages []struct{ User string } }
	require.NoError(t, json.Unmarshal(raw, &page))
	assert.Equal(t, "<@200|Nick>", page.Messages[0].User)
	assert.Equal(t, "Discussion", a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: "chat:400:300"}, true).ThreadText)
	m.ChannelID = 401
	m.GuildID = new(snowflake.ID(501))
	m.ReferencedMessage = nil
	m.Content = "<@201>"
	deliver(m)
	assert.Equal(t, "<@201|Other>", e.Text)
}
