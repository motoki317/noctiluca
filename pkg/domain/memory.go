package domain

import (
	"context"

	"github.com/motoki317/noctiluca/prompts"
)

type MemoryStore interface {
	Dir() string
	HasRemote(ctx context.Context) (bool, error)
	// PromptFiles returns the non-empty files that every session's prompt contains: those in owner/, then core.md.
	PromptFiles() ([]prompts.File, error)
}
