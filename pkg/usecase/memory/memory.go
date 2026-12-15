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
		if memory != nil {
			hasRemote, err := memory.HasRemote(ctx)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&context, "Memory notes:\n"+
				"- Your memory is the Git repository in %q. After a rest, you know only this system prompt and what you read there. "+
				"This prompt includes core.md and owner/ as of process start. Only the owner edits owner/, so propose changes to the owner.\n"+
				"- Keep in memory only what later runs need and no shared place should hold: principles that every turn needs in core.md, each linked to where the owner taught it, other principles and private facts in pages by theme under private/, and tasks in short-term.md. "+
				"Put any other fact once, where the people allowed to see it will look: its source, the task's conversation, pull request, or ticket, the nearest docs, or a connected knowledge system whose role fits. "+
				"schedules/ holds only files that a schedule or noctiluca opens by path, such as schedules/heartbeat.md and schedules/rest.md.\n"+
				"- Search private/ before you answer from what you know, and check the source of a fact that may have changed.\n"+
				"- When you take on a task that no input will bring back, add a line that starts with `- ` to short-term.md, so that the heartbeat brings it back: a link to its source (for a conversation, the IDs that its inputs show), its next action, and its done condition. "+
				"Keep progress in the source. The file holds at most ten tasks, so when it is full, defer one with wake_at or ask the owner which one waits.\n"+
				"- Forget whole facts that no later action needs. Fold facts that share a principle into that principle, so that a later run still acts about the same. "+
				"In each fact that stays, keep the exact commands, numbers, and names that a run acts on. Shorten memory only by forgetting, folding, and moving facts.\n"+
				"- When a rule or doc that you rely on fails, misleads, or is corrected by the owner, fix it now where you would look for it.\n"+
				"- Commit each change with a message that says why. Stage only your own paths and hunks, because subagents and background commands also commit here.\n", memory.Dir())
			if hasRemote {
				context.WriteString("- Push after each commit to the remote, a backup that nothing else writes. If a push is rejected, run `git push --force-with-lease`. Never pull. Tell the owner about any other push failure.\n")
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
		if notes != "" {
			context.WriteString("Session and messaging notes:\n" + notes + "\n\n")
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
