package domain

import (
	"context"
	"encoding/json"
	"regexp"
)

type Tool struct {
	ReadOnly bool
	// MainSessionOnly marks a tool that writes to chat, reports to the main session later, or compacts or closes the main session.
	// Subagents and watch commands share their session's hub grant, so only the tool notes keep them from these tools.
	MainSessionOnly bool
	// OnDemand keeps external tools out of the system prompt's tool list. The model finds them with `tool list`.
	OnDemand    bool
	Name        string
	Description string
	InputSchema json.RawMessage
	// TextResult means that the handler returns a JSON string, which the hub sends as plain text.
	TextResult bool
	Handler    func(ctx context.Context, input json.RawMessage) (json.RawMessage, error)
}

type ToolSession struct {
	Key SessionKey
	Hub MCPEndpoint `json:"-"`
}

type toolSessionKey struct{}

func WithToolSession(ctx context.Context, session ToolSession) context.Context {
	return context.WithValue(ctx, toolSessionKey{}, session)
}

func ToolSessionFromContext(ctx context.Context) (ToolSession, bool) {
	session, ok := ctx.Value(toolSessionKey{}).(ToolSession)
	return session, ok
}

type ToolHub interface {
	Start(ctx context.Context) error
	Shutdown(ctx context.Context) error
	AddSource(name string, tools []Tool) error
	ReplaceSource(name string, tools []Tool) error
	OpenSession(key SessionKey) (MCPEndpoint, error)
	CloseSession(key SessionKey)
}

type ExternalTools interface {
	Shutdown(context.Context) error
	Connect(ctx context.Context) error
	Start(ctx context.Context, notify func()) error
}

var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func ValidToolName(name string) bool { return toolNamePattern.MatchString(name) }
