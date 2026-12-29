package pi_test

import (
	"bytes"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/pi"
)

func open(t *testing.T, script string, c domain.ModelSessionConfig) domain.ModelSession {
	t.Helper()
	c.Workdir = t.TempDir()
	s, err := pi.New([]string{"sh", "-ec", `
read -r request
echo '{"type":"response","command":"get_session_stats","success":true,"data":{"sessionId":"'"$4"'"}}'
` + script + `
cat >/dev/null`, "pi"}).Open(t.Context(), c)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	return s
}

func next(t *testing.T, s domain.ModelSession, kind domain.ModelEventKind) domain.ModelEvent {
	t.Helper()
	select {
	case e, ok := <-s.Events():
		require.True(t, ok)
		require.Equal(t, kind, e.Kind)
		return e
	case <-time.After(3 * time.Second):
		t.Fatal("waiting for ", kind)
	}
	return domain.ModelEvent{}
}

const start = `
read -r prompt
echo '{"type":"response","command":"prompt","success":true,"data":{"disposition":"started"}}'
echo '{"type":"agent_start"}'
echo '{"type":"message_start","message":{"role":"user"}}'
`

func TestCloseDrainsSteer(t *testing.T) {
	s := open(t, start+`
read -r steer
case "$steer" in *'"streamingBehavior":"steer"'*) ;; *) exit 1;; esac
echo '{"type":"response","command":"prompt","success":true,"data":{"disposition":"queued"}}'
echo '{"type":"tool_execution_start","toolCallId":"t","toolName":"bash"}'
cat >/dev/null
echo '{"type":"message_start","message":{"role":"user"}}'
`, domain.ModelSessionConfig{})
	for id := int64(1); id <= 3; id++ {
		require.NoError(t, s.Send(t.Context(), domain.UserInput{ID: id, Text: "same"}))
	}
	next(t, s, domain.ModelEventTurnStarted)
	require.EqualValues(t, 1, next(t, s, domain.ModelEventInputStarted).InputID)
	next(t, s, domain.ModelEventToolCall)
	require.NoError(t, s.Close())
	require.EqualValues(t, 2, next(t, s, domain.ModelEventInputStarted).InputID)
	refused := next(t, s, domain.ModelEventInputRefused)
	require.EqualValues(t, 3, refused.InputID)
	require.Error(t, refused.Err)
	_, ok := <-s.Events()
	require.False(t, ok)
}

func TestFailureDetailsStayLocal(t *testing.T) {
	t.Setenv("OPENCODE_API_KEY", "testkey")
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	s := open(t, start+`
cat <<'JSON'
{"type":"tool_execution_start","toolName":"bash","toolCallId":"t","args":{"command":"echo test\u0062earer"}}
{"type":"tool_execution_end","toolName":"bash","toolCallId":"t","isError":true,"result":{"content":[{"type":"text","text":"missing file testbearer"}]}}
{"type":"message_end","message":{"role":"assistant","stopReason":"error","rawStopReason":"rate_limit","errorMessage":"private body testbearer testkey"}}
{"type":"agent_settled"}
JSON
`, domain.ModelSessionConfig{ToolHub: domain.MCPEndpoint{BearerToken: "testbearer"}})
	require.NoError(t, s.Send(t.Context(), domain.UserInput{ID: 1, Text: "hello"}))
	next(t, s, domain.ModelEventTurnStarted)
	next(t, s, domain.ModelEventInputStarted)
	require.JSONEq(t, `{"command":"echo [redacted]"}`, string(next(t, s, domain.ModelEventToolCall).ToolCall.Input))
	require.EqualError(t, next(t, s, domain.ModelEventToolResult).Err, "missing file [redacted]")
	require.EqualError(t, next(t, s, domain.ModelEventError).Err, "pi turn failed: error rate_limit")
	next(t, s, domain.ModelEventTurnFinished)
	require.Contains(t, logs.String(), "private body")
	require.NotContains(t, logs.String(), "testbearer")
	require.NotContains(t, logs.String(), "testkey")
}

func TestFailedCompactionReleasesInput(t *testing.T) {
	done := make(chan struct{}, 1)
	s := open(t, start+`
echo '{"type":"message_end","message":{"role":"assistant","usage":{"totalTokens":123}}}'
echo '{"type":"agent_settled"}'
read -r compact
case "$compact" in *'"type":"compact"'*) ;; *) exit 1;; esac
echo '{"type":"response","command":"compact","success":false,"error":"too small"}'
`+start+`
echo '{"type":"agent_settled"}'
`, domain.ModelSessionConfig{OnCompactionDone: func() { done <- struct{}{} }})
	send := func(id int64) { require.NoError(t, s.Send(t.Context(), domain.UserInput{ID: id, Text: "test"})) }
	send(1)
	next(t, s, domain.ModelEventTurnStarted)
	next(t, s, domain.ModelEventInputStarted)
	next(t, s, domain.ModelEventTurnFinished)
	require.Equal(t, 123, s.ContextTokens())
	s.Compact()
	send(2)
	require.Zero(t, s.ContextTokens())
	next(t, s, domain.ModelEventTurnStarted)
	select {
	case <-done:
	default:
		t.Fatal("missing compaction callback")
	}
	require.EqualValues(t, 2, next(t, s, domain.ModelEventInputStarted).InputID)
	next(t, s, domain.ModelEventTurnFinished)
	require.True(t, s.Idle())
}
