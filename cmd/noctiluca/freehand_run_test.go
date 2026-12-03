package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

func TestFreehandRunHelper(t *testing.T) {
	registration := os.Getenv("NOCTILUCA_FREEHAND_RUN_REGISTRATION")
	if registration == "" {
		return
	}
	args := os.Args[3:]
	bearer := os.Getenv("NOCTILUCA_HUB_BEARER")
	require.NotEmpty(t, bearer)
	if args[0] == "mcp" {
		require.Len(t, args, 7)
		require.Equal(t, []string{"mcp", "add", "noctiluca", "--url"}, args[:4])
		require.Equal(t, []string{"--header", "Authorization=Bearer ${NOCTILUCA_HUB_BEARER}"}, args[5:])
		data, err := json.Marshal([]string{args[4], args[6]})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(registration, data, 0600))
		os.Exit(0)
	}

	require.Equal(t, []string{"--model", "test-model", "--effort", "low", "-p", "-", "--json"}, args)
	data, err := os.ReadFile(registration)
	require.NoError(t, err)
	var endpoint []string
	require.NoError(t, json.Unmarshal(data, &endpoint))
	require.Len(t, endpoint, 2)
	header, ok := strings.CutPrefix(endpoint[1], "Authorization=")
	require.True(t, ok)
	header = strings.ReplaceAll(header, "${NOCTILUCA_HUB_BEARER}", bearer)

	input, err := io.ReadAll(os.Stdin)
	require.NoError(t, err)
	_, message, ok := strings.Cut(string(input), "\nslack: ")
	require.True(t, ok)
	require.True(t, strings.HasSuffix(message, "\n\nhello"))
	tool, arguments := slackSendFromInput(t, "slack: "+message, "PONG")
	emit := func(value any) { require.NoError(t, json.NewEncoder(os.Stdout).Encode(value)) }
	emit(map[string]any{"type": "session", "schema": 1, "id": "freehand-session", "resumed": false})
	emit(map[string]any{"type": "model_call", "turn": 1})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	client := mcp.NewClient(&mcp.Implementation{Name: "fake-freehand", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint[0],
		HTTPClient: &http.Client{Transport: bearerTransport(header)}}, nil)
	require.NoError(t, err)
	listed, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	require.NotEmpty(t, listed.Tools)
	for _, tool := range listed.Tools {
		require.NotEqual(t, "compact", tool.Name)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.NoError(t, session.Close())
	cancel()

	emit(map[string]any{"type": "result", "status": "done"})
	os.Exit(0)
}

func TestRunFreehandReply(t *testing.T) {
	dir := t.TempDir()
	binary, err := os.Executable()
	require.NoError(t, err)
	t.Setenv("NOCTILUCA_FREEHAND_RUN_BINARY", binary)
	t.Setenv("NOCTILUCA_FREEHAND_RUN_REGISTRATION", filepath.Join(dir, "registration.json"))
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("TEST_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_BOT_TOKEN", "xoxb-fake")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "freehand"), []byte("#!/bin/sh\nexec \"$NOCTILUCA_FREEHAND_RUN_BINARY\" -test.run='^TestFreehandRunHelper$' -- \"$@\"\n"), 0700))
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`messaging:
  - name: slack
    type: slack
    owner: U_OWNER
    slack:
      app_token: {env: TEST_APP_TOKEN}
      bot_token: {env: TEST_BOT_TOKEN}
model: {type: freehand, executable: ./freehand, name: test-model, reasoning_effort: low}
heartbeat: {enabled: false}
`), 0600))
	config, err := loadConfig(path)
	require.NoError(t, err)

	api := newRunSlack(t, nil)
	app, err := newApplication(t.Context(), config, nil, sdk.OptionAPIURL(api.URL+"/"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- app.Start(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Error("FreeHand assembly shutdown timed out")
		}
	}()
	select {
	case socket := <-api.connections:
		require.NoError(t, socket.WriteJSON(map[string]any{"type": "events_api", "envelope_id": "message", "payload": map[string]any{
			"type": "event_callback", "event_id": "message", "event": map[string]any{"type": "message", "channel": "D_OWNER", "user": "U_OWNER", "text": "hello", "ts": "1.2"},
		}}))
	case <-time.After(5 * time.Second):
		t.Fatal("socket startup timed out")
	}
	select {
	case post := <-api.posts:
		require.Equal(t, "D_OWNER", post.Get("channel"))
		require.Equal(t, "PONG", post.Get("markdown_text"))
	case <-time.After(5 * time.Second):
		t.Fatal("FreeHand reply timed out")
	}
	require.Eventually(t, func() bool {
		saved, err := repository.NewSessionRepository(app.db).Get(t.Context(), domain.MainSessionKey)
		return err == nil && strings.HasPrefix(saved.ResumeToken, "freehand-session:") && saved.Turn == nil
	}, 5*time.Second, 10*time.Millisecond)
}
