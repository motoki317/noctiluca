package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/motoki317/noctiluca/pkg/domain"
)

type LoginPrompt func(authorizationURL string, paste func(string) bool)

func Login(ctx context.Context, config ServerConfig, clientSecret string, repository domain.OAuthTokenRepository, output io.Writer, prompt LoginPrompt) error {
	if err := Validate([]ServerConfig{config}); err != nil {
		return err
	}
	httpClient := oauthHTTPClient(config.URL)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen for OAuth redirect: %w", err)
	}
	// Keep one listener alive because the MCP SDK may re-authorize after a scope challenge.
	callbacks := serveCallbacks(listener)
	defer callbacks.close()
	var callbackErr error
	var reg *registration
	var audience string
	handlerConfig := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:         callbacks.redirect,
		RequestRefreshToken: true,
		// Slite returns a matching iss without advertising RFC 9207 support. The SDK still rejects a mismatch.
		AcceptUnadvertisedIss: true,
		ScopeFilter: func(discovered []string) []string {
			if config.Scopes != nil {
				return config.Scopes
			}
			return discovered
		},
		Client: httpClient,
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			// The SDK can retry a denied login when it falls back from discover to initialize.
			if callbackErr != nil {
				return nil, callbackErr
			}
			u, err := url.Parse(args.URL)
			if err != nil || !validURL(args.URL) {
				return nil, errors.New("invalid OAuth authorization URL")
			}
			audience = u.Query().Get("resource")
			result, err := callbacks.receive(ctx, u, output, prompt)
			callbackErr = err
			return result, err
		},
		NewTokenSource: func(refreshCtx context.Context, cfg *oauth2.Config, token *oauth2.Token) (oauth2.TokenSource, error) {
			reg = &registration{Resource: config.URL, Audience: audience, LoginID: uuid.NewString(), OAuth: *cfg}
			reg.OAuth.Scopes = grantedScopes(token, cfg.Scopes)
			return refreshSource(refreshCtx, cfg, token, audience), nil
		},
	}
	if config.ClientID == "" {
		handlerConfig.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "noctiluca", RedirectURIs: []string{callbacks.redirect},
			GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}, TokenEndpointAuthMethod: "none",
		}}
	} else {
		handlerConfig.PreregisteredClient = &oauthex.ClientCredentials{ClientID: config.ClientID, Issuer: config.AuthorizationServer}
		if clientSecret != "" {
			handlerConfig.PreregisteredClient.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: clientSecret}
		}
	}
	handler, err := auth.NewAuthorizationCodeHandler(handlerConfig)
	if err != nil {
		return err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "noctiluca", Version: "0.1.0"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: config.URL, OAuthHandler: handler, HTTPClient: oauthHTTPClient(config.URL)}
	session, err := client.Connect(ctx, transport, nil)
	if source, _ := handler.TokenSource(ctx); err == nil && source == nil && config.ClientID != "" {
		_ = session.Close()
		// Some servers challenge only tool calls.
		var req *http.Request
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, config.URL, nil)
		if err == nil {
			err = handler.Authorize(ctx, req, &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{}, Body: http.NoBody})
		}
		if err == nil {
			session, err = client.Connect(ctx, transport, nil)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var rejected *oauth2.RetrieveError
		if clientSecret != "" && errors.As(err, &rejected) {
			// Token responses can echo credentials even in the OAuth error code.
			statusCode := rejected.Response.StatusCode
			status := strconv.Itoa(statusCode)
			if text := http.StatusText(statusCode); text != "" {
				status += " " + text
			}
			switch code := rejected.ErrorCode; code {
			case "invalid_request", "invalid_client", "invalid_grant", "unauthorized_client", "unsupported_grant_type", "invalid_scope",
				"invalid_target", "server_error", "temporarily_unavailable":
				status += ", " + code
			}
			return fmt.Errorf("MCP login failed: token request rejected (%s)", status)
		}
		return fmt.Errorf("MCP login failed: %w", err)
	}
	defer session.Close()
	source, _ := handler.TokenSource(ctx)
	if source == nil || reg == nil {
		message := "MCP server did not request OAuth authorization"
		if config.ClientID == "" {
			message += "; a server without dynamic client registration needs client_id and authorization_server (https://noctiluca.toki317.dev/mcp-servers.html)"
		}
		return errors.New(message)
	}
	token, err := source.Token()
	if err != nil {
		return errors.New("MCP login token is unavailable")
	}
	return saveToken(ctx, repository, config.Name, *reg, token)
}

type callbackResult struct {
	result *auth.AuthorizationResult
	err    error
}

type callbackServer struct {
	redirect     string
	server       *http.Server
	serve        chan error
	mu           sync.Mutex
	awaitedState string
	results      chan callbackResult
}

func serveCallbacks(listener net.Listener) *callbackServer {
	c := &callbackServer{redirect: "http://" + listener.Addr().String() + "/callback", serve: make(chan error, 1), results: make(chan callbackResult, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		if !c.accept(r.URL.Query()) {
			http.Error(w, "Invalid authorization state", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "Authorization response received. Check the terminal for the login result.")
	})
	c.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { c.serve <- c.server.Serve(listener) }()
	return c
}

func (c *callbackServer) accept(q url.Values) bool {
	c.mu.Lock()
	valid := c.awaitedState != "" && q.Get("state") == c.awaitedState
	if valid {
		c.awaitedState = ""
	}
	c.mu.Unlock()
	if !valid {
		return false
	}
	var result callbackResult
	if q.Get("error") != "" || q.Get("code") == "" {
		// The SDK only validates iss on successful callbacks. Never display an unvalidated error response.
		result.err = errors.New("authorization denied or code missing")
	} else {
		result.result = &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}
	}
	c.results <- result
	return true
}

func (c *callbackServer) receive(ctx context.Context, authorizationURL *url.URL, output io.Writer, prompt LoginPrompt) (*auth.AuthorizationResult, error) {
	c.mu.Lock()
	c.awaitedState = authorizationURL.Query().Get("state")
	c.mu.Unlock()
	if _, err := fmt.Fprintln(output, authorizationURL); err != nil {
		return nil, err
	}
	if prompt != nil {
		prompt(authorizationURL.String(), func(line string) bool {
			u, err := url.Parse(line)
			return err == nil && strings.HasPrefix(line, c.redirect+"?") && c.accept(u.Query())
		})
	}
	select {
	case r := <-c.results:
		return r.result, r.err
	case err := <-c.serve:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *callbackServer) close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if c.server.Shutdown(ctx) != nil {
		_ = c.server.Close()
	}
}
