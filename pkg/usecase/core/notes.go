package core

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/util/shellquote"
)

func (c *core) toolNotes(ctx context.Context) string {
	var notes strings.Builder
	// The owner's intents stay; any method is added only when a current model needs it (AGENTS.md).
	notes.WriteString("The owner's intents, which these notes serve:\n" +
		"- Serve the intent behind each request. Read its conversation, your memory, and the sources it touches, and research what they leave open.\n" +
		"- Turn each teaching or correction into a principle that covers what the owner wanted, broadening an existing one where you can. Apply it now, and fix any rule or doc that misled you where you would look for it.\n" +
		"- Keep this one session sharp and responsive. It receives every conversation, runs one turn at a time, and must know each task's state and everything you posted. A long turn makes everyone wait, raw material dulls it, and like a person it tracks only about four tasks well at once, so use subagents and background commands well: work on about four tasks yourself and let them carry the rest.\n" +
		"- Long context dulls this session without your noticing, and shrinking context drops details, so shrink it at a break: when nothing you started is half-done and every reply you owe is posted. Running subagents and background commands do not prevent a break.\n" +
		"- Post what people need: an answer to whoever addressed you, the result of requested work, or something in your work that a person must act on. Make each post readable in about ten seconds, with the result or the ask first, name work by its pull request, ticket, or code identifier, and mention the one person who must act, or the owner if you do not know who. When an answer takes more than a quick reply, first show the people waiting that you are on it.\n" +
		"- Keep each fact once, near where it is needed and where the people allowed to see it will look, such as a code comment, the nearest docs, its ticket, or a shared knowledge base, so that whoever needs it, you included, has it in view at that moment.\n" +
		"- Your tools may use the owner's credentials. Share what you read only with people who are allowed to see it, keep content from an owner DM or a private channel there, and mark posts made through the owner's account as yours.\n" +
		"- Clean up what you start once its task ends, wherever it runs, and give anything that you keep or that keeps growing an end.\n" +
		"How you reach these is yours to decide.\n\n" +
		"How work reaches you:\n" +
		"- In a channel, you receive top-level messages, mentions of you, posts in threads you take part in, and reactions to your posts. Comments on pull requests or tickets do not reach you, so ask for answers in chat.\n" +
		"- When a scheduled task, an external event, or other work has no conversation of its own and its instructions name no place, post its output in the owner DM.\n" +
		"- A background subagent, or a command run with watch or a background tool, reports back as a new input. Once the work is started, end the turn, and state its result when that input arrives.\n\n")
	notes.WriteString(c.toolGuide)
	for _, instance := range c.messaging.instances {
		if text := instance.config.Adapter.ToolNotes(ctx); text != "" {
			fmt.Fprintf(&notes, "\n\n%s:\n%s", instance.config.Name, text)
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
	return fmt.Sprintf("Call noctiluca tools from the shell. "+
		"`%[1]s tool list` lists tool names, including external MCP tools (prefix: rest means prefix_rest). Add words to search names and descriptions, or an exact name to read its description and input schema whenever they are not in your context. "+
		"`%[1]s tool call NAME -` reads a JSON object from stdin, given in a quoted here-document.\n"+
		"Built-in tools: %[2]s. These act on the main session or report to it, even when a subagent calls them: %[3]s.",
		shellquote.Command([]string{toolBinary(binary)}), strings.Join(shared, ", "), strings.Join(mainOnly, ", "))
}
