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

func (emptyHistory) LatestMessageTime(context.Context, domain.ConversationRef) (time.Time, error) {
	return time.Time{}, nil
}
