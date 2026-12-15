package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
)

func invoke(t *testing.T, a *adapter, name string, args any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(args)
	require.NoError(t, err)
	result, err := namedTool(t, a, name).Handler(t.Context(), data)
	require.NoError(t, err)
	return result
}

func namedTool(t *testing.T, a *adapter, name string) domain.Tool {
	t.Helper()
	for _, tool := range a.Tools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatal("tool not found", name)
	return domain.Tool{}
}

func TestReadTools(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		if r.URL.Path == "/search.messages" {
			require.Equal(t, "xoxp-test", r.Form.Get("token"))
		} else {
			require.Equal(t, "xoxb-test", r.Form.Get("token"))
			assert.NotContains(t, r.PostForm, "oldest")
			assert.NotContains(t, r.PostForm, "latest")
		}
		switch r.URL.Path {
		case "/users.info":
			_, _ = io.WriteString(w, `{"ok":true,"user":{"name":"member"}}`)
		case "/conversations.info":
			_, _ = io.WriteString(w, `{"ok":true,"channel":{"name":"general"}}`)
		case "/conversations.replies":
			require.Equal(t, "CTEST", r.Form.Get("channel"))
			require.Equal(t, "123.000001", r.Form.Get("ts"))
			if r.Form.Get("limit") == "1" {
				require.Empty(t, r.Form.Get("cursor"))
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "messages": []any{map[string]string{"ts": "123.000001", "text": strings.Repeat("界", 81) + "\nmore"}}})
				return
			}
			require.Equal(t, "next", r.Form.Get("cursor"))
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"user":"UMEMBER","text":"thread summary","ts":"124.000001","blocks":[
				{"type":"header","text":{"type":"plain_text","text":"Incident report"}},
				{"type":"section","text":{"type":"mrkdwn","text":"Service unavailable"},"fields":[{"type":"mrkdwn","text":"*Critical*"}]},
				{"type":"context","elements":[{"type":"mrkdwn","text":"Started at 12:00"},{"type":"image","image_url":"https://example.test/icon.png","alt_text":"Icon"},{"type":"plain_text","text":"Awaiting response"}]}
			]}],"has_more":true,"response_metadata":{"next_cursor":"later"}}`))
		case "/conversations.history":
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"text":"history","ts":"123.000001"}],"response_metadata":{"next_cursor":"next"}}`))
		case "/search.messages":
			require.Equal(t, "query", r.Form.Get("query"))
			require.Equal(t, "2", r.Form.Get("page"))
			_, _ = w.Write([]byte(`{"ok":true,"messages":{"total":2,"matches":[
				{"channel":{"id":"CTEST"},"text":"match","ts":"123.000001","permalink":"https://example.test/message"},
				{"channel":{"id":"CTEST"},"text":"","ts":"124.000001","blocks":[{"type":"section","text":{"type":"mrkdwn","text":"Block-only match"}}]}
			]}}`))
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
		}
	}, true)
	result := invoke(t, a, "slack_read", map[string]any{"channel": "CTEST", "thread_ts": "123.000001", "cursor": "next"})
	require.Contains(t, string(result), `"channel":"#general"`)
	require.Contains(t, string(result), `"thread":"`+strings.Repeat("界", 80)+`…"`)
	require.Contains(t, string(result), `"next_cursor":"later"`)
	require.Contains(t, string(result), `"text":"Incident report\nService unavailable\n*Critical*\nStarted at 12:00\nAwaiting response"`)
	require.Contains(t, string(invoke(t, a, "slack_read", map[string]string{"channel": "CTEST"})), `"text":"history"`)
	result = invoke(t, a, "slack_search", map[string]any{"query": "query", "page": 2})
	require.Contains(t, string(result), `"text":"match"`)
	require.Contains(t, string(result), `"text":"Block-only match"`)
}

func TestSearchChannelPrivacy(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/search.messages", r.URL.Path)
		_, _ = io.WriteString(w, `{"ok":true,"messages":{"total":4,"matches":[
			{"channel":{"id":"CPUBLIC","is_private":false}},
			{"channel":{"id":"CPRIVATE","is_private":true}},
			{"channel":{"id":"GGROUP","is_mpim":true}},
			{"channel":{"id":"DDIRECT"}}
		]}}`)
	}, true)
	result := invoke(t, a, "slack_search", map[string]string{"query": "report"})
	var response struct{ Matches []map[string]any }
	require.NoError(t, json.Unmarshal(result, &response))
	require.Len(t, response.Matches, 4)
	for i, want := range []bool{false, true, true, true} {
		match := response.Matches[i]
		assert.Equal(t, want, match["private"], "channel %s", match["channel"])
	}
}

func TestReadThreadFiltersTimeBounds(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/conversations.info" {
			_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
			return
		}
		assert.NotEqual(t, "1", r.FormValue("limit"))
		assert.Equal(t, "/conversations.replies", r.URL.Path)
		_, _ = io.WriteString(w, `{"ok":true,"messages":[
			{"text":"parent","ts":"9.000001"},
			{"text":"first reply","ts":"10.000001"},
			{"text":"second reply","ts":"10.000002"},
			{"text":"third reply","ts":"10.000003"}
		],"has_more":true,"response_metadata":{"next_cursor":"later"}}`)
	}, false)
	for _, tc := range []struct {
		name, oldest, latest string
		want                 []string
	}{
		{name: "unbounded", want: []string{"9.000001", "10.000001", "10.000002", "10.000003"}},
		{name: "oldest only", oldest: "10.000001", want: []string{"10.000002", "10.000003"}},
		{name: "latest only", latest: "10.000002", want: []string{"9.000001", "10.000001"}},
		{name: "both bounds", oldest: "10.000001", latest: "10.000003", want: []string{"10.000002"}},
		{name: "empty page", oldest: "10.000003", want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]string{"channel": "CTEST", "thread_ts": "9.000001"}
			if tc.oldest != "" {
				args["oldest"] = tc.oldest
			}
			if tc.latest != "" {
				args["latest"] = tc.latest
			}
			result := invoke(t, a, "slack_read", args)
			var response struct {
				Thread     string
				Messages   []struct{ TS string }
				HasMore    bool   `json:"has_more"`
				NextCursor string `json:"next_cursor"`
			}
			require.NoError(t, json.Unmarshal(result, &response))
			require.Equal(t, "parent", response.Thread)
			require.NotNil(t, response.Messages)
			timestamps := make([]string, 0, len(response.Messages))
			for _, message := range response.Messages {
				timestamps = append(timestamps, message.TS)
			}
			require.Equal(t, tc.want, timestamps)
			require.True(t, response.HasMore)
			require.Equal(t, "later", response.NextCursor)
		})
	}
}

func TestMergedToolSchemas(t *testing.T) {
	str := map[string]any{"type": "string", "minLength": 1}
	boolean := map[string]any{"type": "boolean"}
	for _, tc := range []struct {
		name       string
		properties map[string]any
		required   []string
	}{
		{"slack_read", map[string]any{"channel": str, "thread_ts": str, "cursor": str, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
			"oldest": map[string]any{"type": "string", "minLength": 1, "description": "Read only messages after this message ts."},
			"latest": map[string]any{"type": "string", "minLength": 1, "description": "Read only messages before this message ts."}}, []string{"channel"}},
		{"slack_react", map[string]any{"channel": str, "timestamp": str, "emoji": str, "remove": boolean}, []string{"channel", "timestamp", "emoji"}},
		{"slack_set_status", map[string]any{"channel": str, "thread_ts": str, "timestamp": str,
			"status": map[string]any{"type": "string", "maxLength": 50},
			"title":  map[string]any{"type": "string", "minLength": 1, "maxLength": 200, "description": "Short summary shown as the thread's title."}}, []string{"channel", "status"}},
		{"slack_send", map[string]any{"choices": map[string]any{"type": "array", "minItems": 1, "maxItems": 5, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 75}}, "channel": str, "thread_ts": str, "text": str, "path": str, "title": str, "broadcast": boolean, "confirm_mentions": boolean}, []string{"channel"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, err := json.Marshal(map[string]any{"type": "object", "properties": tc.properties, "required": tc.required, "additionalProperties": false})
			require.NoError(t, err)
			require.JSONEq(t, string(want), string(namedTool(t, &adapter{name: "slack"}, tc.name).InputSchema))
		})
	}
}

func TestSendRejectsInvalidInput(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input called Slack API %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}, false)
	send := namedTool(t, a, "slack_send")
	for _, tc := range []struct{ args, want string }{
		{`{"channel":"CTEST"}`, "send requires text or path"},
		{`{"channel":"CTEST","text":"caption","title":"file"}`, "title requires path"},
	} {
		result, err := send.Handler(t.Context(), json.RawMessage(tc.args))
		require.EqualError(t, err, tc.want)
		require.Nil(t, result)
	}
}

func TestReadToolsTables(t *testing.T) {
	const message = `{"text":"Report <@U_PEER>","ts":"123.000001","blocks":[{"type":"table","rows":[
		[{"type":"raw_text","text":"Person"},{"type":"raw_text","text":"Count"}],
        [{"type":"raw_text","text":"<@U_PEER>"},{"type":"raw_number","value":3}],
        [{"type":"raw_text","text":"<@U_PEER|old>"},{"type":"raw_number","value":1}]
	]}]}`
	const want = `Report <@U_PEER|A|B &gt; C>

| Person | Count |
| --- | --- |
| <@U_PEER\|A\|B &gt; C> | 3 |
| <@U_PEER\|A\|B &gt; C> | 1 |`
	for _, tc := range []struct {
		name, path string
		args       map[string]string
	}{
		{"slack_read", "/conversations.replies", map[string]string{"channel": "CTEST", "thread_ts": "123.000001"}},
		{"slack_read", "/conversations.history", map[string]string{"channel": "CTEST"}},
		{"slack_search", "/search.messages", map[string]string{"query": "report"}},
	} {
		t.Run(tc.path[1:], func(t *testing.T) {
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/users.info" {
					require.Equal(t, "U_PEER", r.FormValue("user"))
					_, _ = io.WriteString(w, `{"ok":true,"user":{"profile":{"display_name":"A|B > C"}}}`)
					return
				}
				if r.URL.Path == "/conversations.info" {
					_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
					return
				}
				require.Equal(t, tc.path, r.URL.Path)
				messages := "[" + message + "]"
				if tc.path == "/search.messages" {
					messages = `{"matches":` + messages + `,"total":1}`
				}
				_, _ = io.WriteString(w, `{"ok":true,"messages":`+messages+`}`)
			}, true)
			result := invoke(t, a, tc.name, tc.args)
			var response struct {
				Messages, Matches []struct{ Text string }
			}
			require.NoError(t, json.Unmarshal(result, &response))
			messages := append(response.Messages, response.Matches...)
			require.Len(t, messages, 1)
			require.Equal(t, want, messages[0].Text)
		})
	}
}

func TestReadToolsReactions(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/conversations.info" {
			_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
			return
		}
		require.Equal(t, "/conversations.history", r.URL.Path)
		_, _ = w.Write([]byte(`{"ok":true,"messages":[
			{"text":"reacted","ts":"123.000001","reactions":[{"name":"white_check_mark","count":3,"users":["UMEMBER"]},{"name":"eyes","count":1,"users":["UMEMBER"]}]},
			{"text":"unreacted","ts":"124.000001"},
			{"text":"empty reactions","ts":"125.000001","reactions":[]}
		]}`))
	}, false)
	result := invoke(t, a, "slack_read", map[string]string{"channel": "CTEST"})
	require.JSONEq(t, `{"channel":"CTEST","has_more":false,"next_cursor":"","messages":[
		{"text":"reacted","ts":"123.000001","reactions":[{"name":"white_check_mark","count":3},{"name":"eyes","count":1}]},
		{"text":"unreacted","ts":"124.000001"},
		{"text":"empty reactions","ts":"125.000001"}
	]}`, string(result))
}

func TestReadToolsAttachments(t *testing.T) {
	for _, tool := range []struct {
		name string
		path string
		key  string
		args map[string]string
	}{
		{name: "slack_read", path: "/conversations.replies", key: "messages", args: map[string]string{"channel": "CTEST", "thread_ts": "123.000001"}},
		{name: "slack_read", path: "/conversations.history", key: "messages", args: map[string]string{"channel": "CTEST"}},
		{name: "slack_search", path: "/search.messages", key: "matches", args: map[string]string{"query": "alert"}},
	} {
		t.Run(tool.path[1:], func(t *testing.T) {
			for _, tc := range []struct {
				name        string
				attachments string
				want        []map[string]string
			}{
				{name: "absent"},
				{name: "full", attachments: `[{"title":"Service alert","text":"Service unavailable","fallback":"Service failed","color":"danger"}]`, want: []map[string]string{{"title": "Service alert", "text": "Service unavailable", "fallback": "Service failed"}}},
				{name: "mixed", attachments: `[{},{"title":"First alert"},{"color":"danger"},{"text":"Second alert"},{"fallback":"Fallback alert"},{"title":"First alert"}]`, want: []map[string]string{{"title": "First alert"}, {"text": "Second alert"}, {"fallback": "Fallback alert"}, {"title": "First alert"}}},
				{name: "Chatbot finding", attachments: chatbotAttachmentsJSON, want: []map[string]string{{"text": chatbotBlockText}}},
				{
					name:        "blocks replace legacy fields",
					attachments: `[{"title":"Title","text":"Text","fallback":"Fallback","blocks":[{"type":"section","text":{"type":"mrkdwn","text":"Details"}}]}]`,
					want:        []map[string]string{{"text": "Details"}},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					message := map[string]any{"text": "", "ts": "123.000001"}
					if tc.attachments != "" {
						message["attachments"] = json.RawMessage(tc.attachments)
					}
					a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path == "/conversations.info" {
							_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
							return
						}
						require.Equal(t, tool.path, r.URL.Path)
						var messages any = []any{message}
						if tool.key == "matches" {
							messages = map[string]any{"total": 1, "matches": messages}
						}
						require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"ok": true, "messages": messages}))
					}, true)
					result := invoke(t, a, tool.name, tool.args)
					var response map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(result, &response))
					var messages []json.RawMessage
					require.NoError(t, json.Unmarshal(response[tool.key], &messages))
					require.Len(t, messages, 1)
					want := map[string]any{"text": "", "ts": "123.000001"}
					if tool.key == "matches" {
						want["channel"], want["user"], want["permalink"] = "", "", ""
						want["private"] = false
					}
					if tc.want != nil {
						want["attachments"] = tc.want
					}
					expected, err := json.Marshal(want)
					require.NoError(t, err)
					require.JSONEq(t, string(expected), string(messages[0]))
				})
			}
		})
	}
}

func TestDownloadRawBytes(t *testing.T) {
	body := []byte{0, 255, 0x89, 'P', 'N', 'G', '\r', '\n'}
	fail := false
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files.info":
			require.NoError(t, r.ParseForm())
			require.Equal(t, "xoxp-test", r.Form.Get("token"))
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "file": map[string]string{"id": "FTEST", "url_private_download": "http://" + r.Host + "/download"}})
		case "/download":
			require.Equal(t, "Bearer xoxp-test", r.Header.Get("Authorization"))
			if fail {
				w.WriteHeader(403)
				return
			}
			_, _ = w.Write(body)
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
		}
	}, true)
	path := filepath.Join(t.TempDir(), "raw.png")
	invoke(t, a, "slack_download_file", map[string]string{"file_id": "FTEST", "path": path})
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, body, got)
	_, err = a.download(t.Context(), toolInput{FileID: "FTEST", Path: path})
	require.ErrorIs(t, err, os.ErrExist)
	t.Run("missing parent directories", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "a", "b", "file")
		invoke(t, a, "slack_download_file", map[string]string{"file_id": "FTEST", "path": path})
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, body, got)
		for _, parent := range []string{filepath.Join(dir, "a"), filepath.Dir(path)} {
			info, err := os.Stat(parent)
			require.NoError(t, err)
			require.True(t, info.IsDir())
			require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
		}
	})
	fail = true
	path = filepath.Join(t.TempDir(), "denied.png")
	_, err = a.download(t.Context(), toolInput{FileID: "FTEST", Path: path})
	require.Error(t, err)
	_, err = os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestSendUploadAndHistory(t *testing.T) {
	const name = "support_2"
	body := []byte{0, 255, 'p', 'i', 'c'}
	path := filepath.Join(t.TempDir(), "image.png")
	require.NoError(t, os.WriteFile(path, body, 0o600))
	missingInfo := false
	botReadScope := true
	a := apiInstance(t, name, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/upload" {
			require.Equal(t, "Bearer xoxb-test", r.Header.Get("Authorization"))
			file, _, err := r.FormFile("file")
			require.NoError(t, err)
			defer file.Close()
			got, err := io.ReadAll(file)
			require.NoError(t, err)
			require.Equal(t, body, got)
			_, _ = w.Write([]byte(`ok`))
			return
		}
		require.NoError(t, r.ParseForm())
		if r.URL.Path != "/files.info" {
			require.Equal(t, "xoxb-test", r.Form.Get("token"))
		}
		switch r.URL.Path {
		case "/assistant.threads.setStatus":
			_, _ = io.WriteString(w, `{"ok":true}`)
		case "/conversations.info":
			_, _ = io.WriteString(w, `{"ok":true,"channel":{"name":"photos"}}`)
		case "/conversations.replies":
			require.Equal(t, "1", r.Form.Get("limit"))
			_, _ = io.WriteString(w, `{"ok":true,"messages":[{"ts":"123.000001","text":" Photo thread \nmore"}]}`)
		case "/files.getUploadURLExternal":
			require.Equal(t, url.Values{"token": {"xoxb-test"}, "filename": {"image.png"}, "length": {"5"}}, r.PostForm)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "file_id": "FTEST", "upload_url": "http://" + r.Host + "/upload"})
		case "/files.completeUploadExternal":
			want := url.Values{"token": {"xoxb-test"}, "channel_id": {"CTEST"}, "thread_ts": {"123.000001"}, "files": {`[{"id":"FTEST","title":"Photo"}]`}}
			if !missingInfo {
				want.Set("blocks", `[{"type":"markdown","text":"**photo**"}]`)
			}
			require.Equal(t, want, r.PostForm)
			_, _ = w.Write([]byte(`{"ok":true,"files":[{"id":"FTEST","title":"Photo"}]}`))
		case "/files.info":
			if !botReadScope && r.Form.Get("token") == "xoxb-test" {
				_, _ = w.Write([]byte(`{"ok":false,"error":"missing_scope"}`))
				return
			}
			if missingInfo || (botReadScope && r.Form.Get("token") != "xoxb-test") {
				_, _ = w.Write([]byte(`{"ok":false,"error":"file_not_found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"file":{"id":"FTEST","permalink":"https://example.test/file"}}`))
		case "/chat.postMessage":
			require.Equal(t, url.Values{
				"token":           {"xoxb-test"},
				"channel":         {"CTEST"},
				"thread_ts":       {"123.000001"},
				"reply_broadcast": {"true"},
				"unfurl_links":    {"false"},
				"unfurl_media":    {"false"},
				"markdown_text":   {"[Photo](https://example.test/file)"},
			}, r.PostForm)
			_, _ = w.Write([]byte(`{"ok":true,"ts":"124.000001"}`))
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
		}
	}, true)
	args := map[string]string{"channel": "CTEST", "thread_ts": "123.000001", "path": path, "title": "Photo", "text": "**photo**"}
	status := toolInput{Channel: args["channel"], Thread: args["thread_ts"], Status: "Uploading"}
	_, err := a.setStatus(t.Context(), status)
	require.NoError(t, err)
	result := invoke(t, a, name+"_send", args)
	_, err = a.updateStatus(t.Context(), status)
	require.ErrorContains(t, err, "no active status")
	require.JSONEq(t, `{"channel":"#photos","thread":"Photo thread","id":"FTEST","permalink":"https://example.test/file"}`, string(result))
	result = invoke(t, a, name+"_send", map[string]any{"channel": "CTEST", "thread_ts": "123.000001", "text": "[Photo](https://example.test/file)", "broadcast": true})
	require.JSONEq(t, `{"channel":"#photos","thread":"Photo thread","id":"124.000001"}`, string(result))
	sends, err := a.history.ListOutbound(t.Context(), Conversation(name, "CTEST", "123.000001"), 10)
	require.NoError(t, err)
	require.Len(t, sends, 2)
	require.Equal(t, "FTEST", sends[1].Message.Attachments[0].Ref)
	botReadScope = false
	result = invoke(t, a, name+"_send", args)
	require.JSONEq(t, `{"channel":"#photos","thread":"Photo thread","id":"FTEST","permalink":"https://example.test/file"}`, string(result))
	missingInfo = true
	delete(args, "text")
	result = invoke(t, a, name+"_send", args)
	require.JSONEq(t, `{"channel":"#photos","thread":"Photo thread","id":"FTEST","warning":"The file was posted, but the permalink is unavailable. Do not send the file again."}`, string(result))
	sends, err = a.history.ListOutbound(t.Context(), Conversation(name, "CTEST", "123.000001"), 10)
	require.NoError(t, err)
	require.Len(t, sends, 4)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, a.record(ctx, "already-posted", Conversation(name, "CTEST", ""), domain.OutboundMessage{Text: "posted"}))
}

func TestReact(t *testing.T) {
	for _, tt := range []struct {
		name  string
		emoji string
		code  string
		path  string
	}{
		{name: "add", emoji: ":eyes:", path: "/reactions.add"},
		{name: "remove", emoji: "::eyes::", path: "/reactions.remove"},
		{name: "absent", emoji: ":eyes:", path: "/reactions.remove", code: "no_reaction"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			a := apiInstance(t, "support_2", func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, tt.path, r.URL.Path)
				require.NoError(t, r.ParseForm())
				require.Equal(t, url.Values{
					"token":     {"xoxb-test"},
					"channel":   {"CTEST"},
					"timestamp": {"124.000001"},
					"name":      {"eyes"},
				}, r.PostForm)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": tt.code == "", "error": tt.code})
			}, true)
			tool := namedTool(t, a, "support_2_react")
			input := map[string]any{"channel": "CTEST", "timestamp": "124.000001", "emoji": tt.emoji}
			if tt.path == "/reactions.remove" {
				input["remove"] = true
			}
			args, err := json.Marshal(input)
			require.NoError(t, err)
			result, err := tool.Handler(t.Context(), args)
			if tt.code == "" {
				require.NoError(t, err)
				require.JSONEq(t, `{"ok":true}`, string(result))
			} else {
				require.EqualError(t, err, "remove Slack reaction failed: "+tt.code)
				require.Nil(t, result)
			}
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestEdit(t *testing.T) {
	const markdown = "**Corrected**\n- [Details](https://example.test) & notes"
	const invalid = "set exactly one of text or broadcast: true"
	for _, tc := range []struct {
		name                        string
		args                        map[string]any
		field, value, code, wantErr string
	}{
		{name: "own message", args: map[string]any{"text": markdown}, field: "markdown_text", value: markdown},
		{name: "other message", args: map[string]any{"text": markdown}, field: "markdown_text", value: markdown, code: "cant_update_message", wantErr: "edit Slack message failed: cant_update_message"},
		{name: "broadcast reply", args: map[string]any{"broadcast": true}, field: "reply_broadcast", value: "true"},
		{name: "cannot broadcast", args: map[string]any{"broadcast": true}, field: "reply_broadcast", value: "true", code: "cant_broadcast_message", wantErr: "edit Slack message failed: cant_broadcast_message"},
		{name: "both", args: map[string]any{"text": markdown, "broadcast": true}, wantErr: invalid},
		{name: "neither", args: map[string]any{}, wantErr: invalid},
		{name: "broadcast false alone", args: map[string]any{"broadcast": false}, wantErr: invalid},
		{name: "broadcast false with text", args: map[string]any{"broadcast": false, "text": markdown}, field: "markdown_text", value: markdown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			a := apiInstance(t, "support_2", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/reactions.get" {
					_, _ = io.WriteString(w, `{"ok":true,"type":"message","message":{"ts":"124.000001"}}`)
					return
				}
				calls.Add(1)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/chat.update", r.URL.Path)
				require.Empty(t, r.URL.RawQuery)
				require.NoError(t, r.ParseForm())
				require.Equal(t, url.Values{
					"token":   {"xoxb-test"},
					"channel": {"CTEST"},
					"ts":      {"124.000001"},
					tc.field:  {tc.value},
				}, r.PostForm)
				if tc.code == "" {
					_, _ = io.WriteString(w, `{"ok":true}`)
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": tc.code})
				}
			}, true)
			var tool domain.Tool
			for _, candidate := range a.Tools() {
				if candidate.Name == "support_2_edit" {
					tool = candidate
				}
			}
			require.NotNil(t, tool.Handler)
			tc.args["channel"] = "CTEST"
			tc.args["timestamp"] = "124.000001"
			args, err := json.Marshal(tc.args)
			require.NoError(t, err)
			result, err := tool.Handler(t.Context(), args)
			if tc.wantErr == "" {
				require.NoError(t, err)
				require.JSONEq(t, `{"ok":true}`, string(result))
			} else {
				require.EqualError(t, err, tc.wantErr)
				require.Nil(t, result)
			}
			if tc.field == "" {
				require.Zero(t, calls.Load())
			} else {
				require.EqualValues(t, 1, calls.Load())
			}
		})
	}
}

func TestSetStatus(t *testing.T) {
	for _, code := range []string{"", "not_in_channel"} {
		t.Run(code, func(t *testing.T) {
			var calls atomic.Int32
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/assistant.threads.setStatus", r.URL.Path)
				require.NoError(t, r.ParseForm())
				require.Equal(t, url.Values{
					"token":            {"xoxb-test"},
					"channel_id":       {"CTEST"},
					"thread_ts":        {"123.000001"},
					"status":           {"Looking into it, one moment…"},
					"loading_messages": {`["Looking into it, one moment…"]`},
				}, r.PostForm)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": code == "", "error": code})
			}, true)
			defer a.Shutdown(t.Context())
			tool := namedTool(t, a, "slack_set_status")
			result, err := tool.Handler(t.Context(), json.RawMessage(`{"channel":"CTEST","thread_ts":"123.000001","status":"Looking into it, one moment…"}`))
			if code == "" {
				require.NoError(t, err)
				require.JSONEq(t, `{"ok":true}`, string(result))
				_, err = tool.Handler(t.Context(), json.RawMessage(`{"channel":"slack:CTEST:123.000001","thread_ts":"123.000001","status":"Looking into it, one moment…"}`))
				require.ErrorContains(t, err, "channel must be a bare Slack channel ID")
			} else {
				require.ErrorContains(t, err, code)
				require.Nil(t, result)
			}
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestSetStatusTitle(t *testing.T) {
	for _, code := range []string{"", "missing_scope"} {
		t.Run(code, func(t *testing.T) {
			var statuses, renames atomic.Int32
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/assistant.threads.setStatus":
					statuses.Add(1)
					_, _ = io.WriteString(w, `{"ok":true}`)
				case "/agents.sessions.rename":
					renames.Add(1)
					assert.Equal(t, http.MethodPost, r.Method)
					assert.NoError(t, r.ParseForm())
					assert.Equal(t, url.Values{
						"token": {"xoxb-test"}, "channel_id": {"CTEST"},
						"thread_ts": {"123.000001"}, "title": {"Build & deploy"},
					}, r.PostForm)
					_ = json.NewEncoder(w).Encode(map[string]any{"ok": code == "", "error": code})
				default:
					t.Errorf("unexpected API %s", r.URL.Path)
				}
			}, true)
			defer a.Shutdown(t.Context())
			result := invoke(t, a, "slack_set_status", map[string]string{
				"channel": "CTEST", "thread_ts": "123.000001", "status": "Checking", "title": "Build & deploy",
			})
			require.JSONEq(t, `{"ok":true}`, string(result))
			require.EqualValues(t, 1, statuses.Load())
			require.EqualValues(t, 1, renames.Load())
		})
	}
}

func TestHistoryTokenFallbackAndErrors(t *testing.T) {
	for _, path := range []string{"/conversations.history", "/conversations.replies"} {
		for _, code := range []string{"not_in_channel", "channel_not_found", "missing_scope"} {
			t.Run(path[1:]+"/"+code, func(t *testing.T) {
				var tokens []string
				a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, r.ParseForm())
					if r.URL.Path == "/conversations.info" {
						_, _ = io.WriteString(w, `{"ok":false,"error":"missing_scope"}`)
						return
					}
					if r.URL.Path == "/conversations.replies" && r.Form.Get("limit") == "1" {
						_, _ = io.WriteString(w, `{"ok":true,"messages":[]}`)
						return
					}
					assert.Equal(t, path, r.URL.Path)
					token := r.Form.Get("token")
					want := url.Values{"channel": {"DTEST"}, "oldest": {"123.000002"}, "latest": {"124.000001"}, "cursor": {"next"}, "limit": {"37"}, "token": {token}, "inclusive": {"0"}, "include_all_metadata": {"0"}}
					if path == "/conversations.replies" {
						want.Set("ts", "123.000001")
					}
					assert.Equal(t, want, r.PostForm)
					tokens = append(tokens, token)
					if token == "xoxb-test" {
						_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": code})
						return
					}
					_, _ = w.Write([]byte(`{"ok":true,"messages":[]}`))
				}, true)
				args := map[string]any{"channel": "DTEST", "oldest": "123.000002", "latest": "124.000001", "cursor": "next", "limit": 37}
				if path == "/conversations.replies" {
					args["thread_ts"] = "123.000001"
				}
				raw, err := json.Marshal(args)
				require.NoError(t, err)
				_, err = namedTool(t, a, "slack_read").Handler(t.Context(), raw)
				if code == "missing_scope" {
					require.ErrorContains(t, err, code)
				} else {
					require.NoError(t, err)
				}
				expected := []string{"xoxb-test"}
				if code == "not_in_channel" || code == "channel_not_found" {
					expected = append(expected, "xoxp-test")
				}
				require.Equal(t, expected, tokens)
			})
		}
	}
}

func TestToolPermissions(t *testing.T) {
	type permissions struct{ mainSessionOnly, readOnly bool }
	got := map[string]permissions{}
	for _, tool := range (&adapter{name: "entry"}).Tools() {
		got[tool.Name] = permissions{tool.MainSessionOnly, tool.ReadOnly}
	}
	require.Equal(t, map[string]permissions{
		"entry_read":          {readOnly: true},
		"entry_search":        {readOnly: true},
		"entry_download_file": {},
		"entry_send":          {mainSessionOnly: true},
		"entry_edit":          {mainSessionOnly: true},
		"entry_update_status": {},
		"entry_set_status":    {mainSessionOnly: true},
		"entry_react":         {mainSessionOnly: true},
	}, got)
}

func TestReadableMentions(t *testing.T) {
	const raw = "<@U_TEST> <@U_TEST|old> <@U_MISSING|old> <@U_MISSING> <#C1> <!channel> <!subteam^S1>"
	const want = "<@U_TEST|Team member> <@U_TEST|Team member> <@U_MISSING> <@U_MISSING> <#C1> <!channel> <!subteam^S1>"
	for _, tool := range []string{"read", "search"} {
		t.Run(tool, func(t *testing.T) {
			msg := map[string]any{
				"text": raw, "user": "U_TEST", "ts": "1.0",
				"attachments": []any{
					map[string]string{"title": raw, "text": raw, "fallback": raw},
					map[string]any{"blocks": []any{map[string]any{"type": "section", "text": map[string]string{"type": "mrkdwn", "text": raw}}}},
				},
			}
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users.info":
					if r.FormValue("user") == "U_TEST" {
						_, _ = io.WriteString(w, `{"ok":true,"user":{"name":"handle","real_name":"Real","profile":{"display_name":"Team member"}}}`)
					} else {
						_, _ = io.WriteString(w, `{"ok":false,"error":"user_not_found"}`)
					}
				case "/conversations.info":
					_, _ = io.WriteString(w, `{"ok":true,"channel":{"is_im":true,"user":"U_TEST"}}`)
				case "/conversations.replies":
					require.NotEqual(t, "1", r.FormValue("limit"))
					_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "messages": []any{msg}})
				case "/search.messages":
					_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "messages": map[string]any{"matches": []any{msg}}})
				default:
					t.Errorf("unexpected API %s", r.URL.Path)
				}
			}, true)
			args := map[string]string{"query": "term"}
			if tool == "read" {
				args = map[string]string{"channel": "D_TEST", "thread_ts": "1.0"}
			}
			result := invoke(t, a, "slack_"+tool, args)
			var response struct {
				Channel, Thread   string
				Messages, Matches []messageView
			}
			require.NoError(t, json.Unmarshal(result, &response))
			if tool == "read" {
				assert.Equal(t, "Team member", response.Channel)
				assert.Equal(t, string([]rune(want)[:80])+"…", response.Thread)
			}
			messages := append(response.Messages, response.Matches...)
			require.Len(t, messages, 1)
			assert.Equal(t, "<@U_TEST|Team member>", messages[0].User)
			assert.Equal(t, want, messages[0].Text)
			assert.Equal(t, []attachmentView{{Title: want, Text: want, Fallback: want}, {Text: want}}, messages[0].Attachments)
		})
	}
}

func TestMarkdownLimit(t *testing.T) {
	text := strings.Repeat("界", 12000)
	for _, tool := range []string{"slack_send", "slack_edit"} {
		t.Run(tool, func(t *testing.T) {
			a := apiAdapter(t, func(_ http.ResponseWriter, r *http.Request) {
				t.Errorf("oversized text called %s", r.URL.Path)
			}, false)
			args := map[string]string{"channel": "CTEST", "text": text + "界"}
			if tool == "slack_edit" {
				args["timestamp"] = "1.0"
			}
			data, err := json.Marshal(args)
			require.NoError(t, err)
			_, err = namedTool(t, a, tool).Handler(t.Context(), data)
			require.ErrorContains(t, err, "12000 characters")
		})
	}
	t.Run("at limit", func(t *testing.T) {
		a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/chat.postMessage":
				assert.Equal(t, text, r.FormValue("markdown_text"))
				_, _ = io.WriteString(w, `{"ok":true,"ts":"1.0"}`)
			case "/conversations.info":
				_, _ = io.WriteString(w, `{"ok":true,"channel":{"name":"test"}}`)
			default:
				t.Errorf("unexpected API %s", r.URL.Path)
			}
		}, false)
		result := invoke(t, a, "slack_send", map[string]string{"channel": "CTEST", "text": text})
		require.Contains(t, string(result), "1.0")
	})
}
