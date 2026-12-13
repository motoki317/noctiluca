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
	tools := []domain.Tool{echo, fail}
	for name, description := range map[string]string{
		"slack_send":        "Send a message",
		"slack_read":        "Read a thread",
		"slack_search":      "Search messages",
		"slack_react":       "React to a message",
		"slack_upload_file": "Upload a file",
		"bridge_post":       "Post to Slack",
		"bridge_sync":       "Sync Slack",
		"tags_add_to_task":  "Create a tag",
		"tasks_create":      "Create a task",
		"board_add":         "Add an item\nCreate a task on the board",
	} {
		tool := echo
		tool.Name, tool.Description = name, description
		tools = append(tools, tool)
	}
	require.NoError(t, h.AddSource("fixture", tools))
	endpoint, err := h.OpenSession("test")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- h.Start(t.Context()) }()
	t.Cleanup(func() { require.NoError(t, <-done) })
	t.Setenv(domain.HubURLEnv, endpoint.URL)
	t.Setenv(domain.HubBearerEnv, endpoint.BearerToken)
	const slackMatches = "slack_react\tReact to a message\n" +
		"slack_read\tRead a thread\n" +
		"slack_search\tSearch messages\n" +
		"slack_send\tSend a message\n" +
		"slack_upload_file\tUpload a file\n"
	for _, tc := range []struct{ args, in, out, failure string }{
		{"list", "", "also: echo\nboard: add\nbridge: post sync\necho\nslack: react read search send upload_file\ntags: add_to_task\ntasks: create\n", ""},
		{"list slack", "", slackMatches + "More matches: 2. Add words to narrow the search.\n", ""},
		{"list slack_", "", slackMatches, ""},
		{"list create task", "", "tasks_create\tCreate a task\ntags_add_to_task\tCreate a tag\nboard_add\tAdd an item\n", ""},
		{"list THREAD SlAcK", "", "slack_read\tRead a thread\n", ""},
		{"list slack_send", "", "slack_send\nSend a message\n{\"type\":\"object\"}\n", ""},
		{"list also", "", "also_echo\tFailure\n", ""},
		{"list task missing", "", "No matching tools.\n", ""},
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
			cmd.Env = endpoint.AppendEnv(cmd.Environ())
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
