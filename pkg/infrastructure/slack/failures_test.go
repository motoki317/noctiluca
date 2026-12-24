package slack

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestFailuresNameTheirCause(t *testing.T) {
	limited := uploadTransport(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	for _, tc := range []struct {
		name      string
		transport http.RoundTripper
		want      string
	}{
		{"rate limit", limited, "retry after 30s"},
		{"server error", uploadTransport(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }), "503"},
		{"deadline", failingTransport{context.DeadlineExceeded}, "deadline exceeded"},
		{"network timeout", failingTransport{&net.DNSError{Err: "slow resolver", IsTimeout: true}}, "timeout"},
		{"refused", failingTransport{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}, "connection refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bot := sdk.New("xoxb-test", sdk.OptionAPIURL("https://example.test/secret/"), sdk.OptionHTTPClient(&http.Client{Transport: tc.transport}))
			a := &adapter{name: "slack", bot: bot, reader: bot}
			_, err := a.Send(t.Context(), "slack:CTEST:", domain.OutboundMessage{Text: "hello"})
			require.ErrorContains(t, err, tc.want)
			require.NotContains(t, err.Error(), "secret")
			_, err = a.UserGroups(t.Context(), []string{"STEST"})
			require.ErrorContains(t, err, tc.want)
			require.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestConnectionErrorIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		previous := slog.Default()
		defer slog.SetDefault(previous)
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		bot := sdk.New("xoxb-test", sdk.OptionAPIURL("https://example.test/"), sdk.OptionHTTPClient(&http.Client{Transport: uploadTransport(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"ok":true,"user_id":"USELF"}`))
		})}))
		stream := make(chan socketmode.Event, 1)
		stream <- socketmode.Event{Type: socketmode.EventTypeConnectionError, Data: &sdk.ConnectionErrorEvent{Attempt: 3, Backoff: 400 * time.Millisecond,
			ErrorObj: &url.Error{Op: "Post", URL: "https://example.test/secret", Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}}}
		close(stream)
		a := &adapter{name: "slack", bot: bot, reader: bot, socketEvents: stream, runSocket: func(ctx context.Context) error { <-ctx.Done(); return nil }}
		require.Error(t, a.Start(t.Context(), func(context.Context, domain.InboundEvent) error { return nil }))
		require.Contains(t, logs.String(), "level=WARN")
		require.Contains(t, logs.String(), "connection refused")
		require.NotContains(t, logs.String(), "secret")
	})
}
