package traq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sdk "github.com/traPtitech/go-traq"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type historyFake struct {
	domain.EventRepository
	mu            sync.Mutex
	conversations []domain.Conversation
	inbound       []domain.InboundEvent
	outbound      []domain.SentMessage
	err           error
}

func (h *historyFake) ListConversations(_ context.Context, _ string) ([]domain.Conversation, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.conversations), nil
}

func seedConversations(t *testing.T, a *adapter, channels ...string) {
	t.Helper()
	for _, channel := range channels {
		ref := domain.NewConversationRef(a.name, channel, "")
		history := a.history.(*historyFake)
		history.conversations = append(history.conversations, domain.Conversation{Ref: ref})
		a.direct.Store(channel, "")
	}
}

func (h *historyFake) SaveOutbound(_ context.Context, sent domain.SentMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.outbound = append(h.outbound, sent)
	return h.err
}
func (h *historyFake) LatestMessageTime(_ context.Context, ref domain.ConversationRef) (time.Time, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return time.Time{}, h.err
	}
	var last time.Time
	for _, event := range h.inbound {
		if event.Conversation == ref && !event.Deleted &&
			(event.Kind == domain.InboundEventMessage || event.Kind == domain.InboundEventMessageEdited) && event.ReceivedAt.After(last) {
			last = event.ReceivedAt
		}
	}
	return last, nil
}
func (h *historyFake) GetInbound(_ context.Context, ref domain.ConversationRef) (domain.InboundEvent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return domain.InboundEvent{}, h.err
	}
	for _, event := range h.inbound {
		if event.MessageRef == ref {
			return event, nil
		}
	}
	return domain.InboundEvent{}, domain.ErrNotFound
}

func apiAdapter(t *testing.T, handler http.HandlerFunc) *adapter {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	a := newAdapter("team", Config{Origin: server.URL, AccessToken: "test-token"}, &historyFake{})
	a.self = "bot"
	return a
}
func respond(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	require.NoError(t, json.NewEncoder(w).Encode(value))
}
func restMessage(id, channel, text string, at time.Time) sdk.Message {
	return sdk.Message{Id: id, ChannelId: channel, UserId: "human", Content: text, CreatedAt: at, UpdatedAt: at, Stamps: []sdk.MessageStamp{}}
}
func callTool(t *testing.T, a *adapter, name string, input any) (json.RawMessage, error) {
	t.Helper()
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	for _, tool := range a.Tools() {
		if tool.Name == a.name+"_"+name {
			return tool.Handler(t.Context(), raw)
		}
	}
	t.Fatalf("missing tool %s", name)
	return nil, nil
}

func TestSendQuotesAndLimits(t *testing.T) {
	var posted []string
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v3/channels/channel/messages", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		var request sdk.PostMessageRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.True(t, request.GetEmbed())
		posted = append(posted, request.Content)
		respond(t, w, restMessage("sent", "channel", request.Content, time.Now()))
	})
	for _, target := range []string{"", "request"} {
		id, err := a.Send(t.Context(), domain.NewConversationRef("team", "channel", target), domain.OutboundMessage{Text: "**hello** @someone", Attachments: []domain.Attachment{{Ref: "file"}}})
		require.NoError(t, err)
		require.Equal(t, "sent", id)
	}
	require.Equal(t, "**hello** @someone\n"+a.config.Origin+"/files/file", posted[0])
	require.Equal(t, posted[0]+"\n"+a.config.Origin+"/messages/request", posted[1])
	_, err := a.Send(t.Context(), domain.NewConversationRef("team", "channel", ""), domain.OutboundMessage{Text: strings.Repeat("界", 10000)})
	require.NoError(t, err)
	for _, text := range []string{strings.Repeat("界", 10001), string([]byte{0xff})} {
		_, err := a.Send(t.Context(), domain.NewConversationRef("team", "channel", ""), domain.OutboundMessage{Text: text})
		require.ErrorContains(t, err, "10000")
	}
	_, err = a.Send(t.Context(), domain.NewConversationRef("team", "channel", "request"), domain.OutboundMessage{Text: strings.Repeat("a", 10000)})
	require.ErrorContains(t, err, "10000")
	for _, ref := range []domain.ConversationRef{"other:channel:", "team:channel", "team:../bad:", "team:channel:bad/message"} {
		_, err := a.Send(t.Context(), ref, domain.OutboundMessage{Text: "hi"})
		require.Error(t, err)
	}
	require.Len(t, posted, 3)
}

func TestProviders(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/users/owner/dm-channel":
			respond(t, w, sdk.DMChannel{Id: "dm", UserId: "owner"})
		case "/api/v3/users/owner":
			respond(t, w, sdk.UserDetail{Id: "owner", Name: "owner", DisplayName: "Owner"})
		case "/api/v3/groups/group/members":
			respond(t, w, []sdk.UserGroupMember{{Id: "member"}})
		case "/api/v3/channels/channel":
			respond(t, w, sdk.Channel{Id: "channel", Name: "child", ParentId: *sdk.NewNullableString(ptr("parent"))})
		case "/api/v3/channels/parent":
			respond(t, w, sdk.Channel{Id: "parent", Name: "parent"})
		case "/api/v3/messages/root":
			respond(t, w, restMessage("root", "channel", "request", time.Unix(100, 0)))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	ref, err := a.DirectMessage(t.Context(), "owner")
	require.NoError(t, err)
	require.Equal(t, domain.NewConversationRef("team", "dm", ""), ref)
	info := a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: domain.NewConversationRef("team", "channel", "root"), MessageRef: domain.NewConversationRef("team", "channel", "message"), Sender: domain.Sender{ID: "owner"}}, true)
	require.Equal(t, "team: channel=channel message_id=message", info.Location)
	require.Equal(t, "#parent/child", info.Conversation)
	require.Equal(t, "Owner (@owner)", info.Sender)
	require.Equal(t, "request", info.ThreadText)
	require.Equal(t, int64(100), info.ThreadAt.Unix())
	require.Equal(t, "Owner (@owner)", a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: ref, Sender: domain.Sender{ID: "owner"}}, false).Conversation)
	groups, err := a.UserGroups(t.Context(), []string{"group"})
	require.NoError(t, err)
	require.Equal(t, []string{"member"}, groups["group"])
}
func ptr[T any](value T) *T { return &value }

func TestToolsReadSendAndReact(t *testing.T) {
	at := time.Now()
	found := restMessage("found", "channel", `hello !{"type":"user","id":"human","raw":"@Alice"} !{"type":"channel","id":"channel","raw":"#old"} !{"type":"group","id":"group","raw":"@SysAd"}`, at)
	found.Stamps = []sdk.MessageStamp{{StampId: "stamp", UserId: "human", Count: 2}, {StampId: "stamp", UserId: "other", Count: 1}}
	var calls []string
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/api/v3/channels/channel/messages":
			if r.Method == http.MethodPost {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.JSONEq(t, fmt.Sprintf(`{"content":%q,"embed":true}`, "hi\nhttp://"+r.Host+"/messages/root"), string(body))
				respond(t, w, restMessage("sent", "channel", "hi", at))
				return
			}
			require.Equal(t, "2", r.URL.Query().Get("offset"))
			require.Equal(t, "1", r.URL.Query().Get("limit"))
			require.Equal(t, "desc", r.URL.Query().Get("order"))
			plain := found
			plain.Stamps = nil
			respond(t, w, []sdk.Message{plain})
		case "/api/v3/messages/found":
			respond(t, w, found)
		case "/api/v3/messages":
			require.Equal(t, "hello", r.URL.Query().Get("word"))
			require.Equal(t, "channel", r.URL.Query().Get("in"))
			respond(t, w, sdk.MessageSearchResult{TotalHits: 1, Hits: []sdk.Message{found}})
		case "/api/v3/users/human":
			respond(t, w, sdk.UserDetail{Id: "human", Name: "alice", DisplayName: "アリス"})
		case "/api/v3/channels/channel":
			respond(t, w, sdk.Channel{Id: "channel", Name: "team"})
		case "/api/v3/stamps/stamp":
			respond(t, w, sdk.Stamp{Id: "stamp", Name: "eyes"})
		case "/api/v3/stamps":
			respond(t, w, []sdk.StampWithThumbnail{{Id: "stamp", Name: "eyes"}})
		case "/api/v3/messages/found/stamps/stamp":
			if r.Method == http.MethodDelete {
				require.Empty(t, r.URL.RawQuery)
				w.WriteHeader(204)
				return
			}
			var body sdk.PostMessageStampRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.EqualValues(t, 1, body.Count)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	message := fmt.Sprintf(`"id":"found","user":"アリス (@alice)","text":"hello アリス (@alice) #team (channel) @SysAd","time":%q`, at.Local().Format(time.RFC3339))
	stamped := `{"channel":"channel","channel_name":"#team",` + message + `,"stamps":{"eyes":3}}`
	for _, tc := range []struct {
		name  string
		input map[string]any
		want  string
	}{
		{"read_history", map[string]any{"channel": "channel", "limit": 1, "offset": 2}, `{"channel_name":"#team","messages":[{` + message + `}],"next_offset":3,"has_more":true}`},
		{"read_message", map[string]any{"message_id": "found"}, stamped},
		{"search", map[string]any{"query": "hello", "channel": "channel"}, `{"messages":[` + stamped + `],"total":1,"next_offset":1}`},
		{"react", map[string]any{"message_id": "found", "stamp": ":eyes:"}, `{"ok":true}`},
		{"react", map[string]any{"message_id": "found", "stamp": "eyes", "remove": true}, `{"ok":true}`},
	} {
		raw, err := callTool(t, a, tc.name, tc.input)
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(raw))
	}
	require.Contains(t, calls, "DELETE /api/v3/messages/found/stamps/stamp")
	start := len(calls)
	raw, err := callTool(t, a, "send", map[string]any{"channel": "channel", "text": "hi", "quote_message_id": "root"})
	require.NoError(t, err)
	require.Equal(t, []string{"POST /api/v3/channels/channel/messages"}, calls[start:])
	require.JSONEq(t, `{"id":"sent","channel_name":"#team"}`, string(raw))
	history := a.history.(*historyFake)
	require.Len(t, history.outbound, 1)
	require.Equal(t, domain.NewConversationRef("team", "channel", "root"), history.outbound[0].Conversation)
	_, err = callTool(t, a, "react", map[string]any{"message_id": "found", "stamp": "missing"})
	require.ErrorContains(t, err, "unknown traQ stamp")
	before := len(calls)
	for _, in := range []map[string]any{{"channel": "team:channel:", "text": "x"}, {"channel": "channel", "broadcast": true}, {"text": "x"}} {
		_, err := callTool(t, a, "send", in)
		require.Error(t, err)
	}
	_, err = callTool(t, a, "read_history", map[string]any{"channel": "channel", "limit": 101})
	require.Error(t, err)
	require.Len(t, calls, before)
}

func TestEdit(t *testing.T) {
	var calls []string
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/users", "/api/v3/groups":
			respond(t, w, []sdk.User{})
		case "/api/v3/messages/sent":
			if r.Method == http.MethodGet {
				calls = append(calls, "GET")
				respond(t, w, restMessage("sent", "channel", `a!{"type":"user","raw":"@alice","id":"human"}.example`, time.Now()))
				return
			}
			var request sdk.PostMessageRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			require.True(t, request.GetEmbed())
			calls = append(calls, r.Method+" "+request.Content)
			w.WriteHeader(204)
		case "/api/v3/users/human":
			respond(t, w, sdk.UserDetail{Id: "human", Name: "alice", DisplayName: "Alice"})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	edit := func(text string) (json.RawMessage, error) {
		return callTool(t, a, "edit", map[string]string{"message_id": "sent", "text": text})
	}
	for _, text := range []string{" ", strings.Repeat("界", 10001), "@missing"} {
		_, err := edit(text)
		require.Error(t, err)
	}
	raw, err := edit("a@alice.example")
	require.NoError(t, err)
	require.Equal(t, []string{"PUT a@alice.example", "GET"}, calls)
	require.JSONEq(t, `{"ok":true,"mentions":["Alice (@alice)"]}`, string(raw))
}

func TestSendMentions(t *testing.T) {
	text := "アリス (@Alice) @SysAd x@example.com a@bob.example :@stamp: `@code` $@math$\n````\n```\n@code\n````\n$$\n@math\n$$"
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/users":
			if r.URL.Query().Get("name") == "alice" {
				respond(t, w, []sdk.User{{Id: "human", Name: "alice"}})
			} else {
				respond(t, w, []sdk.User{})
			}
		case "/api/v3/users/other":
			respond(t, w, sdk.UserDetail{Id: "other", Name: "bob", DisplayName: "Bob"})
		case "/api/v3/users/human":
			respond(t, w, sdk.UserDetail{Id: "human", Name: "alice", DisplayName: "アリス"})
		case "/api/v3/channels/channel":
			respond(t, w, sdk.Channel{Id: "channel", Name: "team"})
		case "/api/v3/groups":
			respond(t, w, []sdk.UserGroup{{Name: "SysAd"}})
		case "/api/v3/channels/channel/messages":
			var request sdk.PostMessageRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			require.Equal(t, text, request.Content)
			require.True(t, request.GetEmbed())
			respond(t, w, restMessage("sent", "channel", `アリス (!{"type":"user","id":"human","raw":"@Alice"}) !{"type":"group","id":"group","raw":"@SysAd"} x@example.com a!{"type":"user","id":"other","raw":"@bob"}.example`, time.Now()))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	t.Run("all unknown names before upload", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(path, []byte("file"), 0600))
		_, err := callTool(t, a, "send", map[string]any{"channel": "channel", "text": "＠missing @aliceさん @SysAdさん @アリス", "paths": []string{path}})
		require.ErrorContains(t, err, "＠missing")
		require.ErrorContains(t, err, "@SysAdさん")
		require.ErrorContains(t, err, "@アリス")
		require.NotContains(t, err.Error(), "@alice")
	})
	raw, err := callTool(t, a, "send", map[string]string{"channel": "channel", "text": text})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"sent","channel_name":"#team","mentions":["アリス (@alice)","@SysAd","Bob (@bob)"]}`, string(raw))
}

func TestFileTransfer(t *testing.T) {
	content := []byte{0, 255, 128, 10, 13, 1}
	var posted []byte
	var calls []string
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			calls = append(calls, r.Method+" "+r.URL.RequestURI())
		}
		switch r.URL.Path {
		case "/api/v3/channels/channel":
			respond(t, w, sdk.Channel{Id: "channel", Name: "team"})
		case "/api/v3/files/file":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(content)
		case "/api/v3/files":
			require.NoError(t, r.ParseMultipartForm(1<<20))
			defer r.MultipartForm.RemoveAll()
			require.Equal(t, map[string][]string{"channelId": {"channel"}}, r.MultipartForm.Value)
			require.Len(t, r.MultipartForm.File, 1)
			require.Len(t, r.MultipartForm.File["file"], 1)
			file, header, err := r.FormFile("file")
			require.NoError(t, err)
			defer file.Close()
			bytes, err := io.ReadAll(file)
			require.NoError(t, err)
			require.Equal(t, content, bytes)
			respond(t, w, sdk.FileInfo{Id: strings.TrimSuffix(header.Filename, ".bin"), Name: header.Filename, Mime: "application/octet-stream"})
		case "/api/v3/channels/channel/messages":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			posted = body
			respond(t, w, restMessage("sent", "channel", "", time.Now()))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	path := filepath.Join(t.TempDir(), "sub", "download.bin")
	_, err := callTool(t, a, "download_file", map[string]any{"file_id": "file", "path": path})
	require.NoError(t, err)
	bytes, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, content, bytes)
	upload := filepath.Join(t.TempDir(), "upload.bin")
	require.NoError(t, os.WriteFile(upload, content, 0600))
	input := map[string]any{"channel": "channel", "paths": []string{upload, path}, "text": "caption", "quote_message_id": "root"}
	raw, err := callTool(t, a, "send", input)
	require.NoError(t, err)
	require.Equal(t, []string{"POST /api/v3/files", "POST /api/v3/files", "POST /api/v3/channels/channel/messages"}, calls)
	first, second := a.config.Origin+"/files/upload", a.config.Origin+"/files/download"
	require.JSONEq(t, fmt.Sprintf(`{"content":%q,"embed":true}`, "caption\n"+first+"\n"+second+"\n"+a.config.Origin+"/messages/root"), string(posted))
	require.JSONEq(t, fmt.Sprintf(`{"id":"sent","channel_name":"#team","files":[{"id":"upload","url":%q},{"id":"download","url":%q}]}`, first, second), string(raw))
	history := a.history.(*historyFake).outbound
	require.Len(t, history, 1)
	require.Len(t, history[0].Message.Attachments, 2)
}

func TestSendReportsUploadedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	require.NoError(t, os.WriteFile(path, []byte("report"), 0600))
	for _, failAt := range []int{2, 3} {
		calls := 0
		a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls == failAt {
				w.WriteHeader(403)
				return
			}
			respond(t, w, sdk.FileInfo{Id: fmt.Sprintf("file%d", calls), Name: "report.txt"})
		})
		_, err := callTool(t, a, "send", map[string]any{"channel": "channel", "paths": []string{path, path}})
		require.ErrorContains(t, err, "403")
		require.ErrorContains(t, err, "report.txt")
		require.ErrorContains(t, err, "file1")
		require.Equal(t, failAt == 3, strings.Contains(err.Error(), "file2"))
		require.Empty(t, a.history.(*historyFake).outbound)
	}
}

func TestSendRejectsInvalidInputBeforePosting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upload.bin")
	require.NoError(t, os.WriteFile(path, []byte{1}, 0600))
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected traQ call: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusBadRequest)
	})
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"channel": "channel"}, "send requires text or paths"},
		{map[string]any{"channel": "channel", "quote_message_id": "root", "text": " "}, "send requires text or paths"},
		{map[string]any{"channel": "channel", "paths": []string{}, "text": "caption"}, "paths must contain 1 to 10 files"},
		{map[string]any{"channel": "channel", "paths": slices.Repeat([]string{path}, 11)}, "paths must contain 1 to 10 files"},
		{map[string]any{"channel": "channel", "paths": []string{path, dir}}, dir + ": upload requires a nonempty regular file"},
		{map[string]any{"channel": "channel", "text": strings.Repeat("界", 9920), "paths": []string{path, path}}, "traQ messages must be valid UTF-8 and at most 10000 characters, including file and quote URLs"},
	} {
		raw, err := callTool(t, a, "send", tc.args)
		require.EqualError(t, err, tc.want)
		require.Nil(t, raw)
	}
}

func TestDownloadFollowsRedirectWithoutToken(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, "stored")
	}))
	t.Cleanup(storage.Close)
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, storage.URL, http.StatusFound)
	})
	path := filepath.Join(t.TempDir(), "file")
	_, err := callTool(t, a, "download_file", map[string]any{"file_id": "file", "path": path})
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "stored", string(data))
}

func TestDownloadFailure(t *testing.T) {
	loop := httptest.NewServer(http.RedirectHandler("/", http.StatusFound))
	t.Cleanup(loop.Close)
	for _, mode := range []string{"truncated", "redirect loop", "denied"} {
		t.Run(mode, func(t *testing.T) {
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "denied":
					w.WriteHeader(http.StatusForbidden)
				case "truncated":
					w.Header().Set("Content-Length", "100")
					_, _ = w.Write([]byte("partial"))
				case "redirect loop":
					http.Redirect(w, r, loop.URL, http.StatusFound)
				}
			})
			path := filepath.Join(t.TempDir(), "sub", "file")
			_, err := callTool(t, a, "download_file", map[string]any{"file_id": "file", "path": path})
			require.Error(t, err)
			require.NoFileExists(t, path)
			if mode != "truncated" {
				require.NoDirExists(t, filepath.Dir(path))
			}
		})
	}
}

func TestErrorsDoNotExposeResponseSecrets(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte("test-token private body"))
	})
	_, err := a.Send(t.Context(), domain.NewConversationRef("team", "channel", ""), domain.OutboundMessage{Text: "hi"})
	require.ErrorContains(t, err, "403")
	require.NotContains(t, err.Error(), "test-token")
	require.Equal(t, "channel", a.SourceInfo(t.Context(), domain.InboundEvent{Conversation: domain.NewConversationRef("team", "channel", ""), Sender: domain.Sender{ID: ""}}, false).Conversation)
}

func TestHistoryFailureAfterPost(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		respond(t, w, restMessage("sent", "channel", "hi", time.Now()))
	})
	a.history.(*historyFake).err = errors.New("storage failed")
	_, err := callTool(t, a, "send", map[string]any{"channel": "channel", "text": "hi"})
	require.EqualError(t, err, "posted to traQ but history recording failed")
}

func TestToolPermissionsAndSendSchema(t *testing.T) {
	tools := (&adapter{name: "entry"}).Tools()
	require.Len(t, tools, 7)
	got := map[string]bool{}
	for _, tool := range tools {
		got[tool.Name] = tool.ReadOnly
		for name, property := range tool.Arguments().Properties {
			if name == "channel" || strings.HasSuffix(name, "_id") {
				var schema struct{ Pattern string }
				require.NoError(t, json.Unmarshal(property, &schema))
				require.Equal(t, idPattern.String(), schema.Pattern, "%s.%s", tool.Name, name)
			}
		}
		if tool.Name == "entry_send" {
			require.Equal(t, []string{"channel"}, tool.Arguments().Required)
		}
	}
	require.Equal(t, map[string]bool{
		"entry_send":          false,
		"entry_edit":          false,
		"entry_read_history":  true,
		"entry_read_message":  true,
		"entry_search":        true,
		"entry_download_file": false,
		"entry_react":         false,
	}, got)
}
