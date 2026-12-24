package mcpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/usecase/toolhub"
)

func hubClient(t *testing.T, hub domain.ToolHub, key string) *mcp.ClientSession {
	t.Helper()
	endpoint, err := hub.OpenSession(domain.SessionKey(key))
	require.NoError(t, err)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	httpClient := oauth2.NewClient(t.Context(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: endpoint.BearerToken, TokenType: "Bearer"}))
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: endpoint.URL, HTTPClient: httpClient}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close(); hub.CloseSession(domain.SessionKey(key)) })
	return session
}

func TestProxySharedToolsAndReconnect(t *testing.T) {
	f := newOAuthFixture(t)
	var calls atomic.Int32
	add := func(name string) {
		f.mcp.AddTool(&mcp.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`)}, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			calls.Add(1)
			var args struct {
				Text string `json:"text"`
			}
			require.NoError(t, json.Unmarshal(request.Params.Arguments, &args))
			return &mcp.CallToolResult{IsError: args.Text == "fail", Content: []mcp.Content{&mcp.TextContent{Text: args.Text}, &mcp.TextContent{Text: "tail"}}}, nil
		})
	}
	add("echo")
	add(strings.Repeat("a", 124))
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "oauth.db")})
	require.NoError(t, err)
	defer db.Close()
	repo := repository.NewOAuthTokenRepository(db)
	config := ServerConfig{Name: "tracker", URL: f.server.URL + "/mcp", Scopes: []string{"read"}}
	require.NoError(t, Login(t.Context(), config, "", repo, browser(t), nil))
	hub, err := toolhub.New()
	require.NoError(t, err)
	hubDone := make(chan error, 1)
	go func() { hubDone <- hub.Start(context.Background()) }()
	defer func() { require.NoError(t, hub.Shutdown(t.Context())); require.NoError(t, <-hubDone) }()
	m, err := New([]ServerConfig{config}, repo, repository.NewInboxRepository(db), hub, nil)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	require.NoError(t, m.Connect(ctx))
	initial := m.(*manager).remotes[0].session
	done := make(chan error, 1)
	go func() { done <- m.Start(ctx, nil) }()
	defer func() { cancel(); require.NoError(t, <-done) }()
	owner := hubClient(t, hub, "owner")
	second := hubClient(t, hub, "second")
	listed, err := owner.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, 1)
	assert.Equal(t, "tracker_echo", listed.Tools[0].Name)
	assert.Nil(t, listed.Tools[0].Meta)
	call := func(session *mcp.ClientSession, text string) *mcp.CallToolResult {
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "tracker_echo", Arguments: map[string]any{"text": text}})
		require.NoError(t, err)
		return result
	}
	result := call(owner, "hello")
	require.False(t, result.IsError)
	assert.Equal(t, "hello\ntail", result.Content[0].(*mcp.TextContent).Text)
	assert.True(t, call(owner, "fail").IsError)
	require.NoError(t, owner.Close())
	hub.CloseSession("owner")
	assert.False(t, call(second, "still connected").IsError)
	assert.EqualValues(t, 2, f.initializations.Load())
	assert.EqualValues(t, 3, calls.Load())
	f.mcp.RemoveTools("echo")
	add("new")
	require.NoError(t, initial.Close())
	require.Eventually(t, func() bool {
		listed, err := second.ListTools(t.Context(), nil)
		return err == nil && len(listed.Tools) == 1 && listed.Tools[0].Name == "tracker_new" && listed.Tools[0].Meta == nil && f.initializations.Load() == 3
	}, 2*time.Second, 10*time.Millisecond)
	result, err = second.CallTool(t.Context(), &mcp.CallToolParams{Name: "tracker_new", Arguments: map[string]any{"text": "reconnected"}})
	require.NoError(t, err)
	assert.False(t, result.IsError)
	assert.EqualValues(t, 1, f.registrations.Load())
}

func TestMissingLoginSkipsAndDefaults(t *testing.T) {
	f := newOAuthFixture(t)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "oauth.db")})
	require.NoError(t, err)
	defer db.Close()
	hub, err := toolhub.New()
	require.NoError(t, err)
	defer hub.Shutdown(t.Context())
	m, err := New([]ServerConfig{{Name: "missing", URL: f.server.URL + "/mcp"}}, repository.NewOAuthTokenRepository(db), repository.NewInboxRepository(db), hub, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	require.NoError(t, m.Connect(ctx))
	assert.Zero(t, f.initializations.Load())
	cancel()
	require.NoError(t, m.Start(ctx, nil))
}

type syncBuffer struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.String()
}

func TestToolsDuringOutage(t *testing.T) {
	f := newOAuthFixture(t)
	started, release := make(chan struct{}), make(chan struct{})
	f.mcp.AddTool(&mcp.Tool{Name: "send", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		started <- struct{}{}
		<-release
		return &mcp.CallToolResult{}, nil
	})
	repo := loginRepo(t)
	config := ServerConfig{Name: "tracker", URL: f.server.URL + "/mcp", Scopes: []string{"read"}}
	require.NoError(t, Login(t.Context(), config, "", repo, browser(t), nil))
	hub, err := toolhub.New()
	require.NoError(t, err)
	hubDone := make(chan error, 1)
	go func() { hubDone <- hub.Start(t.Context()) }()
	defer func() { require.NoError(t, hub.Shutdown(t.Context())); require.NoError(t, <-hubDone) }()
	var logs syncBuffer
	m, err := New([]ServerConfig{config}, repo, &unusedInbox{}, hub, slog.New(slog.NewTextHandler(&logs, nil)))
	require.NoError(t, err)
	require.NoError(t, m.Connect(t.Context()))
	session := m.(*manager).remotes[0].session
	done := make(chan error, 1)
	go func() { done <- m.Start(t.Context(), nil) }()
	defer func() { require.NoError(t, m.Shutdown(t.Context())); require.NoError(t, <-done) }()
	client := hubClient(t, hub, "owner")

	inFlight := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "tracker_send"})
		assert.NoError(t, err)
		inFlight <- result
	}()
	<-started
	require.NoError(t, f.server.Listener.Close())
	f.server.CloseClientConnections()
	result := <-inFlight
	close(release)
	require.NotNil(t, result)
	assert.Contains(t, result.Content[0].(*mcp.TextContent).Text, "may have run")

	assert.Contains(t, elicitationCall(t, client, "tracker_send", `{}`, true), "did not run")
	_ = session.Close()
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), "will retry") }, 5*time.Second, 10*time.Millisecond)
	assert.Contains(t, logs.String(), "connection lost")
	listed, err := client.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, 1)
	assert.Contains(t, elicitationCall(t, client, "tracker_send", `{}`, true), "did not run")
}

func TestLongOutageLogsOneFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs syncBuffer
		token := &oauth2.Token{AccessToken: "access"}
		// The HTTP client rejects this URL without using the network.
		r := &remote{
			config: ServerConfig{Name: "tracker", URL: "http://remote.example/mcp"},
			tokens: &tokenSource{ctx: t.Context(), saved: token, source: oauth2.StaticTokenSource(token)},
			client: mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil),
			logger: slog.New(slog.NewTextHandler(&logs, nil)),
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		require.NoError(t, r.run(ctx, nil))
		assert.Equal(t, 1, strings.Count(logs.String(), "will retry"))
	})
}

type failingTokens struct{ domain.OAuthTokenRepository }

func (f failingTokens) Refresh(context.Context, string, domain.OAuthToken, domain.OAuthToken) (bool, error) {
	return false, errors.New("private database error")
}

func TestRefreshFailureAndPersistenceRetry(t *testing.T) {
	f := newOAuthFixture(t)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "oauth.db")})
	require.NoError(t, err)
	defer db.Close()
	repo := repository.NewOAuthTokenRepository(db)
	config := ServerConfig{Name: "tracker", URL: f.server.URL + "/mcp", Scopes: []string{"read"}}
	require.NoError(t, Login(t.Context(), config, "", repo, browser(t), nil))
	stored, err := repo.Get(t.Context(), config.Name)
	require.NoError(t, err)
	stored.Expiry = time.Now().Add(-time.Minute)
	require.NoError(t, repo.Save(t.Context(), config.Name, stored))
	source, err := restoreTokens(t.Context(), config, failingTokens{repo})
	require.NoError(t, err)
	_, err = source.Token()
	require.ErrorContains(t, err, "persist MCP tokens")
	source.repository = repo
	err = source.refreshRejected("Bearer initial-access")
	require.NoError(t, err)
	assert.EqualValues(t, 1, f.refreshes.Load())
	stored, err = repo.Get(t.Context(), config.Name)
	require.NoError(t, err)
	assert.Equal(t, "rotated-refresh", stored.RefreshToken)
}

func TestShutdownConnectedBeforeStart(t *testing.T) {
	f := newOAuthFixture(t)
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "oauth.db")})
	require.NoError(t, err)
	defer db.Close()
	repo := repository.NewOAuthTokenRepository(db)
	config := ServerConfig{Name: "tracker", URL: f.server.URL + "/mcp", Scopes: []string{"read"}}
	require.NoError(t, Login(t.Context(), config, "", repo, browser(t), nil))
	hub, err := toolhub.New()
	require.NoError(t, err)
	defer hub.Shutdown(t.Context())
	m, err := New([]ServerConfig{config}, repo, repository.NewInboxRepository(db), hub, nil)
	require.NoError(t, err)
	require.NoError(t, m.Connect(t.Context()))
	session := m.(*manager).remotes[0].session
	require.NotNil(t, session)
	wait := make(chan error, 1)
	go func() { wait <- session.Wait() }()
	require.NoError(t, m.Shutdown(t.Context()))
	select {
	case err := <-wait:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("connected session did not close")
	}
}

func TestConnectDoesNotWaitForEventStream(t *testing.T) {
	f := newOAuthFixture(t)
	f.mcp.AddTool(&mcp.Tool{Name: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{}, nil
	})
	repo := loginRepo(t)
	config := ServerConfig{Name: "tracker", URL: f.server.URL + "/mcp", Scopes: []string{"read"}}
	require.NoError(t, Login(t.Context(), config, "", repo, browser(t), nil))
	release := make(chan struct{})
	defer close(release)
	handler := f.server.Config.Handler
	f.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/mcp" {
			<-release
			return
		}
		handler.ServeHTTP(w, r)
	})
	hub, err := toolhub.New()
	require.NoError(t, err)
	defer hub.Shutdown(t.Context())
	m, err := New([]ServerConfig{config}, repo, &unusedInbox{}, hub, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- m.Connect(t.Context()) }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Connect waits for the event stream")
	}
	defer m.Shutdown(t.Context())
	assert.NotNil(t, m.(*manager).remotes[0].session)
}

type blockedTokens struct {
	domain.OAuthTokenRepository
	entered chan struct{}
}

func (b blockedTokens) Get(ctx context.Context, _ string) (domain.OAuthToken, error) {
	close(b.entered)
	<-ctx.Done()
	return domain.OAuthToken{}, ctx.Err()
}

func TestShutdownDuringConnect(t *testing.T) {
	hub, err := toolhub.New()
	require.NoError(t, err)
	defer hub.Shutdown(t.Context())
	entered := make(chan struct{})
	m, err := New([]ServerConfig{{Name: "tracker", URL: "http://127.0.0.1:1/mcp"}}, blockedTokens{entered: entered}, &unusedInbox{}, hub, nil)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- m.Connect(t.Context()) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("Connect did not reach repository")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	require.NoError(t, m.Shutdown(ctx))
	require.ErrorIs(t, <-done, context.Canceled)
}

type unusedInbox struct{ domain.InboxRepository }

func TestProxyCallErrors(t *testing.T) {
	f := newOAuthFixture(t)
	f.mcp.AddTool(&mcp.Tool{Name: "send", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return nil, &jsonrpc.Error{Code: -32021, Message: "missing client capability"}
	})
	db, err := repository.New(t.Context(), repository.Config{Path: filepath.Join(t.TempDir(), "oauth.db")})
	require.NoError(t, err)
	defer db.Close()
	repo := repository.NewOAuthTokenRepository(db)
	config := ServerConfig{Name: "tracker", URL: f.server.URL + "/mcp", Scopes: []string{"read"}}
	require.NoError(t, Login(t.Context(), config, "", repo, browser(t), nil))
	hub, err := toolhub.New()
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- hub.Start(t.Context()) }()
	defer func() { require.NoError(t, hub.Shutdown(t.Context())); require.NoError(t, <-done) }()
	var logs bytes.Buffer
	m, err := New([]ServerConfig{config}, repo, repository.NewInboxRepository(db), hub, slog.New(slog.NewTextHandler(&logs, nil)))
	require.NoError(t, err)
	require.NoError(t, m.Connect(t.Context()))
	defer m.Shutdown(t.Context())
	client := hubClient(t, hub, "owner")
	t.Run("server error", func(t *testing.T) {
		text := elicitationCall(t, client, "tracker_send", `{}`, true)
		assert.Contains(t, text, "-32021")
		assert.Contains(t, text, "missing client capability")
		assert.Contains(t, logs.String(), "missing client capability")
	})
	for _, status := range []int{http.StatusBadGateway, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f.runtimeStatus.Store(int32(status))
			defer f.runtimeStatus.Store(0)
			text := elicitationCall(t, client, "tracker_send", `{}`, true)
			assert.Contains(t, text, "may have run")
			assert.Contains(t, text, "Check its effect before calling again")
			assert.NotContains(t, text, "-32005")
			assert.NotContains(t, text, "rejected")
			assert.NotContains(t, text, http.StatusText(status))
			assert.NotContains(t, text, f.server.URL)
			assert.Contains(t, logs.String(), http.StatusText(status))
		})
	}
}

func TestResultNamesNonTextContent(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "workspace", Version: "1"}, nil)
	for name, isError := range map[string]bool{"render": false, "fail": true} {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{IsError: isError, Content: []mcp.Content{
				&mcp.ImageContent{MIMEType: "image/png"},
				&mcp.TextContent{Text: "caption"},
				&mcp.AudioContent{MIMEType: "audio/wav"},
				&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "file:///report.pdf", Blob: []byte("data")}},
				&mcp.ResourceLink{URI: "https://remote.example/log", Name: "log"},
				&mcp.EmbeddedResource{},
			}}, nil
		})
	}
	client := elicitationProxyClient(t, server, true)
	for name, isError := range map[string]bool{"workspace_render": false, "workspace_fail": true} {
		text := elicitationCall(t, client, name, `{}`, isError)
		for _, want := range []string{"caption\n", "image/png", "audio/wav", "file:///report.pdf", "https://remote.example/log"} {
			assert.Contains(t, text, want)
		}
	}
}
