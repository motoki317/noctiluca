package slack

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const peerJSON = `{"id":"U_PEER","name":"peer","real_name":"Peer Reader","profile":{"display_name":"P|Q > R"}}`
const membersJSON = `{"ok":true,"members":[` + peerJSON + `,{"id":"U_BOT","name":"robot","real_name":"Shared","is_bot":true},{"id":"U_OTHER","name":"other","real_name":"Shared"},{"id":"U_OLD","name":"former","deleted":true},{"id":"U_TYPES","name":"types"},{"id":"U_NEW","name":"new","profile":{"display_name":"New User"},"real_name":"New Person"},{"id":"U_OWNER","name":"owner"}]}`

func TestBoundaryValidNames(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users.list" {
			t.Errorf("unexpected %s", r.URL.Path)
			http.Error(w, "unexpected request", 500)
			return
		}
		fmt.Fprint(w, `{"ok":true,"members":[{"id":"U_ONE","name":"peer","profile":{"display_name":"Peer T"}},{"id":"U_TWO","name":"two","profile":{"display_name":"Peer A"}}]}`)
	}, false)
	for _, tc := range []struct{ text, want string }{
		{"@peer thanks", "<@U_ONE> thanks"},
		{"@peer another question", "<@U_ONE> another question"},
		{"@peer t here", "<@U_ONE> here"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			got, _, err := a.resolveText(t.Context(), tc.text)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	_, err := a.sendTool(t.Context(), toolInput{Channel: "C_TEST", Text: "@peer a quick question"})
	require.ErrorContains(t, err, "ambiguous @peer a: U_ONE (Peer T / peer), U_TWO (Peer A / two)")
	require.ErrorContains(t, err, "Nothing was posted")
}

func TestBareURLs(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected %s", r.URL.Path)
		http.Error(w, "unexpected request", 500)
	}, false)
	for _, tc := range []struct{ text, want string }{
		{"CIも通ってる：https://example.test/pull/49", "CIも通ってる：<https://example.test/pull/49>"},
		{"PR（https://example.test/a）、https://example.test/b。", "PR（<https://example.test/a>）、<https://example.test/b>。"},
		{"See https://example.test/a?b=1&c=2, (https://example.test/d).", "See <https://example.test/a?b=1&c=2>, (<https://example.test/d>)."},
		{text: "[https://example.test](https://example.test) <https://example.test|x> `https://example.test`\n```\nhttps://example.test\n```"},
	} {
		if tc.want == "" {
			tc.want = tc.text
		}
		got, _, err := a.resolveText(t.Context(), tc.text)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
}

func TestInlineCodeParagraphBoundary(t *testing.T) {
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users.info" {
			t.Errorf("unexpected %s", r.URL.Path)
			http.Error(w, "unexpected request", 500)
			return
		}
		fmt.Fprint(w, `{"ok":true,"user":`+peerJSON+`}`)
	}, false)
	for _, sep := range []string{"\n\n", "\r\n \t\r\n", "\r\r"} {
		_, err := a.sendTool(t.Context(), toolInput{Channel: "C_TEST", Text: "Press ` to open." + sep + "Ask <@U_PEER|wrong> about `help`."})
		require.ErrorContains(t, err, "does not match U_PEER")
	}
	const span = "`first line\r\n<@U_PEER|wrong>`"
	got, ms, err := a.resolveText(t.Context(), span)
	require.NoError(t, err)
	require.Equal(t, span, got)
	require.Empty(t, ms)
}

func TestMentionLookupFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		retry      bool
	}{
		{"missing", `{"ok":false,"error":"user_not_found"}`, 200, false},
		{"deleted", `{"ok":true,"user":{"name":"former","deleted":true}}`, 200, false},
		{"rate limited", "", 429, true}, {"unavailable", "", 503, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/users.info" {
					t.Errorf("unexpected %s", r.URL.Path)
					http.Error(w, "unexpected request", 500)
					return
				}
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}, false)
			_, err := a.sendTool(t.Context(), toolInput{Channel: "C_TEST", Text: "<@U_PEER|peer>"})
			require.ErrorContains(t, err, "<@U_PEER|peer>")
			require.ErrorContains(t, err, "Nothing was posted")
			if tc.retry {
				require.ErrorContains(t, err, "lookup failed")
				require.ErrorContains(t, err, "retry")
				require.NotContains(t, err.Error(), "copy")
			} else {
				require.ErrorContains(t, err, "cannot identify")
			}
		})
	}
}

func TestOutgoingMentions(t *testing.T) {
	var payloads []string
	lists := 0
	renamed := false
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users.info":
			if r.FormValue("user") == "U_PEER" {
				if renamed {
					fmt.Fprint(w, `{"ok":true,"user":{"name":"new-handle"}}`)
				} else {
					fmt.Fprint(w, `{"ok":true,"user":`+peerJSON+`}`)
				}
			} else {
				fmt.Fprint(w, `{"ok":false,"error":"user_not_found"}`)
			}
		case "/users.list":
			lists++
			require.Equal(t, "200", r.FormValue("limit"))
			require.Equal(t, "xoxb-test", r.FormValue("token"))
			fmt.Fprint(w, membersJSON)
		case "/reactions.get":
			fmt.Fprint(w, `{"ok":true,"type":"message","message":{"ts":"1.0"}}`)
		case "/chat.postMessage", "/chat.update":
			payloads = append(payloads, r.FormValue("markdown_text"))
			fmt.Fprint(w, `{"ok":true,"ts":"2.0"}`)
		case "/conversations.info":
			fmt.Fprint(w, `{"ok":true,"channel":{"name":"test"}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}, false)
	copied := a.RenderText(t.Context(), "<@U_PEER>")
	row := a.RenderText(t.Context(), "| <@U_PEER> | 3 |")
	tableToken := strings.TrimSuffix(strings.TrimPrefix(row, "| "), " | 3 |")
	var result struct{ Mentions []string }
	for _, token := range []string{copied, tableToken} {
		got := invoke(t, a, "slack_send", map[string]string{"text": token, "channel": "C_TEST"})
		require.Equal(t, "<@U_PEER>", payloads[len(payloads)-1])
		require.NoError(t, json.Unmarshal(got, &result))
		require.Equal(t, []string{token + " → U_PEER (P|Q > R / Peer Reader)"}, result.Mentions)
	}
	require.Zero(t, lists)
	t.Run("escaped delimiter", func(t *testing.T) {
		text, _, err := a.resolveText(t.Context(), "\\` @unknown `")
		require.ErrorContains(t, err, "@unknown")
		require.Empty(t, text)
	})
	t.Run("unmatched link end", func(t *testing.T) {
		_, _, err := a.resolveText(t.Context(), "[ok](url) then ](<@U_MISSING>)")
		require.ErrorContains(t, err, "<@U_MISSING>")
	})
	const literal = `[docs](https://x.test/@missing "Title") user:@peer ` + "name@peer 3@peer .@peer _@peer -@peer `@peer` `` `@peer` ``\n```go\n@peer\n```\n~~~go\n@peer\n~~~~\n<https://example.test/@peer|@peer> [label](https://example.test/(x)/@peer) @here @channel @everyone"
	for _, tool := range []string{"slack_send", "slack_edit"} {
		got := invoke(t, a, tool, map[string]string{"channel": "C_TEST", "timestamp": "1.0", "text": "https://x.test/@peer " + literal + " [@PeEr](url) @Peer Reader 担当は@peerさんです @peer. <@U_PEER> @robot"})
		require.Equal(t, "<https://x.test/@peer> "+literal+" [<@U_PEER>](url) <@U_PEER> 担当は<@U_PEER>さんです <@U_PEER>. <@U_PEER> <@U_BOT>", payloads[len(payloads)-1])
		require.NoError(t, json.Unmarshal(got, &result))
		require.Equal(t, []string{"@PeEr → U_PEER (P|Q > R / Peer Reader)", "@Peer Reader → U_PEER (P|Q > R / Peer Reader)", "@peer → U_PEER (P|Q > R / Peer Reader)", "@peer → U_PEER (P|Q > R / Peer Reader)", "<@U_PEER> → U_PEER (P|Q > R / Peer Reader)", "@robot → U_BOT (Shared)"}, result.Mentions)
	}
	require.Equal(t, 1, lists)
	path := filepath.Join(t.TempDir(), "file.gif")
	require.NoError(t, os.WriteFile(path, []byte("GIF89a"), 0600))
	for _, mode := range []string{"send", "edit", "upload", "broadcast image"} {
		t.Run(mode, func(t *testing.T) {
			in := map[string]any{"channel": "C_TEST", "text": "@former @peerx @peer_2 @peer-2 @peer2 @peer.id @types/node @Shared <@U_PEER|wrong> <@U_MISSING>", "confirm_mentions": true, "thread_ts": "1.0"}
			tool := "slack_send"
			switch mode {
			case "edit":
				tool = "slack_edit"
				in["timestamp"] = "1.0"
			case "upload", "broadcast image":
				in["paths"] = []string{path}
				in["broadcast"] = mode == "broadcast image"
			}
			args, _ := json.Marshal(in)
			_, err := namedTool(t, a, tool).Handler(t.Context(), args)
			for _, msg := range []string{"unknown @former", "unknown @peerx", "unknown @peer_2", "unknown @peer-2", "unknown @peer2", "@peer.id", "@types/node", "ambiguous @Shared", "U_BOT (Shared / robot)", "U_OTHER (Shared / other)", "<@U_PEER|wrong>", "U_PEER (P|Q > R / Peer Reader / peer)", "<@U_MISSING>", "backticks", "handle", "<@U…|name>"} {
				require.ErrorContains(t, err, msg)
			}
			require.Len(t, payloads, 4)
		})
	}
	for _, broadcast := range []bool{false, true} {
		_, err := a.sendTool(t.Context(), toolInput{Channel: "C_TEST", Thread: "1", Paths: []string{path}, Broadcast: broadcast, ConfirmMentions: true, Text: strings.Repeat("界", 11994) + " @peer"})
		require.ErrorContains(t, err, "12000")
	}
	renamed = true
	_, err := a.sendTool(t.Context(), toolInput{Channel: "C", Text: copied})
	require.ErrorContains(t, err, "U_PEER (new-handle)")
	require.Len(t, payloads, 4)
}

func TestMentionDirectoryRefresh(t *testing.T) {
	var pages []string
	name := "first"
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/users.list", r.URL.Path)
		c := r.FormValue("cursor")
		pages = append(pages, c)
		if c == "" {
			fmt.Fprint(w, `{"ok":true,"members":[],"response_metadata":{"next_cursor":"next"}}`)
		} else {
			fmt.Fprintf(w, `{"ok":true,"members":[{"id":"U_PEER","name":%q}]}`, name)
		}
	}, false)
	resolve := func(text string) error { _, _, err := a.resolveText(t.Context(), text); return err }
	require.NoError(t, resolve("@first"))
	name = "second"
	require.ErrorContains(t, resolve("@second"), "unknown")
	a.listedAt = a.listedAt.Add(-2 * time.Minute)
	require.NoError(t, resolve("@first"))
	require.NoError(t, resolve("@second"))
	require.ErrorContains(t, resolve("@first"), "unknown")
	name = "third"
	a.listedAt = a.listedAt.Add(-11 * time.Minute)
	require.ErrorContains(t, resolve("@second"), "unknown")
	require.NoError(t, resolve("@third"))
	require.Equal(t, []string{"", "next", "", "next", "", "next"}, pages)
}

func TestMentionThreadGuard(t *testing.T) {
	for _, tc := range []struct {
		name, text      string
		confirm, denied bool
		pages           int
		wantErr         string
	}{
		{"root", "@peer", false, false, 1, ""},
		{"second page", "@peer @other", false, false, 2, ""},
		{"outsiders", "@types @new", false, false, 2, "U_NEW (New User / New Person / new), U_TYPES (types)"},
		{"confirmed", "@types", true, true, 0, ""},
		{"owner and self", "@robot @owner", false, true, 0, ""},
		{"plain", "plain", false, true, 0, ""},
		{"read fails", "@types", false, true, 1, "could not verify thread participants"},
		{"confirm cannot override identity", "@unknown", true, true, 0, "unknown @unknown"}} {
		t.Run(tc.name, func(t *testing.T) {
			pages, posts := 0, 0
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users.list":
					fmt.Fprint(w, membersJSON)
				case "/conversations.info":
					fmt.Fprint(w, `{"ok":true,"channel":{"name":"room"}}`)
				case "/conversations.replies":
					if r.FormValue("limit") == "1" {
						require.Equal(t, 1, posts)
						fmt.Fprint(w, `{"ok":true,"messages":[]}`)
						return
					}
					if r.FormValue("token") == "xoxb-test" {
						fmt.Fprint(w, `{"ok":false,"error":"not_in_channel"}`)
						return
					}
					pages++
					if tc.denied {
						fmt.Fprint(w, `{"ok":false,"error":"missing_scope"}`)
					} else if r.FormValue("cursor") == "" {
						fmt.Fprint(w, `{"ok":true,"messages":[{"user":"U_PEER","reactions":[{"users":["U_TYPES"]}]}],"has_more":true,"response_metadata":{"next_cursor":"more"}}`)
					} else {
						require.Equal(t, "more", r.FormValue("cursor"))
						fmt.Fprint(w, `{"ok":true,"messages":[{"user":"U_OTHER"}]}`)
					}
				case "/chat.postMessage":
					posts++
					fmt.Fprint(w, `{"ok":true,"ts":"2"}`)
				default:
					t.Errorf("unexpected %s", r.URL.Path)
				}
			}, true)
			a.owner = "U_OWNER"
			a.selfUser = "U_BOT"
			_, err := a.sendTool(t.Context(), toolInput{Channel: "C", Thread: "1", Text: tc.text, ConfirmMentions: tc.confirm})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Zero(t, posts)
				if tc.pages > 0 {
					require.ErrorContains(t, err, "nothing was posted")
					require.ErrorContains(t, err, "confirm_mentions: true")
				}
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, posts)
			}
			require.Equal(t, tc.pages, pages)
		})
	}
}

func TestMentionCaptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.gif")
	require.NoError(t, os.WriteFile(path, []byte("GIF89a"), 0600))
	for _, broadcast := range []bool{false, true} {
		t.Run(fmt.Sprintf("broadcast=%t", broadcast), func(t *testing.T) {
			var writes []string
			var caption string
			a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/users.list":
					fmt.Fprint(w, membersJSON)
				case "/conversations.replies":
					fmt.Fprint(w, `{"ok":true,"messages":[]}`)
				case "/files.info":
					fmt.Fprint(w, `{"ok":true,"file":{"shares":{"public":{"C_TEST":[{"ts":"2","thread_ts":"1"}]}}}}`)
				case "/conversations.info":
					fmt.Fprint(w, `{"ok":false,"error":"missing_scope"}`)
				default:
					writes = append(writes, r.URL.Path)
					switch r.URL.Path {
					case "/files.getUploadURLExternal":
						fmt.Fprintf(w, `{"ok":true,"file_id":"F_TEST","upload_url":"http://%s/upload"}`, r.Host)
					case "/upload":
						fmt.Fprint(w, "ok")
					case "/files.completeUploadExternal", "/chat.postMessage":
						if b := r.FormValue("blocks"); b != "" {
							var blocks []struct{ Text string }
							require.NoError(t, json.Unmarshal([]byte(b), &blocks))
							caption = blocks[0].Text
						}
						fmt.Fprint(w, `{"ok":true,"files":[{"id":"F_TEST"}],"ts":"2"}`)
					default:
						t.Errorf("unexpected %s", r.URL.Path)
					}
				}
			}, false)
			in := map[string]any{"channel": "C_TEST", "thread_ts": "1", "paths": []string{path}, "text": "@peer", "broadcast": broadcast}
			args, _ := json.Marshal(in)
			_, err := namedTool(t, a, "slack_send").Handler(t.Context(), args)
			require.ErrorContains(t, err, "U_PEER")
			require.Empty(t, writes)
			in["confirm_mentions"] = true
			var result struct{ Mentions []string }
			require.NoError(t, json.Unmarshal(invoke(t, a, "slack_send", in), &result))
			require.Equal(t, []string{"@peer → U_PEER (P|Q > R / Peer Reader)"}, result.Mentions)
			require.Equal(t, "<@U_PEER>", caption)
		})
	}
}

func TestChannelLinks(t *testing.T) {
	var posted string
	pages := 0
	a := apiAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/conversations.list":
			pages++
			if pages > 4 {
				fmt.Fprint(w, `{"ok":false,"error":"missing_scope"}`)
				return
			}
			if r.FormValue("types") != "public_channel,private_channel" || r.FormValue("exclude_archived") != "true" {
				t.Error(r.Form)
			}
			switch r.FormValue("cursor") {
			case "":
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C1","name":"dev"},{"id":"C2","name":"ops"}],"response_metadata":{"next_cursor":"more"}}`)
			case "more":
				fmt.Fprint(w, `{"ok":true,"channels":[{"id":"C3","name":"dev部"},{"id":"C4","name":"ops"}]}`)
			default:
				t.Error(r.Form)
			}
		case "/chat.postMessage", "/chat.update":
			posted = r.FormValue("markdown_text")
			fmt.Fprint(w, `{"ok":true,"ts":"1"}`)
		case "/conversations.info":
			fmt.Fprint(w, `{"ok":true,"channel":{"name":"test"}}`)
		case "/reactions.get":
			fmt.Fprint(w, `{"ok":true,"type":"message","message":{"ts":"1"}}`)
		default:
			t.Error(r.URL.Path)
		}
	}, false)
	const literal = "# Title\n#123 `#dev` [x](#dev) [see #dev](https://x.test) a#dev /#dev .#dev :#dev #"
	invoke(t, a, "slack_send", map[string]string{"channel": "CTEST", "text": literal})
	require.Equal(t, literal, posted)
	require.Zero(t, pages)
	for _, tool := range []string{"slack_send", "slack_edit"} {
		invoke(t, a, tool, map[string]string{"channel": "CTEST", "timestamp": "1", "text": "#DEV #dev部へ #ops #unknown https://x.test/?#dev"})
		require.Equal(t, "<#C1> <#C3>へ #ops #unknown <https://x.test/?#dev>", posted)
	}
	require.Equal(t, 2, pages)
	a.channelsListedAt = a.channelsListedAt.Add(-2 * time.Minute)
	invoke(t, a, "slack_send", map[string]string{"channel": "CTEST", "text": "#unknown"})
	require.Equal(t, 4, pages)
	a.channelsListedAt = a.channelsListedAt.Add(-11 * time.Minute)
	invoke(t, a, "slack_send", map[string]string{"channel": "CTEST", "text": "#dev #ops"})
	require.Equal(t, "#dev #ops", posted)
	require.Equal(t, 5, pages)
}
