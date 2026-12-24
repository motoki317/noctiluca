package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
	"golang.org/x/sync/errgroup"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/lifecycle"
	"github.com/motoki317/noctiluca/prompts"
)

const mcpRetryKey = "_mcp_retry"

// The MCP SDK has no second-401 hook. Track the single retry per request so concurrent calls stay isolated.
func authorizedTransport(endpoint string, source *tokenSource, base http.RoundTripper) http.RoundTripper {
	origin, _ := url.Parse(endpoint)
	authed := &oauth2.Transport{Source: source, Base: base}
	return roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Scheme != origin.Scheme || dialAddress(request.URL) != dialAddress(origin) {
			return nil, errors.New("cross-origin MCP redirect")
		}
		for attempt := 0; ; attempt++ {
			response, err := authed.RoundTrip(request)
			if err != nil {
				return nil, err
			}
			if response.StatusCode == http.StatusUnauthorized {
				closeAuthResponse(response)
				if attempt > 0 {
					return nil, source.fail("authorization rejected after refresh (401)")
				}
				if err := source.refreshRejected(response.Request.Header.Get("Authorization")); err != nil {
					return nil, err
				}
				request = request.Clone(request.Context())
				if request.Body != nil {
					if request.GetBody == nil {
						return nil, errors.New("MCP request body cannot be retried")
					}
					request.Body, err = request.GetBody()
					if err != nil {
						return nil, err
					}
				}
				continue
			}
			if response.StatusCode == http.StatusForbidden {
				challenges, _ := oauthex.ParseWWWAuthenticate(response.Header.Values("WWW-Authenticate"))
				for _, challenge := range challenges {
					if challenge.Scheme == "bearer" && challenge.Params["error"] == "insufficient_scope" {
						closeAuthResponse(response)
						return nil, missingScope(challenge.Params["scope"])
					}
				}
			}
			return response, nil
		}
	})
}

type missingScope string

func (s missingScope) Error() string {
	return fmt.Sprintf("the login lacks a scope (403 insufficient_scope); add %q to mcp_servers.scopes", string(s))
}

func closeAuthResponse(response *http.Response) {
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
}

type manager struct {
	life       lifecycle.Group
	configs    []ServerConfig
	repository domain.OAuthTokenRepository
	inbox      domain.InboxRepository
	hub        domain.ToolHub
	logger     *slog.Logger
	remotes    []*remote
}

type remote struct {
	config    ServerConfig
	hub       domain.ToolHub
	inbox     domain.InboxRepository
	logger    *slog.Logger
	client    *mcp.Client
	tokens    *tokenSource
	loginID   string
	session   *mcp.ClientSession
	stopClose func() bool
	changed   chan struct{}
}

func New(configs []ServerConfig, repository domain.OAuthTokenRepository, inbox domain.InboxRepository, hub domain.ToolHub, logger *slog.Logger) (domain.ExternalTools, error) {
	if err := Validate(configs); err != nil {
		return nil, err
	}
	if repository == nil || inbox == nil || hub == nil {
		return nil, errors.New("external MCP dependencies are required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	configs = slices.Clone(configs)
	for i := range configs {
		configs[i].Scopes = slices.Clone(configs[i].Scopes)
	}
	return &manager{configs: configs, repository: repository, inbox: inbox, hub: hub, logger: logger}, nil
}

func (m *manager) Connect(ctx context.Context) error {
	ctx, finish, err := m.life.Begin(ctx)
	if err != nil {
		return err
	}
	defer finish()

	for _, config := range m.configs {
		tokens, err := restoreTokens(ctx, config, m.repository)
		if errors.Is(err, domain.ErrNotFound) {
			m.logger.WarnContext(ctx, "Skipping MCP server without login", "server", config.Name, "command", "noctiluca mcp-login "+config.Name)
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("could not load MCP login")
		}
		r := &remote{config: config, hub: m.hub, inbox: m.inbox, logger: m.logger, tokens: tokens, loginID: tokens.registration.LoginID, changed: make(chan struct{}, 1)}
		if expiry := r.tokens.expiresWithoutRefresh(); !expiry.IsZero() && !expiry.After(time.Now().Add(30*24*time.Hour)) {
			m.logger.WarnContext(ctx, "MCP login expires without a refresh token", "server", config.Name, "expiry", expiry.UTC().Format(time.RFC3339), "command", "noctiluca mcp-login "+config.Name)
		}
		r.client = mcp.NewClient(&mcp.Implementation{Name: "noctiluca", Version: "0.1.0"}, &mcp.ClientOptions{
			// The SDK reports why a keepalive closed the session only to this logger.
			Logger:    m.logger.With("server", config.Name),
			KeepAlive: time.Minute,
			Capabilities: &mcp.ClientCapabilities{
				Elicitation: &mcp.ElicitationCapabilities{Form: &mcp.FormElicitationCapabilities{}},
			},
			MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true},
			ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
				select {
				case r.changed <- struct{}{}:
				default:
				}
			},
		})
		r.client.AddSendingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
				// Legacy elicitation requires a mid-call answer, and a turn cannot wait for the owner.
				if params, ok := request.GetParams().(*mcp.InitializeParams); ok {
					params.Capabilities.Elicitation = nil
				}
				return next(ctx, method, request)
			}
		})
		m.remotes = append(m.remotes, r)
		if err := r.connect(ctx); err != nil {
			if r.tokens.err() != nil {
				if err := r.disable(ctx, nil); err != nil {
					return err
				}
				continue
			}
			r.logger.WarnContext(ctx, "MCP server connection failed; will retry", "server", config.Name, "error", err)
		}
	}
	return ctx.Err()
}

func (m *manager) Start(ctx context.Context, notify func()) error {
	ctx, finish, beginErr := m.life.Begin(ctx)
	if beginErr != nil {
		return beginErr
	}
	defer finish()

	g, ctx := errgroup.WithContext(ctx)
	for _, r := range m.remotes {
		g.Go(func() error { return r.run(ctx, notify) })
	}
	if len(m.remotes) == 0 {
		<-ctx.Done()
	}
	return g.Wait()
}

func (r *remote) connect(ctx context.Context) (err error) {
	defer func() {
		if scope, ok := errors.AsType[missingScope](err); ok {
			err = r.tokens.fail(scope.Error())
		}
	}()
	connectCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Client.Timeout covers the whole response, so it would abort a tool call that runs longer.
	client := oauthHTTPClient(r.config.URL)
	client.Transport = authorizedTransport(r.config.URL, r.tokens, client.Transport)
	client.Timeout = 0
	session, err := r.client.Connect(connectCtx, &mcp.StreamableClientTransport{
		Endpoint:   r.config.URL,
		HTTPClient: client,
		// The SDK opens this stream during Connect but ignores connectCtx, so a server that never answers would block startup.
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return fmt.Errorf("MCP connection failed: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	if err := r.register(connectCtx, session); err != nil {
		stop()
		_ = session.Close()
		return err
	}
	r.session = session
	r.stopClose = stop
	return nil
}

func (r *remote) register(ctx context.Context, session *mcp.ClientSession) error {
	var tools []domain.Tool
	inputRequired := supportsInputRequired(session)
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return fmt.Errorf("MCP tool discovery failed: %w", err)
		}
		name := r.config.Name + "_" + tool.Name
		if !domain.ValidToolName(name) {
			r.logger.WarnContext(ctx, "Skipping invalid MCP tool name", "server", r.config.Name, "tool", name)
			continue
		}
		inputSchema := tool.InputSchema
		retryEnabled := false
		if inputRequired {
			inputSchema, retryEnabled = addRetryProperty(inputSchema)
		}
		schema, err := json.Marshal(inputSchema)
		if err != nil {
			return errors.New("MCP tool schema is invalid")
		}
		tools = append(tools, domain.Tool{Name: name, Description: tool.Description, InputSchema: schema, ReadOnly: tool.Annotations != nil && tool.Annotations.ReadOnlyHint, OnDemand: true, TextResult: true, Handler: func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
			if err := r.tokens.err(); err != nil {
				return nil, err
			}
			params, err := toolCallParams(tool.Name, input, retryEnabled)
			if err != nil {
				return nil, err
			}
			var reached atomic.Bool
			ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { reached.Store(true) }})
			result, err := session.CallTool(ctx, params)
			// A call can have side effects, so the handler never retries a failed call.
			if err != nil {
				if authErr := r.tokens.err(); authErr != nil {
					return nil, authErr
				}
				r.logger.WarnContext(ctx, "MCP tool call failed", "server", r.config.Name, "tool", name, "error", err)
				if scope, ok := errors.AsType[missingScope](err); ok {
					return nil, r.tokens.loginError(scope.Error())
				}
				// The SDK returns the same errors for unsent calls and for sent calls that lost their reply.
				if !reached.Load() {
					return nil, errors.New(prompts.Render("mcp-unreachable", name))
				}
				var rpcErr *jsonrpc.Error
				// The SDK uses its private ErrRejected sentinel when no JSON-RPC reply arrives.
				if errors.As(err, &rpcErr) && (rpcErr.Code != -32005 || rpcErr.Message != "rejected by transport") {
					return nil, fmt.Errorf("MCP error %d: %s", rpcErr.Code, rpcErr.Message)
				}
				// Transport errors can contain private endpoint URLs.
				return nil, errors.New(prompts.Render("mcp-no-result", nil))
			}
			if result.NeedsInput() {
				return inputRequiredResult(name, result, retryEnabled)
			}
			var parts, omitted []string
			for _, content := range result.Content {
				switch content := content.(type) {
				case *mcp.TextContent:
					parts = append(parts, content.Text)
				case *mcp.ImageContent:
					omitted = append(omitted, "image "+content.MIMEType)
				case *mcp.AudioContent:
					omitted = append(omitted, "audio "+content.MIMEType)
				case *mcp.EmbeddedResource:
					resource := "resource"
					if content.Resource != nil {
						resource += " " + content.Resource.URI
					}
					omitted = append(omitted, resource)
				case *mcp.ResourceLink:
					omitted = append(omitted, "link "+content.URI)
				}
			}
			if len(omitted) > 0 {
				parts = append(parts, prompts.Render("mcp-omitted", strings.Join(omitted, ", ")))
			}
			text := strings.Join(parts, "\n")
			if result.IsError {
				return nil, errors.New(text)
			}
			return json.Marshal(text)
		}})
	}
	return r.hub.SetSource("external:"+r.config.Name, tools)
}

func supportsInputRequired(session *mcp.ClientSession) bool {
	return session.InitializeResult().ProtocolVersion >= "2026-07-28"
}

func addRetryProperty(input any) (any, bool) {
	schema, ok := input.(map[string]any)
	if !ok || schema == nil {
		return input, false
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok && schema["properties"] != nil {
		return input, false
	}
	if _, exists := properties[mcpRetryKey]; exists {
		return input, false
	}
	// The SDK can cache the listed schema, so amend copies for the hub.
	schema = maps.Clone(schema)
	properties = maps.Clone(properties)
	if properties == nil {
		properties = make(map[string]any)
	}
	properties[mcpRetryKey] = map[string]any{"type": "object", "description": prompts.Render("mcp-retry", nil)}
	schema["properties"] = properties
	return schema, true
}

func toolCallParams(name string, input json.RawMessage, retryEnabled bool) (*mcp.CallToolParams, error) {
	params := &mcp.CallToolParams{Name: name, Arguments: input}
	if !retryEnabled {
		return params, nil
	}
	// Raw values preserve the digits of numbers the server may bind to its request state.
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(input, &arguments); err != nil {
		return nil, errors.New("invalid MCP tool arguments")
	}
	raw, ok := arguments[mcpRetryKey]
	if !ok {
		return params, nil
	}
	var retry struct {
		RequestState   string               `json:"requestState"`
		InputResponses mcp.InputResponseMap `json:"inputResponses"`
	}
	if err := json.Unmarshal(raw, &retry); err != nil || len(retry.InputResponses) == 0 {
		return nil, fmt.Errorf("invalid %s: expected inputResponses with form answers", mcpRetryKey)
	}
	for _, response := range retry.InputResponses {
		if _, ok := response.(*mcp.ElicitResult); !ok {
			return nil, fmt.Errorf("invalid %s: inputResponses must contain only form answers", mcpRetryKey)
		}
	}
	delete(arguments, mcpRetryKey)
	params.Arguments = arguments
	params.RequestState = retry.RequestState
	params.InputResponses = retry.InputResponses
	return params, nil
}

func inputRequiredResult(name string, result *mcp.CallToolResult, retryEnabled bool) (json.RawMessage, error) {
	if len(result.InputRequests) == 0 {
		return nil, errors.New(prompts.Render("mcp-busy", name))
	}
	for _, request := range result.InputRequests {
		form, ok := request.(*mcp.ElicitParams)
		if !ok || (form.Mode != "form" && form.Mode != "") {
			return nil, errors.New(prompts.Render("mcp-unsupported", name))
		}
	}
	if !retryEnabled {
		return nil, errors.New(prompts.Render("mcp-form-unavailable", name))
	}
	challenge, err := json.Marshal(struct {
		InputRequests mcp.InputRequestMap `json:"inputRequests"`
		RequestState  string              `json:"requestState"`
	}{result.InputRequests, result.RequestState})
	if err != nil {
		return nil, errors.New(prompts.Render("mcp-form-encoding", name))
	}
	instructions := prompts.Render("mcp-form", prompts.Form{Name: name, RetryKey: mcpRetryKey, Challenge: string(challenge)})
	return json.Marshal(instructions)
}

func (r *remote) run(ctx context.Context, notify func()) error {
	defer r.close()
	var expiry <-chan time.Time
	if at := r.tokens.expiresWithoutRefresh(); !at.IsZero() {
		timer := time.NewTimer(time.Until(at))
		defer timer.Stop()
		expiry = timer.C
	}
	delay := time.Second
	for ctx.Err() == nil {
		if r.tokens.err() != nil {
			return r.disable(ctx, notify)
		}
		if r.session == nil {
			if err := r.connect(ctx); err != nil {
				if r.tokens.err() != nil {
					return r.disable(ctx, notify)
				}
				if delay == time.Second {
					r.logger.WarnContext(ctx, "MCP server connection failed; will retry", "server", r.config.Name, "error", err)
				}
				if !retryAfter(ctx, delay) {
					break
				}
				delay = min(delay*2, 30*time.Second)
				continue
			}
			r.logger.InfoContext(ctx, "MCP server connected", "server", r.config.Name)
		}
		delay = time.Second
		closed := make(chan error, 1)
		session := r.session
		go func() { closed <- session.Wait() }()
		connected := true
		for connected {
			select {
			case <-ctx.Done():
				return nil
			case <-r.tokens.failed:
				return r.disable(ctx, notify)
			case <-expiry:
				r.tokens.fail("access token expired without a refresh token")
				return r.disable(ctx, notify)
			case err := <-closed:
				if ctx.Err() == nil {
					r.logger.WarnContext(ctx, "MCP server connection lost; will reconnect", "server", r.config.Name, "error", err)
				}
				connected = false
			case <-r.changed:
				listCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := r.register(listCtx, session)
				cancel()
				if err != nil {
					r.logger.WarnContext(ctx, "MCP tool refresh failed", "server", r.config.Name, "error", err)
				}
			}
		}
		_ = r.close()
	}
	return nil
}

func (r *remote) close() error {
	if r.session == nil {
		return nil
	}
	r.stopClose()
	err := r.session.Close()
	r.session = nil
	// The server can also reject the session's DELETE request after it revokes the token.
	if r.tokens.err() != nil {
		return nil
	}
	return err
}

func (r *remote) disable(ctx context.Context, notify func()) error {
	if err := r.hub.SetSource("external:"+r.config.Name, nil); err != nil {
		return err
	}
	reason := r.tokens.err().Error()
	r.logger.WarnContext(ctx, "Skipping MCP server until re-login", "server", r.config.Name, "error", reason)
	key := "mcp-auth:" + r.config.Name + ":" + r.loginID
	_, err := r.inbox.Enqueue(ctx, domain.NewOwnerNotice(key, reason))
	if err == nil && notify != nil {
		notify()
	}
	return err
}

func retryAfter(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (m *manager) Shutdown(ctx context.Context) error {
	if err := m.life.Shutdown(ctx); err != nil {
		return err
	}
	var result error
	for _, r := range m.remotes {
		result = errors.Join(result, r.close())
	}
	return result
}
