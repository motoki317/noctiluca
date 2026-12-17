package core

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/shellquote"
	"github.com/motoki317/noctiluca/prompts"
)

func (c *core) toolNotes(ctx context.Context) string {
	var notes strings.Builder
	notes.WriteString(c.toolGuide)
	for _, instance := range c.messaging.instances {
		if text := instance.config.Adapter.ToolNotes(ctx); text != "" {
			notes.WriteString("\n\n" + prompts.Render("messaging", prompts.File{Name: instance.config.Name, Text: text}))
		}
	}
	return notes.String()
}

func toolBinary(binary string) string {
	const name = "noctiluca"
	path, err := exec.LookPath(name)
	if err != nil {
		return binary
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return binary
	}
	if current, err := filepath.EvalSymlinks(binary); err == nil && current == resolved {
		return name
	}
	return binary
}

func toolGuide(binary string, tools []domain.Tool) string {
	var shared, mainOnly []string
	for _, tool := range tools {
		switch {
		case tool.OnDemand:
		case tool.MainSessionOnly:
			mainOnly = append(mainOnly, tool.Name)
		default:
			shared = append(shared, tool.Name)
		}
	}
	return prompts.Render("session", prompts.Command{Binary: shellquote.Command([]string{toolBinary(binary)}), Shared: strings.Join(shared, ", "), MainOnly: strings.Join(mainOnly, ", ")})
}
