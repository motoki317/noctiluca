package memory

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func Prompt(memory domain.MemoryStore, notes string, next domain.PromptAssembler) domain.PromptAssembler {
	return func(ctx context.Context, session domain.ToolSession) (string, error) {
		var parts []string
		if notes != "" {
			parts = append(parts, notes)
		}
		if memory != nil {
			hasRemote, err := memory.HasRemote(ctx)
			if err != nil {
				return "", err
			}
			store := prompts.Memory{Dir: memory.Dir(), Remote: hasRemote}
			names, err := memory.List(ctx, "owner")
			if err != nil {
				return "", err
			}
			for _, name := range append(names, "core.md") {
				text, err := memory.Read(ctx, name)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return "", err
				}
				if text != "" {
					store.Files = append(store.Files, prompts.File{Name: name, Text: text})
				}
			}
			parts = append(parts, prompts.Render("memory", store))
		}
		if next != nil {
			text, err := next(ctx, session)
			if err != nil {
				return "", err
			}
			parts = append(parts, text)
		}
		return strings.Join(parts, "\n\n"), nil
	}
}
