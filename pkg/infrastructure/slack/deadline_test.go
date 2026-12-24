package slack

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

// pipeAdapter keeps the adapter's own HTTP client and replaces only its connections.
func pipeAdapter(t *testing.T, serve func(net.Conn, *http.Request)) *adapter {
	t.Helper()
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err == nil {
				serve(server, request)
			}
		}()
		return client, nil
	}}
	a, err := newAdapter("slack", Config{AppToken: "xapp-test", BotToken: "xoxb-test", UserToken: "xoxp-test"}, struct{ domain.EventRepository }{}, sdk.OptionAPIURL("http://slack.test/"))
	require.NoError(t, err)
	return a
}

func TestStalledRequestFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := pipeAdapter(t, func(conn net.Conn, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = conn.Read(make([]byte, 1))
		})
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		for _, client := range []*sdk.Client{a.bot, a.reader} {
			start := time.Now()
			_, err := client.GetUserInfoContext(ctx, "UTEST")
			require.Error(t, err)
			require.Equal(t, 30*time.Second, time.Since(start))
		}
	})
}

type slowReader struct{ chunks int }

func (r *slowReader) Read(p []byte) (int, error) {
	if r.chunks == 0 {
		return 0, io.EOF
	}
	r.chunks--
	time.Sleep(20 * time.Second)
	return copy(p, strings.Repeat("x", 1024)), nil
}

func TestSlowTransfersFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := pipeAdapter(t, func(conn net.Conn, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n")
			_, _ = io.Copy(conn, &slowReader{chunks: 5})
		})
		require.NoError(t, a.bot.UploadToURL(t.Context(), sdk.UploadToURLParameters{UploadURL: "http://slack.test/upload", Reader: &slowReader{chunks: 5}, Filename: "large"}))
		var file strings.Builder
		require.NoError(t, a.bot.GetFileContext(t.Context(), "http://slack.test/file", &file))
		require.Equal(t, 5*1024, file.Len())
	})
}
