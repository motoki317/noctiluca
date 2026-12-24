package discord

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

func TestBackfillStoredConversations(t *testing.T) {
	reads := make(map[string]int)
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/channels/901":
			writeJSON(t, w, map[string]any{"id": "901", "type": 1})
		case "/channels/400/messages":
			reads["400"]++
			writeJSON(t, w, []sdk.Message{message(600, 400)})
		case "/channels/900/messages":
			reads["900"]++
			writeJSON(t, w, []sdk.Message{message(700, 900)})
		case "/channels/901/messages":
			reads["901"]++
			writeJSON(t, w, []sdk.Message{message(701, 901)})
		default:
			return false
		}
		return true
	})
	seedConversations(t, a, "400", "900", "901")
	got := make(map[domain.ConversationRef]bool)
	var order []domain.ConversationRef
	require.NoError(t, a.backfill(t.Context(), func(_ context.Context, event domain.InboundEvent) error {
		order = append(order, event.Conversation)
		got[event.Conversation] = event.Direct
		return nil
	}))
	require.Equal(t, map[domain.ConversationRef]bool{"chat:400:": false, "chat:900:": true, "chat:901:": true}, got)
	require.Equal(t, domain.ConversationRef("chat:900:"), order[0])
	require.Len(t, reads, 3)
	for channel, count := range reads {
		require.Equal(t, 1, count, channel)
	}
}

type conversationListFailure struct{ domain.EventRepository }

func (conversationListFailure) ListConversations(context.Context, string) ([]domain.Conversation, error) {
	return nil, errors.New("private message fake-token")
}

func TestBackfillListFailureStillIncludesOwner(t *testing.T) {
	logs := captureWarnings(t)
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/channels/900/messages" {
			return false
		}
		writeJSON(t, w, []sdk.Message{message(700, 900)})
		return true
	})
	a.history = conversationListFailure{a.history}
	var got []domain.InboundEvent
	require.NoError(t, a.backfill(t.Context(), func(_ context.Context, event domain.InboundEvent) error {
		got = append(got, event)
		return nil
	}))
	require.Len(t, got, 1)
	require.Equal(t, domain.ConversationRef("chat:900:"), got[0].Conversation)
	require.True(t, got[0].Direct)
	require.NotContains(t, logs.String(), "private message")
	require.NotContains(t, logs.String(), "fake-token")
}

func TestBackfillRetriesTransientReadFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reads := 0
		client := rest.NewClient("fake-token", rest.WithRateLimiter(rest.NewNoopRateLimiter()), rest.WithHTTPClient(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			switch {
			case !strings.HasSuffix(r.URL.Path, "/messages"):
				writeJSON(t, w, map[string]any{"id": "900", "type": 1})
			case reads == 0:
				reads++
				return nil, &net.OpError{Op: "dial", Err: errors.New("network unreachable")}
			case reads == 1:
				reads++
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				writeJSON(t, w, []sdk.Message{message(700, 900)})
			}
			return w.Result(), nil
		})}))
		a := &adapter{name: "chat", ownerID: 200, history: emptyHistory{}, api: rest.New(client), locations: make(map[snowflake.ID]channelLocation)}
		var got []string
		require.NoError(t, a.backfill(t.Context(), func(_ context.Context, event domain.InboundEvent) error {
			got = append(got, event.SourceKey)
			return nil
		}))
		require.Equal(t, []string{"chat:m:700"}, got)
	})
}

type emptyHistory struct{ domain.EventRepository }

func (emptyHistory) ListConversations(context.Context, string) ([]domain.Conversation, error) {
	return nil, nil
}

func (emptyHistory) ListThreads(context.Context, string, time.Time) ([]domain.ConversationRef, error) {
	return nil, nil
}

func (emptyHistory) LatestMessageTime(context.Context, domain.ConversationRef) (time.Time, error) {
	return time.Time{}, nil
}

type threadHistory struct{ emptyHistory }

func (threadHistory) ListThreads(context.Context, string, time.Time) ([]domain.ConversationRef, error) {
	return []domain.ConversationRef{"chat:400:300"}, nil
}

func (threadHistory) ListOutbound(context.Context, domain.ConversationRef, int) ([]domain.SentMessage, error) {
	return nil, nil
}

func TestBackfillRetriesTransientThreadLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lookups := 0
		client := rest.NewClient("fake-token", rest.WithRateLimiter(rest.NewNoopRateLimiter()), rest.WithHTTPClient(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			switch {
			case strings.HasSuffix(r.URL.Path, "/channels/300/messages"):
				writeJSON(t, w, []sdk.Message{message(600, 300)})
			case strings.HasSuffix(r.URL.Path, "/messages"):
				writeJSON(t, w, []sdk.Message{})
			case strings.HasSuffix(r.URL.Path, "/channels/300"):
				if lookups++; lookups == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
				} else {
					writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400", "owner_id": "100"})
				}
			default:
				writeJSON(t, w, map[string]any{"id": "900", "type": 1})
			}
			return w.Result(), nil
		})}))
		a := &adapter{name: "chat", ownerID: 200, history: threadHistory{}, api: rest.New(client), locations: make(map[snowflake.ID]channelLocation), joinedThreads: make(map[snowflake.ID]bool)}
		a.self.Store(100)
		var got []string
		require.NoError(t, a.backfill(t.Context(), func(_ context.Context, event domain.InboundEvent) error {
			got = append(got, event.SourceKey)
			return nil
		}))
		require.Equal(t, []string{"chat:m:600"}, got)
	})
}

func TestBackfillThreads(t *testing.T) {
	now := time.Now().UTC()
	at := func(minutes int) time.Time { return now.Add(time.Duration(minutes-60) * time.Minute) }
	for _, tc := range []struct {
		name     string
		inbound  []int
		outbound []int
		want     []string
	}{
		{"no stored reply", nil, []int{10, 30}, []string{"chat:m:20", "chat:m:40"}},
		{"reply before the last send", []int{5}, []int{10, 30}, []string{"chat:m:5", "chat:m:20", "chat:m:40"}},
		{"no recent send", []int{5}, []int{-24 * 60}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/channels/300":
					writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400", "owner_id": "100"})
				case "/channels/300/messages":
					var page []sdk.Message
					for _, minute := range []int{40, 30, 20, 10, 5, 1} {
						m := message(snowflake.ID(minute), 300)
						m.CreatedAt = at(minute)
						if minute == 10 || minute == 30 {
							m.Author.ID = 100
						}
						page = append(page, m)
					}
					writeJSON(t, w, page)
				default:
					return false
				}
				return true
			})
			for _, minute := range tc.inbound {
				save(t, a, domain.InboundEvent{
					Kind: domain.InboundEventMessage, Conversation: "chat:400:300", Parent: "chat:400:", Sender: domain.Sender{ID: "200", Kind: domain.SenderHuman}, ReceivedAt: at(minute),
				})
			}
			for _, minute := range tc.outbound {
				require.NoError(t, a.history.SaveOutbound(t.Context(), domain.SentMessage{ID: "1", Conversation: "chat:400:300", SentAt: at(minute)}))
			}
			var got []string
			require.NoError(t, a.backfill(t.Context(), func(_ context.Context, event domain.InboundEvent) error {
				require.Equal(t, domain.ConversationRef("chat:400:300"), event.Conversation)
				require.Equal(t, domain.ConversationRef("chat:400:"), event.Parent)
				got = append(got, event.SourceKey)
				return nil
			}))
			require.Equal(t, tc.want, got)
		})
	}
}
