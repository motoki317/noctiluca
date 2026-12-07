package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	sdk "github.com/slack-go/slack"
	"github.com/stretchr/testify/require"
)

func TestAgyRunHelper(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" || os.Args[3] != "acp" {
		return
	}
	dec := json.NewDecoder(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	var endpoint, authorization, model string
	for {
		var request struct {
			ID     int
			Method string
			Params struct {
				MCPServers []struct {
					Name, Type, URL string
					Headers         []struct{ Name, Value string }
				}
				ModelID string
				Prompt  []struct{ Text string }
			}
		}
		err := dec.Decode(&request)
		if err == io.EOF {
			os.Exit(0)
		}
		require.NoError(t, err)
		var result any
		switch request.Method {
		case "initialize":
			result = json.RawMessage(`{
 "protocolVersion": 1, "agentInfo": {"version": "1.5.25"},
 "agentCapabilities": {"mcpCapabilities": {"http": true}, "sessionCapabilities": {"resume": {}},
   "_meta": {"antigravity": {"systemPrompt": {"append": true}}}}
}`)
		case "session/new":
			require.Equal(t, 1, len(request.Params.MCPServers))
			server := request.Params.MCPServers[0]
			require.Equal(t, "http", server.Type)
			require.Equal(t, "noctiluca", server.Name)
			endpoint = server.URL
			for _, h := range server.Headers {
				if h.Name == "Authorization" {
					authorization = h.Value
				}
			}
			result = map[string]string{"sessionId": "e49372f7-45fc-4877-9c6b-69e6c3405b0f"}
		case "session/set_model":
			model = request.Params.ModelID
			result = struct{}{}
		case "session/prompt":
			require.Equal(t, "test-model", model)
			require.Len(t, request.Params.Prompt, 1)
			tool, args := slackSendFromInput(t, request.Params.Prompt[0].Text, "PONG")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			client := mcp.NewClient(&mcp.Implementation{Name: "fake-agy", Version: "1"}, nil)
			session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint,
				HTTPClient: &http.Client{Transport: bearerTransport(authorization)}}, nil)
			require.NoError(t, err)
			call, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
			require.NoError(t, err)
			require.False(t, call.IsError)
			require.NoError(t, session.Close())
			cancel()
			result = map[string]string{"stopReason": "end_turn"}
		case "session/close":
			result = struct{}{}
		default:
			t.Fatalf("unexpected ACP method %q", request.Method)
		}
		require.NoError(t, enc.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}))
	}
}

func TestRunAgyReply(t *testing.T) {
	binary, err := os.Executable()
	require.NoError(t, err)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("TEST_APP_TOKEN", "xapp-fake")
	t.Setenv("TEST_BOT_TOKEN", "xoxb-fake")
	path := writeConfig(t, fmt.Sprintf(slackEntry+`    slack:
      app_token: {env: TEST_APP_TOKEN}
      bot_token: {env: TEST_BOT_TOKEN}
heartbeat: {enabled: false}
model: {type: agy, command: [%q, '-test.run=^TestAgyRunHelper$', --, acp], name: test-model}
`, binary))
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
			t.Error("application shutdown timed out")
		}
	}()
	select {
	case socket := <-api.connections:
		require.NoError(t, socket.WriteJSON(map[string]any{"type": "events_api", "envelope_id": "message",
			"payload": map[string]any{"type": "event_callback", "event_id": "message",
				"event": map[string]any{"type": "message", "channel": "D_OWNER", "user": "U_OWNER", "text": "hello", "ts": "1.2"}}}))
	case <-time.After(5 * time.Second):
		t.Fatal("socket startup timed out")
	}
	select {
	case post := <-api.posts:
		require.Equal(t, "PONG", post.Get("markdown_text"))
		require.Equal(t, "D_OWNER", post.Get("channel"))
	case <-time.After(5 * time.Second):
		t.Fatal("missing hub reply")
	}
	require.Eventually(t, func() bool {
		var status string
		var finished int
		err := app.db.QueryRow(`SELECT status, (SELECT count(*) FROM model_events WHERE kind = 'turn_finished')
 FROM inbox WHERE source_key = 'slack:m:D_OWNER:1.2'`).Scan(&status, &finished)
		return err == nil && status == "done" && finished == 1
	}, 5*time.Second, 10*time.Millisecond)
	var calls int
	require.NoError(t, app.db.QueryRow(`SELECT count(*) FROM sends`).Scan(&calls))
	require.Equal(t, 1, calls)
}
