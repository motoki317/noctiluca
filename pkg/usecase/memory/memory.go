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
				"- Read and edit memory in %q with your own file tools.\n"+
				"- owner/ holds the owner's handwritten files. Never edit, move, or delete them. Propose fixes to the owner.\n"+
				"- This system prompt includes the owner/ files and core.md. Edits to them take effect in the next model process, after rest or a restart.\n"+
				"- Everything outside owner/ is your own memory:\n"+
				"  - core.md: rules that every turn needs, each stated generally, with a link to where the owner taught it.\n"+
				"  - short-term.md: at most ten tasks that you are working on and that no input will bring back to you. "+
				"Give each task one line that starts with `- `: a link to its source, its next action, and its done condition. "+
				"For a conversation, use the IDs that its inputs show. "+
				"When you take on such a task, add it at once. When ten tasks fill the file, defer one with a wake_at note, or ask the owner which one waits. "+
				"Put progress in the source, not in the line. "+
				"Delete an entry when its done condition holds. "+
				"Add no entry for an offer, or for a wait that an input ends and explains, such as a reply in a direct message, a reply in a thread that you posted in, or a wake_at note. "+
				"For a check at a later time, call wake_at with a note that says what to do and where to post.\n"+
				"  - private/: pages by theme for the facts that step 5 of the rule below places there. Write no page for a single task. Before you answer from what you know, search private/ for the topic.\n"+
				"  - schedules/: only files that a schedule or noctiluca opens by path. The heartbeat and rest schedules send procedures built into noctiluca. schedules/heartbeat.md and schedules/rest.md hold this instance's own steps for them.\n"+
				"- Put each fact in the first place that fits, or write nothing:\n"+
				"  1. Its source holds it, such as a conversation, a pull request, a ticket, a doc, or Git history: copy nothing, and link to the source from the entry, page, or rule that needs it.\n"+
				"  2. It matters only until a task ends: the task's conversation, pull request, ticket, or plan file.\n"+
				"  3. The people you work with can use it and are allowed to see it, such as how their systems work, procedures, and decisions: where they will see it when they do or change that work. "+
				"That is the nearest README or docs page of the repository it concerns, referenced from the repository's agent instructions when agents must follow it, or else a knowledge system the owner connected.\n"+
				"  4. Every turn needs it as a rule: core.md.\n"+
				"  5. It matters after its task ends, and only you or the owner need it or are allowed to see it: a page under private/.\n"+
				"- Before you write a fact, find where it already lives, and update that place instead of adding a copy. "+
				"When you move a fact, read the destination in full and delete what the fact replaces there.\n"+
				"- In a team place, write only what its reader needs, and move a section to a docs page when the README grows too long. "+
				"When a doc you read is wrong or hard to follow, improve it as you go (the boy scout rule).\n"+
				"- Keep your memory as small as you can, so that it stays easy to read and follow. "+
				"A file over 8 KB holds stale or misplaced facts. Delete them or move them by the rule above. Never reword them to fit. "+
				"Write one idea per sentence.\n"+
				"- When the owner corrects or extends a rule or procedure in your own memory, or one fails when you follow it, fix it now, in the file where you would look for it.\n"+
				"- A fact in private memory is a snapshot. Before you quote one that may have changed, check its source. If the fact changed, fix it.\n"+
				"- Commit each change with a message that says why.\n"+
				"- Subagents and background commands also commit here. Commit only the paths you changed. "+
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
