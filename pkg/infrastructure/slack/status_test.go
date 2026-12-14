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
		case "/assistant.threads.setStatus":
			text := r.FormValue("status")
			if text == "" && (!r.PostForm.Has("status") || r.PostForm.Has("loading_messages")) {
				t.Errorf("invalid clear: %v", r.PostForm)
			}
			*calls = append(*calls, text)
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
		_, err := a.setStatus(ctx, toolInput{Channel: "C1", Thread: "1", Timestamp: "1", Status: "parent"})
		require.NoError(t, err)
		cancel()
		advance(3 * time.Minute)
		require.Equal(t, []string{"parent", "parent", "parent"}, calls)
		_, err = a.setStatus(t.Context(), toolInput{Channel: "C1", Thread: "2", Timestamp: "3", Status: "reply"})
		require.NoError(t, err)
		post := func(channel, thread string) {
			_, err := a.Send(t.Context(), Conversation(a.name, channel, thread), domain.OutboundMessage{Text: "post"})
			require.NoError(t, err)
		}
		post("C2", "1")
		post("C1", "3")
		advance(90 * time.Second)
		require.ElementsMatch(t, []string{"parent", "reply"}, calls[4:])
		post("C1", "")
		advance(90 * time.Second)
		require.ElementsMatch(t, []string{"parent", "reply"}, calls[6:])
		post("C1", "1")
		post("C1", "2")
		advance(3 * time.Minute)
		require.Len(t, calls, 8)
	})
}

func TestStatusUpdateAndClear(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		set := namedTool(t, a, "slack_set_status")
		update := namedTool(t, a, "slack_update_status")
		text := []byte(`{"channel":"C1","thread_ts":"1","status":"progress"}`)
		clear := []byte(`{"channel":"C1","thread_ts":"1","status":""}`)
		_, err := update.Handler(t.Context(), text)
		require.Error(t, err)
		_, err = set.Handler(t.Context(), []byte(`{"channel":"C1","thread_ts":"1","status":"working"}`))
		require.NoError(t, err)
		_, err = update.Handler(t.Context(), clear)
		require.Error(t, err)
		_, err = update.Handler(t.Context(), text)
		require.NoError(t, err)
		advance(90 * time.Second)
		_, err = set.Handler(t.Context(), clear)
		require.NoError(t, err)
		advance(3 * time.Minute)
		_, err = update.Handler(t.Context(), text)
		require.Error(t, err)
		require.Equal(t, []string{"working", "progress", "progress", ""}, calls)
	})
}

func TestStatusCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		in := toolInput{Channel: "C1", Thread: "1", Status: "first"}
		_, err := a.setStatus(t.Context(), in)
		require.NoError(t, err)
		advance(40 * time.Minute)
		start := len(calls)
		in.Status = "second"
		_, err = a.setStatus(t.Context(), in)
		require.NoError(t, err)
		advance(59 * time.Minute)
		require.Len(t, calls[start:], 40)
		require.Equal(t, "second", calls[start+39])
		update := namedTool(t, a, "slack_update_status")
		text := []byte(`{"channel":"C1","thread_ts":"1","status":"progress"}`)
		_, err = update.Handler(t.Context(), text)
		require.NoError(t, err)
		advance(4 * time.Minute)
		_, err = update.Handler(t.Context(), text)
		require.Error(t, err)
		require.Len(t, calls[start:], 41)
	})
}

func TestStatusFailedPostAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []string
		a := statusAdapter(t, &calls)
		_, err := a.setStatus(t.Context(), toolInput{Channel: "C1", Thread: "bad", Status: "working"})
		require.NoError(t, err)
		_, err = a.Send(t.Context(), Conversation(a.name, "C1", "bad"), domain.OutboundMessage{Text: "post"})
		require.ErrorContains(t, err, "thread_not_found")
		advance(90 * time.Second)
		require.NoError(t, a.Shutdown(t.Context()))
		advance(3 * time.Minute)
		require.Equal(t, []string{"working", "working"}, calls)
	})
}

func TestStatusReactionLifetime(t *testing.T) {
	for _, end := range []string{"top-level post", "clear", "expiry"} {
		t.Run(end, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls []string
				a := statusAdapter(t, &calls)
				defer a.Shutdown(t.Context())
				in := toolInput{Channel: "C1", Timestamp: "1", Status: "working", Title: "ignored"}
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
					in.Status = ""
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
		in := toolInput{Channel: "C1", Status: "working"}
		_, err := a.setStatus(t.Context(), in)
		require.ErrorContains(t, err, "timestamp")
		for _, ts := range []string{"1", "2"} {
			in.Timestamp = ts
			_, err = a.setStatus(t.Context(), in)
			require.NoError(t, err)
		}
		_, err = a.updateStatus(t.Context(), in)
		require.ErrorContains(t, err, "thread_ts")
		in.Status = ""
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
			in := toolInput{Channel: "C1", Timestamp: "1", Status: "working"}
			_, err := a.setStatus(t.Context(), in)
			require.NoError(t, err)
			in.Status = ""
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
