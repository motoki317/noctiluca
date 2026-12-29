package opencode_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/opencode"
)

type fixture struct {
	domain.ModelSession
	t             *testing.T
	frames        chan string
	prompts       chan string
	compact       chan string
	done, allowed chan struct{}
}

func open(t *testing.T, token string) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, frames: make(chan string, 32), prompts: make(chan string, 2), compact: make(chan string, 1), allowed: make(chan struct{}, 1), done: make(chan struct{}, 1)}
	modelSet := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pw, ok := r.BasicAuth()
		if !ok || user != "opencode" || pw == "" || r.Header.Get("x-opencode-directory") != dir {
			http.Error(w, "bad headers", 400)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/session/ses_test/message/") {
			id := filepath.Base(r.URL.Path)
			if id == "msg_ses_test_7" || id == "msg_ses_test_7_1" {
				fmt.Fprintf(w, `{"data":{"id":%q,"type":"user"}}`, id)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/event":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"server.connected\"}\n\n")
			for {
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case data, ok := <-f.frames:
					if !ok {
						return
					}
					fmt.Fprintf(w, "data: %s\n\n", data)
				}
			}
		case "GET /api/session/ses_missing":
			http.NotFound(w, r)
		case "GET /api/session/ses_test":
			fmt.Fprint(w, `{"data":{"id":"ses_test"}}`)
		case "POST /api/session", "POST /api/session/ses_test/model":
			var body struct {
				Model struct{ ProviderID, ID string }
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model.ProviderID != "example" || body.Model.ID != "org/name" {
				t.Error("wrong model")
			}
			modelSet <- struct{}{}
			if token == "ses_test" && r.URL.Path == "/api/session" {
				t.Error("did not resume")
			}
			fmt.Fprint(w, `{"data":{"id":"ses_test"}}`)
		case "GET /api/experimental/job":
			fmt.Fprint(w, `{"data":[{"sessionID":"ses_other","id":"other","status":"running"}]}`)
		case "POST /api/session/ses_test/prompt":
			var msg struct{ ID, Delivery, Text string }
			if json.NewDecoder(r.Body).Decode(&msg) != nil || msg.ID == "" || msg.Delivery != "steer" || msg.Text != "hello" {
				http.Error(w, "bad input", 400)
				return
			}
			f.prompts <- msg.ID
		case "POST /api/session/ses_test/compact":
			var body struct{ ID string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.ID == "" {
				t.Error("missing compact ID")
			}
			f.compact <- body.ID
		case "POST /api/session/ses_test/permission/per_1/reply":
			var body struct{ Decision string }
			if json.NewDecoder(r.Body).Decode(&body) == nil && body.Decision == "once" {
				f.allowed <- struct{}{}
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"model":"mine","instructions":["existing"]}`)
	t.Setenv("TEST_SERVER", server.URL)
	path := filepath.Join(dir, "opencode")
	require.NoError(t, os.WriteFile(path, []byte(`#!/bin/sh
set -eu
[ "$*" = "serve --stdio" ]
[ "$X" = Y ]
[ "$OPENCODE_DISABLE_AUTOUPDATE" = 1 ]
[ "$OPENCODE_CONFIG_CONTENT" = '{"instructions":["existing","/dev/fd/3"],"model":"mine"}' ]
[ "$NOCTILUCA_HUB_BEARER" = test-bearer ]
grep -q 'test instructions' /dev/fd/3
printf '{"url":"%s"}\n' "$TEST_SERVER"
cat >/dev/null
`), 0700))
	s, err := opencode.New([]string{"env", "X=Y", path, "serve"}, "example/org/name").Open(t.Context(), domain.ModelSessionConfig{Workdir: dir, ResumeToken: token, SystemPrompt: "test instructions", ToolHub: domain.MCPEndpoint{BearerToken: "test-bearer"}, OnCompactionDone: func() { f.done <- struct{}{} }})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	f.ModelSession = s
	take(t, modelSet)
	return f
}

func take[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
		var zero T
		return zero
	}
}

func (f *fixture) next(k domain.ModelEventKind) domain.ModelEvent {
	f.t.Helper()
	e := take(f.t, f.Events())
	require.Equal(f.t, k, e.Kind, "%v", e.Err)
	return e
}

func (f *fixture) send(id int64) {
	f.t.Helper()
	require.NoError(f.t, f.Send(f.t.Context(), domain.UserInput{ID: id, Text: "hello"}))
	require.False(f.t, f.Idle())
	f.deliver(id)
}

func (f *fixture) deliver(id int64) string {
	f.t.Helper()
	wire := take(f.t, f.prompts)
	f.frames <- fmt.Sprintf(`{"type":"session.inbox.delivered","data":{"sessionID":"ses_test","inboxID":%q}}`, wire)
	require.Equal(f.t, id, f.next(domain.ModelEventInputStarted).InputID)
	return wire
}

const started = `{"type":"session.execution.started","data":{"sessionID":"ses_test"}}`
const finished = `{"type":"session.execution.succeeded","data":{"sessionID":"ses_test"}}`

func TestSteerAndCompact(t *testing.T) {
	f := open(t, "")
	require.True(t, f.Idle())
	require.NoError(t, f.Send(t.Context(), domain.UserInput{ID: 1, Text: "hello"}))
	require.False(t, f.Idle())
	f.frames <- started
	f.next(domain.ModelEventTurnStarted)
	f.deliver(1)
	f.frames <- `{"type":"session.tool.input.started","data":{"sessionID":"ses_test","id":"call","name":"shell"}}`
	f.frames <- `{"type":"session.tool.called","data":{"sessionID":"ses_test","id":"call","input":{"command":"test-bearer"}}}`
	call := f.next(domain.ModelEventToolCall).ToolCall
	require.Equal(t, "shell", call.Name)
	require.NotContains(t, string(call.Input), "test-bearer")
	f.frames <- `{"type":"permission.asked","data":{"sessionID":"ses_test","id":"per_1"}}`
	take(t, f.allowed)
	f.send(2)
	f.frames <- `{"type":"session.tool.success","data":{"sessionID":"ses_test","id":"call"}}`
	require.Equal(t, call.ID, f.next(domain.ModelEventToolResult).ToolCall.ID)
	f.frames <- `{"type":"session.step.ended","data":{"sessionID":"ses_test","tokens":{"input":10,"output":2,"reasoning":3,"cache":{"read":4,"write":5}}}}`
	f.frames <- finished
	f.next(domain.ModelEventTurnFinished)
	require.True(t, f.Idle())
	require.Equal(t, 24, f.ContextTokens())
	f.Compact()
	id := take(t, f.compact)
	f.frames <- started
	f.frames <- fmt.Sprintf(`{"type":"session.inbox.delivered","data":{"sessionID":"ses_test","inboxID":%q}}`, id)
	require.NoError(t, f.Send(t.Context(), domain.UserInput{ID: 3, Text: "hello"}))
	require.Zero(t, f.ContextTokens())
	require.False(t, f.Idle())
	f.frames <- `{"type":"session.compaction.ended","data":{"sessionID":"ses_test","reason":"manual"}}`
	f.frames <- finished
	take(t, f.done)
	f.frames <- started
	f.next(domain.ModelEventTurnStarted)
	f.deliver(3)
	f.frames <- finished
	f.next(domain.ModelEventTurnFinished)
	require.Zero(t, f.ContextTokens())
	require.True(t, f.Idle())
}

func TestBackgroundWake(t *testing.T) {
	f := open(t, "")
	f.frames <- started
	f.next(domain.ModelEventTurnStarted)
	f.send(1)
	f.frames <- `{"type":"experimental.job.updated","data":{"info":{"sessionID":"ses_test","id":"job","status":"running"}}}`
	f.frames <- finished
	f.next(domain.ModelEventTurnFinished)
	require.True(t, f.BackgroundRunning())
	require.False(t, f.Idle())
	f.frames <- `{"type":"session.inbox.enqueued","data":{"sessionID":"ses_test","inboxID":"msg_background","item":{"type":"synthetic","payload":{"text":"<background-result>result text</background-result>"}}}}`
	f.frames <- `{"type":"experimental.job.updated","data":{"info":{"sessionID":"ses_test","id":"job","status":"completed"}}}`
	f.frames <- started
	f.frames <- `{"type":"session.inbox.delivered","data":{"sessionID":"ses_test","inboxID":"msg_background"}}`
	f.frames <- finished
	require.Contains(t, f.next(domain.ModelEventBackgroundDone).Text, "result text")
	f.next(domain.ModelEventTurnStarted)
	f.next(domain.ModelEventTurnFinished)
	require.True(t, f.Idle())
}

func TestMissingResumeAndFailedTurn(t *testing.T) {
	t.Setenv("OPENCODE_API_KEY", "test-api-key")
	f := open(t, "ses_missing")
	require.Equal(t, "ses_test", f.ResumeToken())
	f.frames <- started
	f.next(domain.ModelEventTurnStarted)
	f.send(1)
	f.frames <- `{"type":"session.tool.failed","data":{"sessionID":"ses_test","id":"call","error":{"message":"tool problem test-bearer test-api-key"}}}`
	require.EqualError(t, f.next(domain.ModelEventToolResult).Err, "opencode tool failed: tool problem [redacted] [redacted]")
	f.frames <- `{"type":"session.execution.failed","data":{"sessionID":"ses_test","error":{"type":"provider.rate-limit","status":429,"message":"private details test-bearer"}}}`
	require.EqualError(t, f.next(domain.ModelEventError).Err, "opencode execution failed: provider.rate-limit HTTP 429")
	f.next(domain.ModelEventTurnFinished)
	f.frames <- started
	f.next(domain.ModelEventTurnStarted)
	f.frames <- `{"type":"session.execution.failed","data":{"sessionID":"ses_test","error":{"type":"private-diagnostic","message":"private details"}}}`
	require.NotContains(t, f.next(domain.ModelEventError).Err.Error(), "private")
	f.next(domain.ModelEventTurnFinished)
	close(f.frames)
	require.Error(t, f.next(domain.ModelEventError).Err)
	_, ok := <-f.Events()
	require.False(t, ok)
}

func TestRetryAfterCrash(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   int64
		wire string
	}{
		{"already delivered twice", 7, "msg_ses_test_7_2"},
		{"still in the inbox", 8, "msg_ses_test_8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := open(t, "ses_test")
			require.NoError(t, f.Send(t.Context(), domain.UserInput{ID: tc.id, Text: "hello"}))
			f.frames <- started
			f.next(domain.ModelEventTurnStarted)
			require.Equal(t, tc.wire, f.deliver(tc.id))
			f.frames <- `{"type":"session.text.ended","data":{"sessionID":"ses_test","text":"answer"}}`
			f.frames <- finished
			require.Equal(t, "answer", f.next(domain.ModelEventTurnFinished).Text)
			require.True(t, f.Idle())
			require.Empty(t, f.prompts)
		})
	}
}

func TestCloseBeforeDelivery(t *testing.T) {
	f := open(t, "")
	require.NoError(t, f.Send(t.Context(), domain.UserInput{ID: 8, Text: "hello"}))
	take(t, f.prompts)
	require.NoError(t, f.Close())
	e := f.next(domain.ModelEventInputRefused)
	require.Error(t, e.Err)
	require.EqualValues(t, 8, e.InputID)
	_, ok := <-f.Events()
	require.False(t, ok)
	require.Error(t, f.Send(t.Context(), domain.UserInput{ID: 9}))
}

func TestCloseAnswersAcceptedInputs(t *testing.T) {
	f := open(t, "")
	f.Compact()
	take(t, f.compact)
	accepted := map[int64]bool{}
	for id := int64(1); id <= 100; id++ {
		if f.Send(t.Context(), domain.UserInput{ID: id, Text: "hello"}) == nil {
			accepted[id] = true
		}
	}
	require.NotEmpty(t, accepted)
	require.NoError(t, f.Close())
	for e := range f.Events() {
		require.Equal(t, domain.ModelEventInputRefused, e.Kind)
		require.Error(t, e.Err)
		require.True(t, accepted[e.InputID])
		delete(accepted, e.InputID)
	}
	require.Empty(t, accepted)
}

func TestFailedCompactionBetweenTurns(t *testing.T) {
	f := open(t, "")
	f.frames <- started
	f.next(domain.ModelEventTurnStarted)
	f.frames <- `{"type":"session.step.ended","data":{"sessionID":"ses_test","tokens":{"input":200000}}}`
	f.frames <- `{"type":"session.step.ended","data":{"sessionID":"ses_child","tokens":{"input":10}}}`
	f.send(1)
	require.Equal(t, 200000, f.ContextTokens())
	f.Compact()
	f.Compact()
	require.Zero(t, f.ContextTokens())
	f.frames <- finished
	f.next(domain.ModelEventTurnFinished)
	id := take(t, f.compact)
	f.frames <- started
	f.frames <- fmt.Sprintf(`{"type":"session.inbox.delivered","data":{"sessionID":"ses_test","inboxID":%q}}`, id)
	f.frames <- `{"type":"session.compaction.failed","data":{"sessionID":"ses_test","reason":"manual","error":{"message":"failed"}}}`
	f.frames <- `{"type":"session.execution.failed","data":{"sessionID":"ses_test"}}`
	take(t, f.done)
	require.True(t, f.Idle())
	require.Equal(t, 200000, f.ContextTokens())
	require.NoError(t, f.Close())
	require.Empty(t, f.Events())
}
