package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

type uploadTransport http.HandlerFunc

func (handler uploadTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	w := httptest.NewRecorder()
	handler(w, r)
	return w.Result(), nil
}

func TestBroadcastUpload(t *testing.T) {
	for _, tc := range []struct {
		name        string
		extension   string
		text        string
		filename    string
		choices     bool
		failures    []string
		cancelAfter time.Duration
		wantError   string
		wantPosts   int
		wantWait    time.Duration
	}{
		{name: "png", extension: "png", text: "「**photo**」\n- A & B", wantPosts: 1},
		{name: "jpg with choices", choices: true, extension: "jpg", text: "**photo**", wantPosts: 1},
		{name: "gif without caption", extension: "gif", wantPosts: 1},
		{name: "literal filename", extension: "png", filename: "<!channel>&.png", wantPosts: 1},
		{name: "caption at limit", extension: "png", text: strings.Repeat("界&", 6000), wantPosts: 1},
		{name: "processing", extension: "png", text: "**photo**", failures: []string{"invalid_blocks"}, wantPosts: 2, wantWait: 2 * time.Second},
		{name: "processing exhausted", extension: "png", failures: []string{"invalid_blocks", "invalid_blocks", "invalid_blocks", "invalid_blocks", "invalid_blocks", "invalid_blocks"}, wantError: "invalid_blocks", wantPosts: 6, wantWait: 10 * time.Second},
		{name: "permission denied", extension: "png", failures: []string{"not_in_channel"}, wantError: "not_in_channel", wantPosts: 1},
		{name: "ambiguous server failure", extension: "png", failures: []string{"http_error"}, wantError: "broadcast Slack image failed", wantPosts: 1},
		{name: "canceled during backoff", extension: "png", failures: []string{"invalid_blocks"}, cancelAfter: time.Second, wantError: "context deadline exceeded", wantPosts: 1, wantWait: time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var body bytes.Buffer
				picture := image.NewRGBA(image.Rect(0, 0, 1, 1))
				switch tc.extension {
				case "jpg":
					require.NoError(t, jpeg.Encode(&body, picture, nil))
				case "gif":
					require.NoError(t, gif.Encode(&body, picture, nil))
				default:
					require.NoError(t, png.Encode(&body, picture))
				}
				filename := "photo." + tc.extension
				if tc.filename != "" {
					filename = tc.filename
				}
				path := filepath.Join(t.TempDir(), filename)
				require.NoError(t, os.WriteFile(path, body.Bytes(), 0o600))
				second := filepath.Join(t.TempDir(), "second."+tc.extension)
				require.NoError(t, os.WriteFile(second, body.Bytes(), 0o600))
				var calls []string
				posts := 0
				handler := func(w http.ResponseWriter, r *http.Request) {
					calls = append(calls, r.URL.Path)
					if r.URL.Path == "/upload" {
						require.Equal(t, "Bearer xoxb-test", r.Header.Get("Authorization"))
						file, _, err := r.FormFile("file")
						require.NoError(t, err)
						defer file.Close()
						got, err := io.ReadAll(file)
						require.NoError(t, err)
						require.Equal(t, body.Bytes(), got)
						_, _ = w.Write([]byte("ok"))
						return
					}
					require.NoError(t, r.ParseForm())
					require.Equal(t, "xoxb-test", r.Form.Get("token"))
					switch r.URL.Path {
					case "/files.getUploadURLExternal":
						if r.Form.Get("filename") == filepath.Base(second) {
							_, _ = w.Write([]byte(`{"ok":true,"file_id":"F2","upload_url":"https://example.test/upload"}`))
							return
						}
						require.Equal(t, filename, r.Form.Get("filename"))
						require.Equal(t, strconv.Itoa(body.Len()), r.Form.Get("length"))
						_, _ = w.Write([]byte(`{"ok":true,"file_id":"FTEST","upload_url":"https://example.test/upload"}`))
					case "/files.completeUploadExternal":
						for _, field := range []string{"channel_id", "channels", "thread_ts", "initial_comment", "blocks", "reply_broadcast"} {
							require.NotContains(t, r.Form, field)
						}
						require.JSONEq(t, `[{"id":"FTEST","title":""},{"id":"F2","title":""}]`, r.Form.Get("files"))
						_, _ = w.Write([]byte(`{"ok":true,"files":[{"id":"FTEST","title":""},{"id":"F2","title":""}]}`))
					case "/chat.postMessage":
						posts++
						require.Equal(t, "CTEST", r.Form.Get("channel"))
						require.Equal(t, "123.000001", r.Form.Get("thread_ts"))
						require.Equal(t, "true", r.Form.Get("reply_broadcast"))
						require.Equal(t, "false", r.PostForm.Get("unfurl_links"))
						require.Equal(t, "false", r.PostForm.Get("unfurl_media"))
						require.NotContains(t, r.Form, "text")
						require.NotContains(t, r.Form, "markdown_text")
						var blocks []any
						if tc.text != "" {
							blocks = append(blocks, map[string]any{"type": "markdown", "text": tc.text})
						}
						blocks = append(blocks, map[string]any{"type": "image", "slack_file": map[string]string{"id": "FTEST"}, "alt_text": filename})
						blocks = append(blocks, map[string]any{"type": "image", "slack_file": map[string]string{"id": "F2"}, "alt_text": filepath.Base(second)})
						if tc.choices {
							blocks = append(blocks, json.RawMessage(buttons))
						}
						want, err := json.Marshal(blocks)
						require.NoError(t, err)
						require.JSONEq(t, string(want), r.Form.Get("blocks"))
						if posts <= len(tc.failures) {
							if tc.failures[posts-1] == "http_error" {
								w.WriteHeader(http.StatusInternalServerError)
							} else {
								_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": tc.failures[posts-1]})
							}
							return
						}
						_, _ = w.Write([]byte(`{"ok":true,"ts":"124.000001"}`))
					case "/conversations.info", "/conversations.replies":
						_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
					case "/files.info":
						if r.Form.Get("file") == "F2" {
							_, _ = w.Write([]byte(`{"ok":true,"file":{"id":"F2","permalink":"https://example.test/2"}}`))
							return
						}
						require.Equal(t, "FTEST", r.Form.Get("file"))
						_, _ = w.Write([]byte(`{"ok":true,"file":{"id":"FTEST","permalink":"https://example.test/file"}}`))
					default:
						t.Fatalf("unexpected API %s", r.URL.Path)
					}
				}
				db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "history.db")})
				require.NoError(t, err)
				defer db.Close()
				history := repository.NewEventRepository(db)
				a, err := newAdapter("slack", Config{AppToken: "xapp-test", BotToken: "xoxb-test", UserToken: "xoxp-test"}, history, sdk.OptionAPIURL("https://example.test/"), sdk.OptionHTTPClient(&http.Client{Transport: uploadTransport(handler)}))
				require.NoError(t, err)
				ctx := t.Context()
				if tc.cancelAfter != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.cancelAfter)
					defer cancel()
				}
				upload := namedTool(t, a, "slack_send")
				input := map[string]any{"channel": "CTEST", "thread_ts": "123.000001", "paths": []string{path, second}, "text": tc.text, "broadcast": true}
				if tc.choices {
					input["choices"] = []string{"Review", "Wait"}
				}
				args, err := json.Marshal(input)
				require.NoError(t, err)
				start := time.Now()
				result, err := upload.Handler(ctx, args)
				require.Equal(t, tc.wantWait, time.Since(start))
				require.Equal(t, tc.wantPosts, posts)
				expectedCalls := []string{"/files.getUploadURLExternal", "/upload", "/files.getUploadURLExternal", "/upload", "/files.completeUploadExternal"}
				for range tc.wantPosts {
					expectedCalls = append(expectedCalls, "/chat.postMessage")
				}
				sent, historyErr := history.ListOutbound(t.Context(), domain.NewConversationRef("slack", "CTEST", "123.000001"), 10)
				require.NoError(t, historyErr)
				if tc.wantError != "" {
					require.ErrorContains(t, err, tc.wantError)
					require.Empty(t, sent)
				} else {
					require.NoError(t, err)
					require.JSONEq(t, `{"channel":"CTEST","files":[{"id":"FTEST","permalink":"https://example.test/file"},{"id":"F2","permalink":"https://example.test/2"}]}`, string(result))
					expectedCalls = append(expectedCalls, "/files.info", "/files.info", "/conversations.info", "/conversations.replies")
					require.Len(t, sent, 1)
					require.Equal(t, "124.000001", sent[0].ID)
					require.Equal(t, domain.OutboundMessage{Text: tc.text, Attachments: []domain.Attachment{{Ref: "FTEST", Name: filename}, {Ref: "F2", Name: filepath.Base(second)}}}, sent[0].Message)
				}
				require.Equal(t, expectedCalls, calls)
			})
		})
	}
}

func TestUploadRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name      string
		thread    string
		body      []byte
		text      string
		broadcast bool
		want      string
	}{
		{name: "missing thread", broadcast: true, body: []byte("\x89PNG\r\n\x1a\n"), want: "broadcast requires thread_ts"},
		{name: "text named png", broadcast: true, thread: "123.000001", body: []byte("not an image"), want: "PNG, JPEG, or GIF"},
		{name: "empty file", broadcast: true, thread: "123.000001", want: "nonempty regular file"},
		{name: "broadcast caption over limit", broadcast: true, thread: "123.000001", body: []byte("\x89PNG\r\n\x1a\n"), text: strings.Repeat("界", 12001), want: "12000 characters"},
		{name: "caption over limit", body: []byte("file"), text: strings.Repeat("界", 12001), want: "12000 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := filepath.Join(t.TempDir(), "valid.gif")
			require.NoError(t, os.WriteFile(first, []byte("GIF89a"), 0o600))
			path := filepath.Join(t.TempDir(), "image.png")
			require.NoError(t, os.WriteFile(path, tc.body, 0o600))
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("invalid input called Slack API %s", r.URL.Path)
				w.WriteHeader(http.StatusBadRequest)
			}, true)
			_, err := a.sendTool(t.Context(), toolInput{Channel: "CTEST", Thread: tc.thread, Paths: []string{first, path}, Text: tc.text, Broadcast: tc.broadcast})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestUploadWaitsForShare(t *testing.T) {
	for _, name := range []string{"delayed", "timeout"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "report.txt")
				require.NoError(t, os.WriteFile(path, []byte("report"), 0600))
				var completed time.Time
				visible := false
				handler := uploadTransport(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/files.getUploadURLExternal":
						_, _ = io.WriteString(w, `{"ok":true,"file_id":"F1","upload_url":"https://example.test/upload"}`)
					case "/upload":
						_, _ = io.WriteString(w, "ok")
					case "/files.completeUploadExternal":
						require.Zero(t, completed)
						completed = time.Now()
						_, _ = io.WriteString(w, `{"ok":true,"files":[{"id":"F1"}]}`)
					case "/files.info":
						visible = name == "delayed" && time.Since(completed) >= time.Second
						if !visible {
							_, _ = io.WriteString(w, `{"ok":true,"file":{"id":"F1","permalink":"https://example.test/file","shares":{"private":{"DOTHER":[{"ts":"1"}],"DTEST":[{"ts":"2","thread_ts":"1"}]}}}}`)
							return
						}
						_, _ = io.WriteString(w, `{"ok":true,"file":{"shares":{"private":{"DTEST":[{"ts":"3","thread_ts":"3"}]}}}}`)
					case "/conversations.info":
						_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
					default:
						t.Fatalf("unexpected API %s", r.URL.Path)
					}
				})
				db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "history.db")})
				require.NoError(t, err)
				defer db.Close()
				a, err := newAdapter("slack", Config{AppToken: "xapp-test", BotToken: "xoxb-test"}, repository.NewEventRepository(db), sdk.OptionAPIURL("https://example.test/"), sdk.OptionHTTPClient(&http.Client{Transport: handler}))
				require.NoError(t, err)
				_, err = a.sendTool(t.Context(), toolInput{Channel: "DTEST", Paths: []string{path}})
				if name == "timeout" {
					require.ErrorContains(t, err, "deadline exceeded")
					return
				}
				require.NoError(t, err)
				require.True(t, visible)
			})
		})
	}
}
