package discord

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type outboundHistory struct{ domain.EventRepository }

func (outboundHistory) SaveOutbound(context.Context, domain.SentMessage) error { return nil }

func TestSlowFileTransfer(t *testing.T) {
	for _, mode := range []string{"download", "upload", "no response"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := message(600, 400)
				m.Attachments = []sdk.Attachment{{ID: 700, Filename: "file.bin", URL: "https://cdn.discordapp.com/attachments/file"}}
				dial := func(context.Context, string, string) (net.Conn, error) {
					client, server := net.Pipe()
					go func() {
						defer server.Close()
						request, err := http.ReadRequest(bufio.NewReader(server))
						if err != nil {
							return
						}
						if request.Method == http.MethodPost {
							time.Sleep(10 * time.Minute)
						}
						_, _ = io.Copy(io.Discard, request.Body)
						if request.Host == "cdn.discordapp.com" {
							if mode == "no response" {
								_, _ = io.Copy(io.Discard, server)
								return
							}
							_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: 4\r\n\r\nab")
							time.Sleep(10 * time.Minute)
							_, _ = io.WriteString(server, "cd")
							return
						}
						body, _ := json.Marshal(m)
						_, _ = fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
					}()
					return client, nil
				}
				api := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DialContext: dial, DialTLSContext: dial}}
				a, err := newAdapter("chat", Config{Token: "fake-token", Owner: "200"}, outboundHistory{}, rest.WithURL("http://discord.example"), rest.WithHTTPClient(api), rest.WithRateLimiter(rest.NewNoopRateLimiter()))
				require.NoError(t, err)
				defer func() { require.NoError(t, a.Shutdown(t.Context())) }()
				transport := a.files.HTTPClient().Transport.(*http.Transport)
				transport.DialContext, transport.DialTLSContext = dial, dial
				path := filepath.Join(t.TempDir(), "file.bin")
				if mode == "upload" {
					require.NoError(t, os.WriteFile(path, make([]byte, 1<<20), 0600))
					_, err = callTool(t, a, "send", map[string]any{"channel": "400", "paths": []string{path}})
					require.NoError(t, err)
					return
				}
				_, err = callTool(t, a, "download_file", map[string]string{"file_ref": "chat:400:600:700", "path": path})
				if mode == "no response" {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
				content, err := os.ReadFile(path)
				require.NoError(t, err)
				require.Equal(t, "abcd", string(content))
			})
		})
	}
}
