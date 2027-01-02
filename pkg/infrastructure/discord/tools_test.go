package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	sdk "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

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

func TestSplitText(t *testing.T) {
	for _, text := range []string{strings.Repeat("a", 2000), strings.Repeat("🙂", 1001), strings.Repeat("line\n", 1000), strings.Repeat("paragraph\n\n", 300), "```go\n" + strings.Repeat("x", 6000) + "\n```", "~~~text\n" + strings.Repeat("code\n", 600) + "~~~", "```go\nunfinished", "```go\n" + strings.Repeat("x", 1990) + "```\n```", "```go\n```" + strings.Repeat(" ", 2000) + "z\n```"} {
		chunks, err := splitText(text)
		require.NoError(t, err)
		require.NotEmpty(t, chunks)
		for _, chunk := range chunks {
			assert.NotEqual(t, "```go\n\n```", chunk)
			assert.LessOrEqual(t, textUnits(chunk), 2000)
			assert.True(t, utf8.ValidString(chunk))
			state := codeFence{}
			for _, line := range strings.SplitAfter(chunk, "\n") {
				state = fenceAfter(state, line)
			}
			assert.Empty(t, state.marker)
		}
		if !strings.Contains(text, "```") && !strings.Contains(text, "~~~") {
			assert.Equal(t, text, strings.Join(chunks, ""))
		}
	}
	paragraph := strings.Repeat("a", 1200) + "\n\n"
	next := strings.Repeat("b", 900)
	chunks, err := splitText(paragraph + next)
	require.NoError(t, err)
	assert.Equal(t, []string{paragraph, next}, chunks)
	_, err = splitText("\xff")
	require.Error(t, err)
	_, err = splitText("```" + strings.Repeat("a", 2000) + "\n")
	require.ErrorContains(t, err, "2000")
}

func TestSendCreatesAndReusesThread(t *testing.T) {
	for _, race := range []bool{false, true} {
		t.Run(fmt.Sprint(race), func(t *testing.T) {
			created := false
			starts := 0
			var posts []sdk.MessageCreate
			a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/channels/300":
					if !created {
						w.WriteHeader(404)
						writeJSON(t, w, map[string]any{"code": 10003})
					} else {
						writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400", "guild_id": "500"})
					}
					return true
				case "/channels/400/messages/300":
					m := message(300, 400)
					m.Content = "<@100> Original request"
					writeJSON(t, w, m)
					return true
				case "/channels/400/messages/300/threads":
					starts++
					created = true
					var body sdk.ThreadCreateFromMessage
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					assert.Equal(t, "Original request", body.Name)
					if race {
						w.WriteHeader(400)
						writeJSON(t, w, map[string]any{"code": 160004})
					} else {
						writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400"})
					}
					return true
				case "/channels/300/messages":
					var body sdk.MessageCreate
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					posts = append(posts, body)
					writeJSON(t, w, message(snowflake.ID(800+len(posts)), 300))
					return true
				}
				return false
			})
			id, err := a.Send(t.Context(), "chat:400:300", domain.OutboundMessage{Text: strings.Repeat("🙂", 1100)})
			require.NoError(t, err)
			assert.Equal(t, "802", id)
			_, err = a.Send(t.Context(), "chat:400:300", domain.OutboundMessage{Text: "<@200> <@&700> @everyone"})
			require.NoError(t, err)
			assert.Equal(t, 1, starts)
			require.Len(t, posts, 3)
			for _, p := range posts {
				assert.LessOrEqual(t, textUnits(p.Content), 2000)
				require.NotNil(t, p.AllowedMentions)
				assert.Equal(t, []sdk.AllowedMentionType{sdk.AllowedMentionTypeUsers}, p.AllowedMentions.Parse)
				assert.Empty(t, p.AllowedMentions.Roles)
			}
			_, err = a.Send(t.Context(), "other:400:300", domain.OutboundMessage{Text: "no"})
			require.Error(t, err)
			_, err = a.Send(t.Context(), "chat:401:300", domain.OutboundMessage{Text: "no"})
			require.ErrorContains(t, err, "parent")
		})
	}
}

const mentionOptions = `"allowed_mentions":{"parse":["users"],"roles":null,"users":null,"replied_user":false}`
const postOptions = `"flags":4,` + mentionOptions

func TestToolsHistorySearchReactionsAndRecording(t *testing.T) {
	var paths []string
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		paths = append(paths, r.URL.EscapedPath())
		if r.Method == http.MethodGet {
			assert.Equal(t, http.NoBody, r.Body)
		}
		switch {
		case strings.Contains(r.URL.Path, "/reactions/"):
			paths[len(paths)-1] = r.Method + " " + r.URL.EscapedPath()
			w.WriteHeader(204)
			return true
		case r.URL.Path == "/guilds/500/messages/search":
			assert.Equal(t, "needle", r.URL.Query().Get("content"))
			assert.Equal(t, "25", r.URL.Query().Get("limit"))
			assert.Equal(t, "25", r.URL.Query().Get("offset"))
			assert.Equal(t, "100", r.URL.Query().Get("slop"))
			writeJSON(t, w, map[string]any{"total_results": 1, "messages": [][]sdk.Message{{message(600, 400)}}})
			return true
		case r.URL.Path == "/channels/400/messages" && r.Method == "POST":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			assert.JSONEq(t, `{"content":"hello",`+postOptions+`}`, string(body))
			writeJSON(t, w, message(800, 400))
			return true
		case r.Method == http.MethodGet && (r.URL.Path == "/channels/400/messages" || r.URL.Path == "/channels/300/messages"):
			assert.Equal(t, url.Values{"limit": {"2"}, "before": {"700"}}, r.URL.Query())
			m := message(602, 400)
			if r.URL.Path == "/channels/400/messages" {
				m.Thread = &sdk.MessageThread{GuildThread: sdk.GuildThread{MessageCount: 3}}
			}
			m.CreatedAt = time.Unix(1000, 0)
			m.Type = sdk.MessageTypeReply
			m.MessageReference = &sdk.MessageReference{MessageID: new(snowflake.ID(601))}
			m.Reactions = []sdk.MessageReaction{{Emoji: sdk.Emoji{ID: 700, Name: "wave"}, Count: 2}}
			join := message(601, 400)
			join.Type, join.Content = sdk.MessageTypeUserJoin, ""
			writeJSON(t, w, []sdk.Message{m, join})
			return true
		case r.Method == http.MethodGet && r.URL.Path == "/channels/400/messages/300":
			writeJSON(t, w, message(300, 400))
			return true
		case r.Method == http.MethodGet && r.URL.Path == "/channels/300":
			writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400", "name": "Topic <@200>"})
			return true
		}
		return false
	})
	for _, tc := range []struct {
		thread string
		paths  []string
	}{
		{"", []string{"/channels/400/messages"}},
		{"300", []string{"/channels/400/messages/300", "/channels/300", "/channels/300/messages"}},
	} {
		args := map[string]any{"channel": "400", "limit": 2, "before": "700"}
		if tc.thread != "" {
			args["thread"] = tc.thread
		}
		start := len(paths)
		raw, err := callTool(t, a, "read", args)
		require.NoError(t, err)
		assert.Subset(t, paths[start:], tc.paths)
		assert.Contains(t, string(raw), `"channel_name":"room"`)
		assert.Contains(t, string(raw), time.Unix(1000, 0).Local().Format(time.RFC3339))
		assert.Contains(t, string(raw), `"reply_to":"601"`)
		assert.Contains(t, string(raw), `"reactions":[{"emoji":"wave:700","count":2}]`)
		assert.Contains(t, string(raw), `"next_before":"601"`)
		assert.NotContains(t, string(raw), `"message":"601"`)
		if tc.thread != "" {
			assert.Contains(t, string(raw), `"starter":[{"message":"300"`)
			assert.NotContains(t, string(raw), `"thread_message_count"`)
			var page struct {
				ThreadName string `json:"thread_name"`
			}
			require.NoError(t, json.Unmarshal(raw, &page))
			assert.Equal(t, "Topic <@200|reader>", page.ThreadName)
		} else {
			assert.NotContains(t, string(raw), `"starter"`)
			assert.Contains(t, string(raw), `"thread_message_count":3`)
		}
	}
	raw, err := callTool(t, a, "search", map[string]any{"channel": "400", "query": "needle", "limit": 25, "offset": 25})
	require.NoError(t, err)
	assert.Contains(t, string(raw), "hello")
	for _, emoji := range []string{"#️⃣", "custom:700"} {
		for remove, method := range map[bool]string{false: "PUT", true: "DELETE"} {
			_, err = callTool(t, a, "react", map[string]any{"channel": "400", "message": "600", "emoji": emoji, "remove": remove})
			require.NoError(t, err)
			assert.Equal(t, method+" /channels/400/messages/600/reactions/"+url.PathEscape(emoji)+"/@me", paths[len(paths)-1])
		}
	}
	raw, err = callTool(t, a, "send", map[string]string{"channel": "400", "text": "hello"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"channel_name":"room","ids":["800"]}`, string(raw))
	before := len(paths)
	_, err = callTool(t, a, "send", map[string]string{"channel": "400"})
	require.EqualError(t, err, "send requires text or paths")
	require.Len(t, paths, before)
	sent, err := a.history.ListOutbound(t.Context(), "chat:400:", 10)
	require.NoError(t, err)
	require.Len(t, sent, 1)
	assert.Equal(t, "800", sent[0].ID)
	for _, tc := range []struct {
		name string
		in   any
	}{
		{"send", map[string]any{"channel": "400", "text": "x", "broadcast": true}},
		{"search", map[string]any{"query": "x"}},
		{"search", map[string]any{"channel": "400", "query": "x", "limit": 26}},
		{"react", map[string]any{"channel": "400", "message": "600", "emoji": "x:invalid"}},
		{"read", map[string]any{"channel": "bad"}},
		{"read", map[string]any{"channel": "400", "limit": 101}},
	} {
		before := len(paths)
		_, err = callTool(t, a, tc.name, tc.in)
		require.Error(t, err)
		assert.Len(t, paths, before)
	}
}

func TestSearchResolvesChannelGuild(t *testing.T) {
	for _, tc := range []struct {
		name string
		typ  int
		fail bool
		want string
	}{
		{"guild", 0, false, ""},
		{"group dm", 3, false, "DM channels cannot be searched"},
		{"forbidden", 0, true, "Discord HTTP 403: 50013 Missing Permissions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var channels, searches int
			a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/channels/300":
					channels++
					if tc.fail {
						w.WriteHeader(http.StatusForbidden)
						writeJSON(t, w, map[string]any{"code": 50013, "message": "Missing\nPermissions"})
					} else {
						writeJSON(t, w, map[string]any{"id": "300", "type": tc.typ, "parent_id": "400", "guild_id": "500"})
					}
				case "/guilds/500/messages/search":
					searches++
					writeJSON(t, w, map[string]any{"total_results": 1, "messages": [][]sdk.Message{{message(600, 400)}}})
				default:
					return false
				}
				return true
			})
			for range 2 {
				raw, err := callTool(t, a, "search", map[string]string{"channel": "300", "query": "needle"})
				if tc.want == "" {
					require.NoError(t, err)
					assert.Contains(t, string(raw), "hello")
				} else {
					require.ErrorContains(t, err, tc.want)
					assert.NotContains(t, err.Error(), "Missing\nPermissions")
				}
			}
			if tc.fail {
				assert.Equal(t, 2, channels)
			} else {
				assert.Equal(t, 1, channels)
			}
			if tc.want == "" {
				assert.Equal(t, 2, searches)
			} else {
				assert.Zero(t, searches)
			}
		})
	}
}

func TestSearchSharesLocationCacheWithEvents(t *testing.T) {
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/guilds/500/messages/search" {
			return false
		}
		writeJSON(t, w, map[string]any{"total_results": 0, "messages": []any{}})
		return true
	})
	var workers sync.WaitGroup
	for i := range 20 {
		workers.Go(func() {
			_, err := callTool(t, a, "search", map[string]string{"channel": "400", "query": "needle"})
			assert.NoError(t, err)
		})
		workers.Go(func() {
			_, err := a.message(t.Context(), message(600, snowflake.ID(400+i)), false)
			assert.NoError(t, err)
		})
	}
	workers.Wait()
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFiles(t *testing.T) {
	bytes := []byte{0, 1, 2, 255}
	cdnStatus := http.StatusOK
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("Authorization"))
		assert.NotEqual(t, "/redirected", r.URL.Path)
		if cdnStatus != http.StatusOK {
			w.Header().Set("Location", "http://"+r.Host+"/redirected")
			w.WriteHeader(cdnStatus)
			return
		}
		_, _ = w.Write(bytes)
	}))
	defer cdn.Close()
	cdnBase, err := url.Parse(cdn.URL)
	require.NoError(t, err)
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/channels/400/messages/600" {
			m := message(600, 400)
			m.Attachments = []sdk.Attachment{{ID: 700, Filename: "binary.dat", URL: "https://cdn.discordapp.com/attachments/fresh?signature=secret"}}
			writeJSON(t, w, m)
			return true
		}
		if r.URL.Path == "/channels/300" && r.Method == http.MethodGet {
			writeJSON(t, w, map[string]any{"id": "300", "type": 11, "parent_id": "400", "name": "Topic"})
			return true
		}
		if (r.URL.Path == "/channels/400/messages" || r.URL.Path == "/channels/300/messages") && r.Method == http.MethodPost {
			require.NoError(t, r.ParseMultipartForm(1<<20))
			defer r.MultipartForm.RemoveAll()
			want := `{` + postOptions + `}`
			channel := snowflake.ID(400)
			if r.URL.Path == "/channels/300/messages" {
				channel = 300
				want = `{"content":"<@200>",` + postOptions + `}`
			}
			assert.JSONEq(t, want, r.FormValue("payload_json"))
			require.Len(t, r.MultipartForm.Value, 1)
			require.Len(t, r.MultipartForm.File, 1)
			require.Len(t, r.MultipartForm.File["files[0]"], 1)
			file, header, err := r.FormFile("files[0]")
			require.NoError(t, err)
			defer file.Close()
			assert.Equal(t, "binary.dat", header.Filename)
			data, err := io.ReadAll(file)
			require.NoError(t, err)
			assert.Equal(t, bytes, data)
			m := message(800, channel)
			m.Attachments = []sdk.Attachment{{ID: 701, Filename: "binary.dat"}}
			writeJSON(t, w, m)
			return true
		}
		return false
	})
	transport := a.files.HTTPClient().Transport
	a.files.HTTPClient().Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "cdn.discordapp.com" {
			clone := r.Clone(r.Context())
			u := *r.URL
			u.Scheme, u.Host = cdnBase.Scheme, cdnBase.Host
			clone.URL = &u
			return transport.RoundTrip(clone)
		}
		return transport.RoundTrip(r)
	})
	path := filepath.Join(t.TempDir(), "nested", "binary.dat")
	in := map[string]string{"file_ref": "chat:400:600:700", "path": path}
	_, err = callTool(t, a, "download_file", in)
	require.NoError(t, err)
	actual, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, bytes, actual)
	cdnStatus = http.StatusForbidden
	in["path"] = filepath.Join(t.TempDir(), "failed.dat")
	_, err = callTool(t, a, "download_file", in)
	require.Error(t, err)
	assert.NoFileExists(t, in["path"])
	cdnStatus = http.StatusFound
	_, err = callTool(t, a, "download_file", in)
	require.Error(t, err)
	assert.NoFileExists(t, in["path"])
	in["file_ref"] = "other:400:600:700"
	_, err = callTool(t, a, "download_file", in)
	require.Error(t, err)
	for _, tc := range []struct {
		args       map[string]any
		ref        string
		attachment string
	}{
		{map[string]any{"channel": "400", "paths": []string{path}}, "chat:400:", "chat:400:800:701"},
		{map[string]any{"channel": "400", "thread": "300", "paths": []string{path}, "text": "<@200|reader>"}, "chat:400:300", "chat:300:800:701"},
	} {
		raw, err := callTool(t, a, "send", tc.args)
		require.NoError(t, err)
		var result struct {
			ChannelName string `json:"channel_name"`
			ThreadName  string `json:"thread_name"`
			IDs         []string
			Attachments []domain.Attachment
		}
		require.NoError(t, json.Unmarshal(raw, &result))
		assert.Equal(t, "room", result.ChannelName)
		if tc.args["thread"] != nil {
			assert.Equal(t, "Topic", result.ThreadName)
		}
		assert.Equal(t, []string{"800"}, result.IDs)
		assert.Equal(t, []domain.Attachment{{Ref: tc.attachment, Name: "binary.dat"}}, result.Attachments)
		sent, err := a.history.ListOutbound(t.Context(), domain.ConversationRef(tc.ref), 1)
		require.NoError(t, err)
		require.Len(t, sent, 1)
		require.Len(t, sent[0].Message.Attachments, 1)
		assert.Equal(t, tc.attachment, sent[0].Message.Attachments[0].Ref)
		if tc.args["text"] != nil {
			assert.Equal(t, "<@200>", sent[0].Message.Text)
		}
	}
}

func TestPermissionAndCancellationErrors(t *testing.T) {
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(403)
		writeJSON(t, w, map[string]any{"code": 50013, "message": "fake-token"})
		return true
	})
	_, err := a.Send(t.Context(), "chat:400:", domain.OutboundMessage{Text: "hello"})
	require.ErrorContains(t, err, "HTTP 403")
	assert.NotContains(t, err.Error(), "fake-token")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = a.Send(ctx, "chat:400:", domain.OutboundMessage{Text: "hello"})
	require.ErrorIs(t, err, context.Canceled)
}

func TestToolPermissions(t *testing.T) {
	tools := (&adapter{name: "entry"}).Tools()
	require.Len(t, tools, 6)
	got := map[string]bool{}
	for _, tool := range tools {
		got[tool.Name] = tool.ReadOnly
	}
	require.Equal(t, map[string]bool{
		"entry_send":          false,
		"entry_edit":          false,
		"entry_read":          true,
		"entry_search":        true,
		"entry_react":         false,
		"entry_download_file": false,
	}, got)
}

func TestSearchVisibility(t *testing.T) {
	lists := 0
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/guilds/500/messages/search":
			var ms [][]sdk.Message
			for _, id := range []snowflake.ID{400, 401, 300, 301, 302, 999} {
				m := message(600, id)
				m.Content = "<@200>"
				ms = append(ms, []sdk.Message{m})
			}
			writeJSON(t, w, map[string]any{"messages": ms, "threads": []any{map[string]any{"id": "300", "type": 11, "parent_id": "400", "name": "thread"}, map[string]any{"id": "301", "type": 12, "parent_id": "400"}, map[string]any{"id": "302", "type": 11, "parent_id": "401"}}})
		case "/guilds/500/channels":
			lists++
			if lists == 2 {
				w.WriteHeader(403)
				writeJSON(t, w, map[string]int{"code": 50001})
				return true
			}
			_, _ = io.WriteString(w, `[{"id":"400","name":"room","type":0},{"id":"401","type":0,"name":"hidden","permission_overwrites":[{"id":"500","type":0,"deny":"1024","allow":"0"}]}]`)
		default:
			return false
		}
		return true
	})
	for i := range 2 {
		raw, err := callTool(t, a, "search", map[string]string{"channel": "400", "query": "test"})
		require.NoError(t, err)
		var page struct {
			Messages []struct {
				Private *bool
				Text    string
				Name    string `json:"channel_name"`
			}
		}
		require.NoError(t, json.Unmarshal(raw, &page))
		require.Len(t, page.Messages, 6)
		for j, m := range page.Messages {
			require.NotNil(t, m.Private)
			assert.Equal(t, i == 1 || j != 0 && j != 2, *m.Private)
			assert.Equal(t, "<@200|reader>", m.Text)
		}
		if i == 0 {
			assert.Equal(t, "room", page.Messages[0].Name)
		}
	}
}

func TestSendChannelNames(t *testing.T) {
	var posted string
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/guilds/500/channels":
			_, _ = io.WriteString(w, `[
				{"id":"400","type":0,"name":"general"}, {"id":"401","type":2,"name":"General"},
				{"id":"402","type":5,"name":"news"}, {"id":"403","type":15,"name":"news速報"},
				{"id":"404","type":16,"name":"art"}, {"id":"405","type":0,"name":"Art"}]`)
		case "/channels/400/messages":
			var body sdk.MessageCreate
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			posted = body.Content
			writeJSON(t, w, message(800, 400))
		default:
			return false
		}
		return true
	})
	_, err := callTool(t, a, "send", map[string]string{"channel": "400", "text": "#general #news #news速報へ #art [#general](https://x.example)"})
	require.NoError(t, err)
	assert.Equal(t, "<#400> <#402> <#403>へ #art [#general](https://x.example)", posted)
}

func TestSendNames(t *testing.T) {
	var posts []string
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/guilds/500/channels":
			_, _ = io.WriteString(w, `[{"id":"400","type":0,"name":"room"}]`)
		case "/guilds/500/members/search":
			assert.Equal(t, "1000", r.URL.Query().Get("limit"))
			assert.Contains(t, []string{"User", "Helper", "花", "（", "ア"}, r.URL.Query().Get("query"))
			writeJSON(t, w, []sdk.Member{{User: sdk.User{ID: 200, Username: "user", GlobalName: new("Helper Bot")}, Nick: new("花子")}})
		case "/guilds/500/members/200":
			writeJSON(t, w, sdk.Member{User: sdk.User{ID: 200, Username: "user"}, Nick: new("花|子")})
		case "/channels/400/messages", "/channels/900/messages":
			var post sdk.MessageCreate
			require.NoError(t, json.NewDecoder(r.Body).Decode(&post))
			posts = append(posts, post.Content)
			writeJSON(t, w, message(800, 400))
		default:
			return false
		}
		return true
	})
	seen := message(700, 400)
	seen.GuildID, seen.Author = new(snowflake.ID(500)), sdk.User{ID: 201, Username: "bob", GlobalName: new("アリス")}
	require.NoError(t, a.dispatch(t.Context(), gateway.EventMessageCreate{Message: seen}, func(context.Context, domain.InboundEvent) error { return nil }))
	const literal = "@here @everyone a@b.com `@literal #room` https://example.org/日本語@literal#room [@literal](https://example.org/a_(b))\n```\n<@200|old>\n```"
	raw, err := callTool(t, a, "send", map[string]string{"channel": "400", "text": "@アリスさん @（ https://x.example/a、@Userに @Helper Bot @花子と <@200|花子> #ROOMへ #unknown <#401|dup> <@&700|team> " + literal})
	require.NoError(t, err)
	var result struct{ Mentions []string }
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Contains(t, result.Mentions, "<@200|花子>")
	_, err = callTool(t, a, "send", map[string]string{"channel": "900", "text": "@literal #room <@200|reader>"})
	require.NoError(t, err)
	assert.Equal(t, []string{"<@201>さん @（ https://x.example/a、<@200>に <@200> <@200>と <@200> <#400>へ #unknown <#401> <@&700> " + literal, "@literal #room <@200>"}, posts)
}

func TestSendRejectsUncertainNamesBeforePosting(t *testing.T) {
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != "GET" || r.URL.Path == "/channels/300" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(403)
			writeJSON(t, w, map[string]int{"code": 50001})
			return true
		}
		if r.URL.Path != "/guilds/500/members/search" {
			return false
		}
		var matches []sdk.Member
		switch r.URL.Query().Get("query") {
		case "dup":
			matches = []sdk.Member{{User: sdk.User{ID: 201, Username: "dup"}}, {User: sdk.User{ID: 202, Username: "other"}, Nick: new("Dup")}}
		case "full":
			matches = make([]sdk.Member, 1000)
			matches[0].User = sdk.User{ID: 203, Username: "full"}
		}
		writeJSON(t, w, matches)
		return true
	})
	long := strings.Repeat("名", 33)
	_, err := callTool(t, a, "send", map[string]string{"channel": "400", "thread": "300", "text": "@田中太郎 @dup @full <@200|old> @" + long})
	require.Error(t, err)
	for _, want := range []string{"@田中太郎", "<@202|Dup>", "<@203|full>", "<@200|reader>", strings.Repeat("名", 32)} {
		assert.ErrorContains(t, err, want)
	}
	assert.NotContains(t, err.Error(), long)
}

func TestSendParts(t *testing.T) {
	paths := []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")}
	for _, path := range paths {
		require.NoError(t, os.WriteFile(path, []byte(path), 0600))
	}
	for _, fail := range []bool{false, true} {
		var posts []string
		a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/channels/400/messages" {
				return false
			}
			var post sdk.MessageCreate
			if len(posts) == 0 {
				require.NoError(t, json.NewDecoder(r.Body).Decode(&post))
			} else {
				require.NoError(t, r.ParseMultipartForm(1<<20))
				defer r.MultipartForm.RemoveAll()
				require.NoError(t, json.Unmarshal([]byte(r.FormValue("payload_json")), &post))
				require.Len(t, r.MultipartForm.File, 2)
				for i, path := range paths {
					headers := r.MultipartForm.File[fmt.Sprintf("files[%d]", i)]
					require.Len(t, headers, 1)
					assert.Equal(t, filepath.Base(path), headers[0].Filename)
				}
			}
			posts = append(posts, post.Content)
			if fail && len(posts) == 2 {
				w.WriteHeader(403)
				writeJSON(t, w, map[string]int{"code": 50001})
				return true
			}
			writeJSON(t, w, message(snowflake.ID(800+len(posts)), 400))
			return true
		})
		for _, invalid := range [][]string{{}, slices.Repeat(paths[:1], 11), {paths[0], t.TempDir()}} {
			_, err := callTool(t, a, "send", map[string]any{"channel": "400", "paths": invalid, "text": strings.Repeat("x", 2001)})
			require.Error(t, err)
			require.Empty(t, posts)
		}
		prefix := strings.Repeat("x", 1998)
		raw, err := callTool(t, a, "send", map[string]any{"channel": "400", "paths": paths, "text": prefix + "<@200|reader>"})
		if fail {
			require.ErrorContains(t, err, "801")
		} else {
			require.NoError(t, err)
			assert.Contains(t, string(raw), `"ids":["801","802"]`)
		}
		require.Len(t, posts, 2)
		assert.Equal(t, "<@200>", posts[1])
		assert.Equal(t, prefix, posts[0])
		sent, err := a.history.ListOutbound(t.Context(), "chat:400:", 10)
		require.NoError(t, err)
		if fail {
			require.Len(t, sent, 1)
			assert.Equal(t, "801", sent[0].ID)
			assert.Equal(t, prefix, sent[0].Message.Text)
		} else {
			require.Len(t, sent, 2)
		}
	}
}

func TestEdit(t *testing.T) {
	prefix := strings.Repeat("🙂", 997)
	var edits int
	a := testAdapter(t, Config{}, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/channels/300/messages/600" {
			return false
		}
		edits++
		assert.Equal(t, "PATCH", r.Method)
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.JSONEq(t, `{"content":"`+prefix+`<@200>",`+mentionOptions+`}`, string(body))
		writeJSON(t, w, message(600, 300))
		return true
	})
	edit := func(text string) (json.RawMessage, error) {
		return callTool(t, a, "edit", map[string]string{"channel": "300", "message": "600", "text": text})
	}
	_, err := edit(prefix + " <@200|reader>")
	require.ErrorContains(t, err, "2000")
	raw, err := edit(prefix + "<@200|reader>")
	require.NoError(t, err)
	require.JSONEq(t, `{"ok":true,"mentions":["<@200|reader>"]}`, string(raw))
	require.Equal(t, 1, edits)
}
