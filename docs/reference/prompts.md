---
pageClass: prompt-reference
---

# Prompt reference

The built-in prompts state the principles the agent acts on and only the facts that the model cannot infer. noctiluca embeds them in its executable, and Go fills in the double-brace fields at runtime. Your messages, memory files and the model CLI's own instructions are not part of this site.

Each directory of [`prompts/`](https://github.com/motoki317/noctiluca/tree/main/prompts) holds the text that reaches the model in one way:

| Directory | When the model reads it |
|---|---|
| `session/` | Once per session, in the [session instructions](#session-instructions). |
| `models/` | Once per session or per subagent, from the [model adapter](#model-adapters). |
| `inputs/` | With each [input](#inputs), around the message or event. |
| `procedures/` | In the [heartbeat and rest](#procedures) inputs. |
| `results/` | In [tool results and errors](#tool-results). |
| `tools/` | When it lists or reads a [tool](tools.md). |

## Session instructions

noctiluca assembles these sections in order when a session opens or resumes:

1. The [session notes](#session): the principles, then how to call tools, with the built-in [tool names](tools.md) but not their descriptions or input schemas.
2. One [messaging section](#messaging) per configured entry, in order. Each section holds the notes for [Slack](#slack), [Discord](#discord) or [traQ](#traq). The owner DM line appears only if the adapter resolves the channel.
3. The [memory rules](#memory), with the push instruction if a Git remote exists, then the nonempty files in `owner/` and `core.md` (see [From a message to a reply](../overview.md#from-a-message-to-a-reply)).
4. The [model adapter](#model-adapters) adds its own instructions.

<!-- prompts: session/session session/messaging session/slack session/discord session/traq session/memory -->

## Model adapters

Claude Code appends the session instructions to its system prompt. agy also appends its harness notes. FreeHand puts the instructions and its harness notes before the first batch of inputs. On resume, FreeHand sends them only if their hash changed, preceded by `freehand-replace.md`. A compaction request sends `compact.md` to Claude Code or agy.

Claude Code appends `claude.md` to the subagent's system prompt. In `claude -p`, a [background subagent that outlasts its parent](https://code.claude.com/docs/en/sub-agents#let-subagents-spawn-their-own-subagents) reports to the main session. agy makes `worker.md` available as the `worker` subagent. The task itself comes from the caller.

<!-- prompts: models/agy models/freehand models/freehand-replace models/compact models/claude models/worker -->

## Inputs

Each input starts with any applicable prefixes in this order: [FreeHand mid-turn notice](#freehand-queued), [followup reminder](#followup-reminder), [context notice](#context), then [previous delivery error](#retry). noctiluca then appends the parts for the input type:

| Input | Parts in reading order |
|---|---|
| Owner DM or channel post | [Chat header](#chat) with the [Slack](#slack-location), [Discord](#discord-location) or [traQ](#traq-location) location, then message text and any [attachment references](#attachments). |
| Reaction or Slack button click | Same header, then the reaction on [Slack](#slack-reaction), [Discord](#discord-reaction) or [traQ](#traq-reaction), or a [Slack click](#slack-click). |
| Heartbeat or rest | [Scheduled task header](#task), [heartbeat](#heartbeat) or [rest](#rest) procedure with [followups and memory inventory](#inventory). |
| Cron | [Scheduled task header](#task), then the configured prompt. If it differs from `model.workdir`, the task's working directory appears as a hint. |
| Webhook | [Event header](#event), then the request body. |
| `watch` | [Result](#watch) with a [cut notice](#watch-cut) before the output if needed. |
| `wake_at` | The caller's note as written, without a task header. |
| Interrupted turn | [Reason](#interrupted), then [continuation instructions](#continuation). |

FreeHand separates inputs in a batch with `---`. The mid-turn notice applies to chat messages sent during the previous turn unless the header already places the message before a later reply.

<!-- prompts: inputs/freehand-queued inputs/followup-reminder inputs/context inputs/retry inputs/chat inputs/slack-location inputs/discord-location inputs/traq-location inputs/slack-reaction inputs/discord-reaction inputs/traq-reaction inputs/slack-click inputs/attachments inputs/task inputs/event inputs/watch inputs/watch-cut inputs/interrupted inputs/continuation -->

## Procedures

The scheduler stores the text of `procedure.md` in the queue. At delivery, noctiluca replaces it with the procedure, the sizes and last read dates of memory files outside `owner/`, and the [followups](../overview.md#compaction) instead of a separate reminder. The procedures ask the agent to read `core.md` again.

<!-- prompts: procedures/procedure procedures/heartbeat procedures/rest procedures/inventory -->

## Tool results

These templates supply status messages and guidance in tool results and errors.

<!-- prompts: results/compact-result results/rest-result results/tool-search results/watch-credentials results/slack-lookup results/slack-mention results/slack-confirm results/slack-limit results/slack-upload results/slack-edit results/traq-message -->

### External MCP tools

On servers that support input requests, noctiluca adds the [retry field description](#mcp-retry) to `_mcp_retry` when the schema permits it and the name is free. A form request returns [instructions](#mcp-form) with the server's questions and request state. If the transport fails without a result, the agent receives a [warning](#mcp-no-result).

<!-- prompts: results/mcp-retry results/mcp-form results/mcp-no-result results/mcp-busy results/mcp-unsupported results/mcp-form-unavailable results/mcp-form-encoding -->
