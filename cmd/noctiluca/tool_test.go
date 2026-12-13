package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/usecase/toolhub"
)

func TestTool(t *testing.T) {
	h, err := toolhub.New(toolhub.Config{})
	require.NoError(t, err)
	echo := domain.Tool{Name: "echo", Description: "Echo\nSecond line", InputSchema: json.RawMessage(`{"type":"object"}`), Handler: func(_ context.Context, data json.RawMessage) (json.RawMessage, error) { return data, nil }}
	fail := echo
	fail.Name = "also_echo"
	fail.Description = "Failure"
	fail.Handler = func(context.Context, json.RawMessage) (json.RawMessage, error) {
		return nil, errors.New("fixture error")
	}
	require.NoError(t, h.AddSource("fixture", []domain.Tool{echo, fail}))
	endpoint, err := h.OpenSession("test")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- h.Start(t.Context()) }()
	t.Cleanup(func() { require.NoError(t, <-done) })
	t.Setenv(domain.HubURLEnv, endpoint.URL)
	t.Setenv(domain.HubBearerEnv, endpoint.BearerToken)
	for _, tc := range []struct{ args, in, out, failure string }{
		{"list", "", "also_echo\tFailure\necho\tEcho\n", ""},
		{"list also", "", "also_echo\tFailure\n", ""},
		{"list missing", "", "", ""},
		{"list echo", "", "echo\nEcho\nSecond line\n{\"type\":\"object\"}\n", ""},
		{"call echo -", `{"n":9}`, "{\"n\":9}\n", ""},
		{"call also_echo -", "{}", "", "fixture error"},
		{"call echo -", "{} {}", "", "invalid JSON"},
		{"call echo {}", "", "", "stdin"},
		{"call absent -", "{}", "", "absent"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			cmd := newRootCommand()
			cmd.SetArgs(strings.Fields("tool " + tc.args))
			cmd.SetIn(strings.NewReader(tc.in))
			var out strings.Builder
			cmd.SetOut(&out)
			err := cmd.Execute()
			if tc.failure != "" {
				require.ErrorContains(t, err, tc.failure)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.out, out.String())
		})
	}
	t.Setenv(domain.HubBearerEnv, "invalid-token")
	cmd := newRootCommand()
	cmd.SetArgs([]string{"tool", "list"})
	err = cmd.Execute()
	require.ErrorContains(t, err, "Unauthorized")
	require.NotContains(t, err.Error(), "invalid-token")
}

// Session prompts point at os.Executable, which is the test binary in integration tests.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "tool" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestToolSignal(t *testing.T) {
	binary, err := os.Executable()
	require.NoError(t, err)
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			h, err := toolhub.New(toolhub.Config{})
			require.NoError(t, err)
			started, stopped := make(chan struct{}), make(chan struct{})
			require.NoError(t, h.AddSource("test", []domain.Tool{{Name: "block", InputSchema: json.RawMessage(`{"type":"object"}`), Handler: func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
				close(started)
				<-ctx.Done()
				close(stopped)
				return nil, ctx.Err()
			}}}))
			endpoint, err := h.OpenSession("test")
			require.NoError(t, err)
			done := make(chan error, 1)
			go func() { done <- h.Start(t.Context()) }()
			t.Cleanup(func() { require.NoError(t, <-done) })
			cmd := exec.CommandContext(ctx, binary, "tool", "call", "block", "-")
			cmd.Env = append(cmd.Environ(), domain.HubURLEnv+"="+endpoint.URL, domain.HubBearerEnv+"="+endpoint.BearerToken)
			cmd.Stdin = strings.NewReader("{}")
			require.NoError(t, cmd.Start())
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			require.NoError(t, cmd.Process.Signal(sig))
			require.Error(t, cmd.Wait())
			require.Equal(t, 1, cmd.ProcessState.ExitCode())
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}
