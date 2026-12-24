package slack

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type discardedHistory struct{ domain.EventRepository }

func (discardedHistory) SaveOutbound(context.Context, domain.SentMessage) error { return nil }

// newAdapter clones http.DefaultTransport, so replacing that keeps the timeouts under test.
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
	a := newAdapter("slack", Config{AppToken: "xapp-test", BotToken: "xoxb-test", UserToken: "xoxp-test"}, discardedHistory{}, sdk.OptionAPIURL("http://slack.test/"))
	return a
}

func TestStalledRequestFails(t *testing.T) {
	for name, partial := range map[string]string{
		"no response":  "",
		"partial body": "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{\"ok\":",
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := pipeAdapter(t, func(conn net.Conn, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					_, _ = io.WriteString(conn, partial)
					_, _ = conn.Read(make([]byte, 1))
				})
				ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
				defer cancel()
				for name, call := range map[string]func() error{
					"bot":         func() error { _, err := a.bot.GetUserInfoContext(ctx, "UTEST"); return err },
					"reader":      func() error { _, err := a.reader.GetUserInfoContext(ctx, "UTEST"); return err },
					"socket mode": func() error { _, _, err := a.bot.StartSocketModeContext(ctx); return err },
				} {
					start := time.Now()
					require.Error(t, call(), name)
					require.Equal(t, 30*time.Second, time.Since(start), name)
				}
			})
		})
	}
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
	source := filepath.Join(t.TempDir(), "large")
	require.NoError(t, os.WriteFile(source, []byte("content"), 0o600))
	target := filepath.Join(t.TempDir(), "file")
	synctest.Test(t, func(t *testing.T) {
		a := pipeAdapter(t, func(conn net.Conn, r *http.Request) {
			if r.URL.Path == "/upload" {
				time.Sleep(100 * time.Second)
			}
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n")
			switch r.URL.Path {
			case "/file":
				_, _ = io.Copy(conn, &slowReader{chunks: 5})
			case "/upload":
			default:
				_, _ = io.WriteString(conn, `{"ok":true,"upload_url":"http://slack.test/upload","file_id":"FTEST","files":[{"id":"FTEST"}],"file":{"id":"FTEST","url_private_download":"http://slack.test/file","shares":{"public":{"CTEST":[{"ts":"1.000001"}]}}}}`)
			}
		})
		_, err := a.upload(t.Context(), toolInput{Channel: "CTEST", Paths: []string{source}}, nil)
		require.NoError(t, err)
		_, err = a.download(t.Context(), toolInput{FileID: "FTEST", Path: target})
		require.NoError(t, err)
		content, err := os.ReadFile(target)
		require.NoError(t, err)
		require.Len(t, content, 5*1024)
	})
}
