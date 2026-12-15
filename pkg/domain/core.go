package domain

import (
	"context"
	"errors"
	"slices"
)

type AcceptRule struct {
	AnySender      bool
	Users          []string
	Groups         []string
	Bots           []string
	Ignore         bool
	RequireMention bool
}

func (r AcceptRule) ValidateSenderIDs() error {
	if slices.Contains(r.Users, "") {
		return errors.New("accepted user ID must not be empty")
	}
	if slices.Contains(r.Bots, "") {
		return errors.New("accepted bot ID must not be empty")
	}
	return nil
}

// PromptAssembler loads instructions when a model process opens, including on resume.
type PromptAssembler func(context.Context, ToolSession) (string, error)

type Core interface {
	Start(context.Context) error
	Shutdown(context.Context) error
}
