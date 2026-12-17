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
				"- Your memory is the Git repository in %q. After a rest, you know only this system prompt and what you read there. This prompt includes core.md and owner/ as of process start. Only the owner edits owner/, so propose changes to the owner.\n"+
				"- Remember as little as possible, because each fact you keep can confuse a later run. Keep each fact in the external store whose role fits, as the owner's intents say, and read it there when you need it. Use private/ for what only the owner and you are allowed to see. Memory itself holds only what no other store can.\n"+
				"- Keep core.md to the principles and ways of working that you have learned, abstracted from the cases that taught them, plus pointers to which store to check first and each platform's role. Keep each item to at most 40 words, counting a URL as one word.\n"+
				"- Keep short-term.md to one line of at most 30 words, starting with `- `, for each task whose next step is yours now, with only what a fresh session needs to resume it from its source.\n"+
				"- Forget details that no later action needs, and fold facts that share a principle into that principle so that a later run still acts about the same. Keep exact commands, numbers, and names in what stays, and shorten only by forgetting, folding, and moving.\n"+
				"- Own each task that you take on until it ends, and hand it to someone only when they take it. Make each other task safe to forget: its source says what remains and who acts next, and a notification, a watch, or a wake_at brings it back when you must act, such as a watch for a change that sends you no notification, or a wake_at to remind someone who may forget.\n"+
				"- Upkeep keeps your open tasks and memory accurate: each heartbeat takes a light pass over them, and each nightly rest takes a deep one. Store steps that you add for the heartbeat, the rest, or a scheduled task in memory, and link them from core.md. Each added step must say where it fits in its procedure, or, when the owner asks to change the procedure, quote the sentence that it replaces.\n"+
				"- Subagents and background commands also commit here, so stage only your own paths and hunks. Commit each change with a message that says why and links its source, such as the conversation where the owner taught it.\n", memory.Dir())
			if hasRemote {
				context.WriteString("- Push after each commit to the remote, a backup that only you write. If the remote rejects a push, run `git push --force-with-lease`.\n")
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
