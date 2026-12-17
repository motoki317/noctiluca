package memory

import (
	"context"
	"errors"
	"io/fs"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func Prompt(memory domain.MemoryStore, notes string, next domain.PromptAssembler) domain.PromptAssembler {
	return func(ctx context.Context, session domain.ToolSession) (string, error) {
		data := prompts.Memory{Notes: notes}
		if memory != nil {
			hasRemote, err := memory.HasRemote(ctx)
			if err != nil {
				return "", err
			}
			data.Store = &prompts.Store{Dir: memory.Dir(), Remote: hasRemote}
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
					data.Store.Files = append(data.Store.Files, prompts.File{Name: name, Text: text})
				}
			}
		}
		result := prompts.Render("memory", data)
		if next != nil {
			text, err := next(ctx, session)
			if err != nil {
				return "", err
			}
			result += text
		}
		return result, nil
	}
}
