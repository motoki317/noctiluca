package memory

import (
	"context"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/prompts"
)

func Prompt(ctx context.Context, memory domain.MemoryStore, notes string) (string, error) {
	var parts []string
	if notes != "" {
		parts = append(parts, notes)
	}
	if memory != nil {
		hasRemote, err := memory.HasRemote(ctx)
		if err != nil {
			return "", err
		}
		files, err := memory.PromptFiles()
		if err != nil {
			return "", err
		}
		parts = append(parts, prompts.Render("memory", prompts.Memory{Dir: memory.Dir(), Remote: hasRemote, Files: files}))
	}
	return strings.Join(parts, "\n\n"), nil
}
