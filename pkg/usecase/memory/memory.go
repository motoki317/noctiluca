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
				"- Your memory is the Git repository in %q. After a rest, you know only this system prompt and what you read there.\n"+
				"- This prompt includes core.md and the owner's files in owner/ as they were when this process started. Only the owner edits owner/, so propose changes to the owner.\n"+
				"- Keep in memory only what later runs need and no shared place should hold: tasks in progress, the principles you act by, and private facts. "+
				"Put any other fact once, where the people allowed to see it will look, or nowhere if no one will: its source, the task's conversation, pull request, or ticket, the nearest docs, or a connected knowledge system whose role fits.\n"+
				"- core.md holds the principles that every turn needs, each linked to where the owner taught it.\n"+
				"- short-term.md holds at most ten tasks that no input will bring back, so that the heartbeat brings them back. "+
				"Each gets one line that starts with `- `: a link to its source (for a conversation, the IDs that its inputs show), its next action, and its done condition. "+
				"Add the line when you take on the task, and keep progress in the source. A task that waits on a reply or a wake_at note comes back with that input and needs no line. "+
				"When ten tasks fill the file, defer one with wake_at or ask the owner which one waits.\n"+
				"- private/ holds pages by theme for other principles and private facts. Search it before you answer from what you know. Before you rely on a fact there that may have changed, check its source.\n"+
				"- schedules/ holds only files that a schedule or noctiluca opens by path, such as schedules/heartbeat.md and schedules/rest.md, which add this instance's own steps to the built-in procedures.\n"+
				"- Forget whole facts that no later action needs, such as ones too fine or too minor to change what a run does. "+
				"Fold facts that share a principle into that principle, so that a later run still acts about the same. "+
				"In each fact that stays, keep the exact commands, numbers, and names that a run acts on. "+
				"Shorten memory only by forgetting, folding, and moving facts to where they belong. A file over 8 KB is due for this.\n"+
				"- When a rule or doc that you rely on fails, misleads, or is corrected by the owner, fix it now where you would look for it.\n"+
				"- Commit each change with a message that says why. Subagents and background commands also commit here, so stage only your own paths and hunks, and retry if git reports a lock.\n", memory.Dir())
			if hasRemote {
				context.WriteString("- The memory repository pushes to a remote backup that nothing else writes. Push after each commit. If a push is rejected, run `git push --force-with-lease`. Never pull. Tell the owner about any other push failure.\n")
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
