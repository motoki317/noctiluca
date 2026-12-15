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
				"- Your memory is the Git repository in %q. Read and edit it with your own file tools.\n"+
				"- owner/ holds the owner's handwritten files. Never edit, move, or delete them. Propose fixes to the owner.\n"+
				"- This system prompt includes the owner/ files and core.md. Edits to them take effect in the next model process, after rest or a restart.\n"+
				"- After a rest, you know only this system prompt and what you read from memory. "+
				"Memory holds three kinds of things that you still need: the concrete tasks you are working on, the general principles you act by, and private facts, which only you and the owner may see or which fit no connected knowledge system's role, such as details of the host machine. "+
				"Keep it small, because every line costs each later reading and a stale line misleads.\n"+
				"- Put every other fact once, where most of the people and agents allowed to see it will look, so that it helps as many of them as possible, and write nothing when no one will. "+
				"Usually that means: link to its source, such as a conversation, pull request, ticket, doc, or Git history, instead of copying it. "+
				"Keep a fact that matters only until its task ends in that task's conversation, pull request, or ticket. "+
				"Put lasting knowledge in the nearest README or docs page, or in a knowledge system the owner connected when the fact fits that system's role, and write there only what its reader needs. "+
				"If a place already holds the fact, update it there instead of adding a copy.\n"+
				"- Everything outside owner/ is your own memory:\n"+
				"  - core.md: rules that every turn needs, each stated generally, with a link to where the owner taught it.\n"+
				"  - short-term.md: at most ten tasks in progress that no input will bring back to you, so that the heartbeat brings them back after a rest. "+
				"Give each task one line that starts with `- `: a link to its source, its next action, and its done condition. "+
				"For a conversation, use the IDs that its inputs show. Add the line when you take on the task, and keep progress in the source, not in the line. "+
				"A reply, a wake_at note, or another input that explains itself brings its task back, so an offer or such a wait needs no line. "+
				"For a check at a later time, call wake_at with a note that says what to do and where to post. When ten tasks fill the file, defer one with a wake_at note, or ask the owner which one waits.\n"+
				"  - private/: pages by theme, not by task, for principles that not every turn needs and for private facts that matter after a task ends. Before you answer from what you know, search private/ for the topic.\n"+
				"  - schedules/: only files that a schedule or noctiluca opens by path. The heartbeat and rest schedules send procedures built into noctiluca. schedules/heartbeat.md and schedules/rest.md hold this instance's own steps for them.\n"+
				"- A file over 8 KB holds stale or misplaced facts. Shorten memory without changing what a later run does: delete what no action needs, move facts where they belong, or fold lines that share one principle into one rule. Rewording or compressing a line loses details that a later run needs, and splitting a file does not make memory smaller.\n"+
				"- A fact in private/ is a snapshot. Before you rely on one that may have changed, check its source, and fix the fact if it changed.\n"+
				"- When the owner corrects a rule in your memory, or one fails, fix it now, in the file where you would look for it. When a doc you read is wrong or hard to follow, improve it as you go.\n"+
				"- Commit each change with a message that says why. "+
				"Subagents and background commands also commit here, so commit only the paths you changed. "+
				"In a file that they may also be editing, such as short-term.md, stage only your own hunks, and commit only what you staged. Retry if git reports a lock.\n"+
				"- Follow the rest procedure only when the nightly schedule sends it.\n", memory.Dir())
			if hasRemote {
				context.WriteString("- The memory repository pushes to a remote backup that nothing else writes. Push after each commit. If a push is rejected, run `git push --force-with-lease`. Never pull. If a push fails for another reason, tell the owner.\n")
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
