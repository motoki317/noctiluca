package traq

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

	"github.com/stretchr/testify/require"
	sdk "github.com/traPtitech/go-traq"
)

func TestSlowFileTransfer(t *testing.T) {
	for _, mode := range []string{"download", "upload", "no response"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dial := func(context.Context, string, string) (net.Conn, error) {
					client, server := net.Pipe()
					go func() {
						defer server.Close()
						request, err := http.ReadRequest(bufio.NewReader(server))
						if err != nil {
							return
						}
						var response any = restMessage("sent", "channel", "", time.Now())
						if request.URL.Path == "/api/v3/files" {
							time.Sleep(10 * time.Minute)
							response = sdk.FileInfo{Id: "file", Name: "upload.bin"}
						}
						_, _ = io.Copy(io.Discard, request.Body)
						if request.URL.Path == "/api/v3/files/file" {
							if mode == "no response" {
								_, _ = io.Copy(io.Discard, server)
								return
							}
							_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: 4\r\n\r\nab")
							time.Sleep(10 * time.Minute)
							_, _ = io.WriteString(server, "cd")
							return
						}
						body, _ := json.Marshal(response)
						_, _ = fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
					}()
					return client, nil
				}
				a, err := newAdapter("team", Config{Origin: "http://traq.example", AccessToken: "test-token"}, &historyFake{})
				require.NoError(t, err)
				a.api.GetConfig().HTTPClient.Transport = &http.Transport{DialContext: dial}
				a.files.GetConfig().HTTPClient.Transport.(*http.Transport).DialContext = dial
				path := filepath.Join(t.TempDir(), "file.bin")
				if mode == "upload" {
					require.NoError(t, os.WriteFile(path, make([]byte, 1<<20), 0600))
					_, err = callTool(t, a, "send", map[string]string{"channel": "channel", "path": path})
					require.NoError(t, err)
					return
				}
				_, err = callTool(t, a, "download_file", map[string]string{"file_id": "file", "path": path})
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
