package core

import (
	"context"
	"log/slog"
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
		if text := instance.config.Adapter.ToolNotes(instance.ownerChannel(ctx)); text != "" {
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

func toolGuide(binary string, shared, main []domain.Tool) string {
	names := func(tools []domain.Tool) string {
		var list []string
		for _, tool := range tools {
			if !tool.OnDemand {
				list = append(list, tool.Name)
			}
		}
		return strings.Join(list, ", ")
	}
	return prompts.Render("session", prompts.Command{Binary: shellquote.Command([]string{toolBinary(binary)}), Shared: names(shared), MainOnly: names(main)})
}

func (m *messagingInstance) ownerChannel(ctx context.Context) string {
	provider, ok := m.config.Adapter.(domain.DirectMessageProvider)
	if !ok || m.config.Owner == "" {
		return ""
	}
	m.ownerDMMu.Lock()
	defer m.ownerDMMu.Unlock()
	if m.ownerDM == "" {
		ref, err := provider.DirectMessage(ctx, m.config.Owner)
		if err != nil {
			slog.WarnContext(ctx, "Resolve owner DM for tool notes failed", "messaging", m.config.Name, "error", err)
			return ""
		}
		_, m.ownerDM, _, _ = domain.ParseConversationRef(ref)
	}
	return m.ownerDM
}
