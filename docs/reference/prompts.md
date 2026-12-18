---
pageClass: prompt-reference
---

# Prompt reference

noctiluca embeds these template files in its executable, and Go fills in the double-brace fields at runtime. Your messages, memory files and the model CLI's own instructions are not part of this site.

## Session instructions

noctiluca assembles these sections in order when a session opens or resumes:

1. [Posting rule](#posting).
2. [Memory template](#memory). Its `Notes` field contains the [session notes](#session), then one [messaging section](#messaging) per configured entry in order. Each section takes the notes for [Slack](#slack), [Discord](#discord) or [traQ](#traq). The owner DM line appears only if the adapter resolves the channel.
3. The rest of the memory template contains the memory rules, the push instruction if a Git remote exists, then the nonempty files in `owner/` and `core.md` (see [From a message to a reply](../overview.md#from-a-message-to-a-reply)).
4. The [model adapter](#model-adapters) adds its own instructions.

The session instructions list built-in [tool names](tools.md), not their descriptions or input schemas.

<!-- prompts: posting memory session messaging slack discord traq -->

## Model adapters

Claude Code appends the session instructions to its system prompt. agy also appends its harness notes. FreeHand puts the instructions and its harness notes before the first batch of inputs. On resume, FreeHand sends them only if their hash changed, preceded by `freehand-replace.md`.

<!-- prompts: agy freehand freehand-replace -->

## Subagents

Claude Code appends `claude.md` to the subagent's system prompt. In `claude -p`, a [background subagent that outlasts its parent](https://code.claude.com/docs/en/sub-agents#let-subagents-spawn-their-own-subagents) reports to the main session. agy makes `worker.md` available as the `worker` subagent. The task itself comes from the caller.

<!-- prompts: claude worker -->

## Input order

Each input starts with any applicable prefixes in this order: [FreeHand mid-turn notice](#freehand-queued), [task reminder](#task-reminder), [context notice](#context), then [previous delivery error](#retry). noctiluca then appends the parts for the input type:

| Input | Parts in reading order |
|---|---|
| Owner DM or channel post | [Chat header](#chat) with the [Slack](#slack-location), [Discord](#discord-location) or [traQ](#traq-location) location, then message text and any [attachment references](#attachments). |
| Reaction or Slack button click | Same header, then the reaction on [Slack](#slack-reaction), [Discord](#discord-reaction) or [traQ](#traq-reaction), or a [Slack click](#slack-click). |
| Heartbeat or rest | [Scheduled task header](#task), [heartbeat](#heartbeat) or [rest](#rest) procedure, then [memory inventory](#inventory) and open tasks. |
| Cron | [Scheduled task header](#task), then the configured prompt. If it differs from `model.workdir`, the task's working directory appears as a hint. |
| Webhook | [Event header](#event), then the request body. |
| `watch` | [Result](#watch) with a [cut notice](#watch-cut) before the output if needed. |
| `wake_at` | The caller's note as written, without a task header. |
| Interrupted turn | [Reason](#interrupted), then [continuation instructions](#continuation). |

FreeHand separates inputs in a batch with `---`. The mid-turn notice applies to chat messages sent during the previous turn unless the header already places the message before a later reply.

<!-- prompts: freehand-queued task-reminder context retry chat slack-location discord-location traq-location slack-reaction discord-reaction traq-reaction slack-click attachments task event watch watch-cut interrupted continuation -->

## Procedures

The scheduler stores the text of `procedure.md` in the queue. At delivery, noctiluca replaces it with the procedure, the sizes and last read dates of memory files outside `owner/`, and the [task list](../overview.md#compaction) instead of a separate reminder. The procedures ask the agent to read `core.md` again.

<!-- prompts: procedure heartbeat rest inventory -->

## Tool instructions

A compaction request sends `compact.md` to the CLI. The following templates supply status messages and guidance in tool results and errors.

<!-- prompts: compact compact-result rest-result tool-search watch-credentials slack-lookup slack-mention slack-confirm slack-limit slack-upload slack-edit traq-message -->

## External MCP tools

On servers that support input requests, noctiluca adds the [retry field description](#mcp-retry) to `_mcp_retry` when the schema permits it and the name is free. A form request returns [instructions](#mcp-form) with the server's questions and request state. If the transport fails without a result, the agent receives a [warning](#mcp-no-result).

<!-- prompts: mcp-retry mcp-form mcp-no-result mcp-busy mcp-unsupported mcp-form-unavailable mcp-form-encoding -->
