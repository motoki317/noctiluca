package slack

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"
)

func statusAdapter(t *testing.T, calls *[]string) *adapter {
	transport := uploadTransport(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agents.sessions.setStatus":
			*calls = append(*calls, fmt.Sprintf("%s %s %s", r.FormValue("channel_id"), r.FormValue("thread_ts"), r.FormValue("status")))
		case "/reactions.add", "/reactions.remove":
			*calls = append(*calls, fmt.Sprintf("%s %s %s %s", r.URL.Path, r.FormValue("channel"), r.FormValue("timestamp"), r.FormValue("name")))
		case "/chat.postMessage":
			if r.FormValue("channel") == "C1" && r.FormValue("thread_ts") == "bad" {
				fmt.Fprint(w, `{"ok":false,"error":"thread_not_found"}`)
				return
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"ts":"2.0"}`)
	})
	return &adapter{name: "slack", bot: sdk.New("test", sdk.OptionAPIURL("https://example.test/"), sdk.OptionHTTPClient(&http.Client{Transport: transport}))}
}

func advance(d time.Duration) { time.Sleep(d); synctest.Wait() }

func TestStatusUntilPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		defer a.Shutdown(t.Context())
		ctx, cancel := context.WithCancel(t.Context())
		_, err := a.setStatus(ctx, toolInput{Channel: "C1", Thread: "1", Timestamp: "1"})
		require.NoError(t, err)
		cancel()
		advance(3 * time.Minute)
		_, err = a.setStatus(t.Context(), toolInput{Channel: "C1", Thread: "2", Timestamp: "3"})
		require.NoError(t, err)
		post := func(channel, thread string) {
			_, err := a.Send(t.Context(), Conversation(a.name, channel, thread), domain.OutboundMessage{Text: "post"})
			require.NoError(t, err)
		}
		post("C2", "1")
		post("C1", "3")
		post("C1", "")
		require.Equal(t, []string{"C1 1 processing", "C1 2 processing"}, calls)
		post("C1", "1")
		post("C1", "1")
		post("C1", "2")
		advance(2 * time.Hour)
		require.Equal(t, []string{"C1 1 processing", "C1 2 processing", "C1 1 active", "C1 2 active"}, calls)
	})
}

func TestStatusClear(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		set := namedTool(t, a, "slack_set_status")
		_, err := set.Handler(t.Context(), []byte(`{"channel":"C1","thread_ts":"1"}`))
		require.NoError(t, err)
		_, err = set.Handler(t.Context(), []byte(`{"channel":"C1","thread_ts":"1","remove":true}`))
		require.NoError(t, err)
		advance(2 * time.Hour)
		_, err = a.Send(t.Context(), Conversation(a.name, "C1", "1"), domain.OutboundMessage{Text: "post"})
		require.NoError(t, err)
		require.Equal(t, []string{"C1 1 processing", "C1 1 active"}, calls)
	})
}

func TestStatusExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		in := toolInput{Channel: "C1", Thread: "1"}
		_, err := a.setStatus(t.Context(), in)
		require.NoError(t, err)
		advance(40 * time.Minute)
		_, err = a.setStatus(t.Context(), in)
		require.NoError(t, err)
		advance(59 * time.Minute)
		// Read under the lock that the expiring lease takes, so the race detector sees the order.
		statuses := a.lockStatuses(in.Channel)
		require.Equal(t, []string{"C1 1 processing", "C1 1 processing"}, calls)
		statuses.Unlock()
		advance(time.Minute)
		require.Equal(t, []string{"C1 1 processing", "C1 1 processing", "C1 1 active"}, calls)
	})
}

func TestStatusFailedPostAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		_, err := a.setStatus(t.Context(), toolInput{Channel: "C1", Thread: "bad"})
		require.NoError(t, err)
		_, err = a.setStatus(t.Context(), toolInput{Channel: "C1", Timestamp: "5"})
		require.NoError(t, err)
		_, err = a.Send(t.Context(), Conversation(a.name, "C1", "bad"), domain.OutboundMessage{Text: "post"})
		require.ErrorContains(t, err, "thread_not_found")
		require.Equal(t, []string{"C1 bad processing", "/reactions.add C1 5 eyes"}, calls)
		require.NoError(t, a.Shutdown(t.Context()))
		require.ElementsMatch(t, []string{"C1 bad processing", "/reactions.add C1 5 eyes", "C1 bad active", "/reactions.remove C1 5 eyes"}, calls)
	})
}

func TestStatusReactionLifetime(t *testing.T) {
	for _, end := range []string{"top-level post", "clear", "expiry"} {
		t.Run(end, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls []string
				a := statusAdapter(t, &calls)
				defer a.Shutdown(t.Context())
				in := toolInput{Channel: "C1", Timestamp: "1", Title: "ignored"}
				_, err := a.setStatus(t.Context(), in)
				require.NoError(t, err)
				post := func(channel, thread string) {
					_, err := a.Send(t.Context(), Conversation(a.name, channel, thread), domain.OutboundMessage{Text: "done"})
					require.NoError(t, err)
				}
				post("C1", "1")
				post("C2", "")
				advance(59 * time.Minute)
				statuses := a.lockStatuses(in.Channel)
				before := len(calls)
				statuses.Unlock()
				require.Equal(t, 1, before)
				switch end {
				case "top-level post":
					post("C1", "")
				case "clear":
					in.Remove = true
					_, err = a.setStatus(t.Context(), in)
					require.NoError(t, err)
				case "expiry":
					advance(time.Minute)
				}
				require.Equal(t, []string{"/reactions.add C1 1 eyes", "/reactions.remove C1 1 eyes"}, calls)
			})
		})
	}
}

func TestStatusReactionTargets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		defer a.Shutdown(t.Context())
		in := toolInput{Channel: "C1"}
		_, err := a.setStatus(t.Context(), in)
		require.ErrorContains(t, err, "timestamp")
		for _, ts := range []string{"1", "2"} {
			in.Timestamp = ts
			_, err = a.setStatus(t.Context(), in)
			require.NoError(t, err)
		}
		in.Remove = true
		_, err = a.setStatus(t.Context(), in)
		require.NoError(t, err)
		advance(time.Hour)
		require.Equal(t, []string{"/reactions.add C1 1 eyes", "/reactions.add C1 2 eyes", "/reactions.remove C1 2 eyes", "/reactions.remove C1 1 eyes"}, calls)
	})
}

func TestStatusReactionErrors(t *testing.T) {
	for _, tc := range []struct {
		add, remove string
		warn        bool
	}{
		{"already_reacted", "no_reaction", false},
		{"invalid_name", "missing_scope", true},
	} {
		t.Run(tc.add, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			defer slog.SetDefault(previous)
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/reactions.add":
					fmt.Fprintf(w, `{"ok":false,"error":%q}`, tc.add)
				case "/reactions.remove":
					fmt.Fprintf(w, `{"ok":false,"error":%q}`, tc.remove)
				default:
					fmt.Fprint(w, `{"ok":true}`)
				}
			}, false)
			in := toolInput{Channel: "C1", Timestamp: "1"}
			_, err := a.setStatus(t.Context(), in)
			require.NoError(t, err)
			in.Remove = true
			_, err = a.setStatus(t.Context(), in)
			require.NoError(t, err)
			if tc.warn {
				require.Contains(t, logs.String(), tc.add)
				require.Contains(t, logs.String(), tc.remove)
			} else {
				require.Empty(t, logs.String())
			}
		})
	}
}
