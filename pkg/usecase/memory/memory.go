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
				"- core.md is your long-term memory: general principles and ways of working that you have learned, abstracted from the cases that taught them, plus a few pointers to which external store to check first and each platform's role. "+
				"Other concrete facts, examples, and source links stay out of it. "+
				"The heartbeat, the rest, and each scheduled task find the steps that you add for them through links in core.md. "+
				"Each step for the heartbeat or the rest says where it fits in that procedure, or, when the owner asks to change the procedure, quotes the sentence that it replaces. "+
				"short-term.md is your short-term memory: one line per task that nothing else would bring back to you, starting with `- `, with only the concrete details that a fresh session needs to resume the task from its source.\n"+
				"- Upkeep keeps your work moving and your memory easy to follow so that you can keep working without dropping anything. Each heartbeat takes a light pass, and each nightly rest takes a deep one. Hold each task that you take on until it ends, but work to let it leave your own memory safely: keep its state in its source or an external store, and let a notification, a watch, or wake_at bring it back, so that short-term.md holds only what nothing else would, about four tasks. Hand a task to someone only when they take it. When a task ends, stop and remove everything you started for it, wherever it runs. Keep core.md and short-term.md to short principles and pointers, fix what you notice in memory that is stale, misplaced, or hard to follow, and turn teachings into principles.\n"+
				"- Remember as little as possible, because each fact you keep can confuse a later run. Keep each fact in the external store whose role fits, as the owner's intents say, and read it there when you need it. "+
				"private/ is that store for what only the owner and you are allowed to see. Organize what you keep with pointers to these stores, in whichever part of memory fits. "+
				"Forget details that no later action needs, and fold facts that share a principle into that principle so that a later run still acts about the same. "+
				"Keep the exact commands, numbers, and names in what stays, and shorten only by forgetting, folding, and moving.\n"+
				"- Subagents and background commands also commit here, so stage only your own paths and hunks, and commit each change with a message that says why and links its source, such as the conversation where the owner taught it.\n", memory.Dir())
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
