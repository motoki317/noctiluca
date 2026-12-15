package memory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
)

func Prompt(memory domain.MemoryStore, notes string, next domain.PromptAssembler) domain.PromptAssembler {
	return func(ctx context.Context, session domain.ToolSession) (string, error) {
		var context strings.Builder
		if notes != "" {
			context.WriteString("Session and messaging notes:\n" + notes + "\n\n")
		}
		if memory != nil {
			hasRemote, err := memory.HasRemote(ctx)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&context, "Memory notes:\n"+
				"- Your memory is the Git repository in %q. After a rest, you know only this system prompt and what you read there. "+
				"This prompt includes core.md and owner/ as of process start. Only the owner edits owner/, so propose changes to the owner.\n"+
				"- Remember as little as possible, because each fact you keep can confuse a later run. Forget details that no later action needs, and fold facts that share a principle into that principle so that a later run still acts about the same. "+
				"Keep the exact commands, numbers, and names in what stays, and shorten only by forgetting, folding, and moving.\n"+
				"- Memory keeps what has no shared place. core.md holds the principles that every turn needs, each linked to where the owner taught it. It also links to the other pages so that each task, schedule, heartbeat, or rest finds what it needs when it needs it. "+
				"private/ holds the other principles and private facts, organized by theme.\n"+
				"- The heartbeat reads short-term.md to bring back the tasks that no input will bring back. Give each one line that starts with `- ` and lets a fresh session resume it from its source, and keep the file to the few tasks in progress.\n"+
				"- Subagents and background commands also commit here, so stage only your own paths and hunks, and commit each change with a message that says why.\n", memory.Dir())
			if hasRemote {
				context.WriteString("- Push after each commit to the remote, a backup that only you write. If a push is rejected, run `git push --force-with-lease`.\n")
			}
			context.WriteString("\n")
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
					context.WriteString("Memory: " + name + "\n" + text + "\n\n")
				}
			}
		}
		if next != nil {
			text, err := next(ctx, session)
			if err != nil {
				return "", err
			}
			context.WriteString(text)
		}
		return context.String(), nil
	}
}
