---
pageClass: prompt-reference
---

# Prompt reference

This is every text that noctiluca gives the model, grouped by when the model reads it. The [design](../design.md#trust) explains what the texts leave out. noctiluca fills in the double-brace fields at runtime.

## Session instructions

The model reads these once per session, in this order:

1. The [session notes](#session): the principles, and how to call tools.
2. For each `messaging` entry, a [messaging section](#messaging) with the notes for [Slack](#slack), [Discord](#discord), or [traQ](#traq).
3. The [memory rules](#memory), followed by the files in `owner/` and `core.md`.
4. The notes of the [model adapter](#model-adapters), if any.

<!-- prompts: session/session session/messaging session/slack session/discord session/traq session/memory -->

## Model adapters

| Text | Reader |
|---|---|
| [agy](#agy), [codex](#codex), [freehand](#freehand), [opencode](#opencode), [pi](#pi) | The main session on that CLI, with the session instructions. |
| [freehand-replace](#freehand-replace) | A resumed FreeHand session, if the instructions changed. |
| [compact](#compact) | Claude Code or agy, when it compacts the session. |
| [claude](#claude) | Each Claude Code subagent. |
| [worker](#worker) | The `worker` subagent of agy. |

<!-- prompts: models/agy models/codex models/freehand models/opencode models/pi models/freehand-replace models/compact models/claude models/worker -->

## Inputs

Each input consists of these parts:

| Input | Parts in reading order |
|---|---|
| Message | [Chat header](#chat) with the [Slack](#slack-location), [Discord](#discord-location), or [traQ](#traq-location) location, the [reply excerpt](#discord-reply) if Discord supplied the original message, the text, and any [attachments](#attachments). |
| Reaction or button click | [Chat header](#chat), then the reaction on [Slack](#slack-reaction), [Discord](#discord-reaction), or [traQ](#traq-reaction), or the [Slack click](#slack-click). |
| Heartbeat, rest, or alarm | [Schedule header](#schedule), then the [heartbeat](#heartbeat), the [rest](#rest), or the alarm's prompt. |
| Webhook | [Event header](#event), then the request body. |
| Watch | [Result](#watch), with a [notice](#watch-cut) if the output is cut. |
| Codex background command or subagent | [Completion](#codex-background) with the command output or a notice that the subagent finished. |
| Interrupted or failed work | [Reason](#interrupted), then the [continuation](#continuation). |

If they apply, the [FreeHand mid-turn notice](#freehand-queued), the [context notice](#context), and the [delivery error](#retry) come first.

<!-- prompts: inputs/freehand-queued inputs/context inputs/retry inputs/chat inputs/slack-location inputs/discord-location inputs/discord-reply inputs/discord-sticker inputs/discord-poll inputs/traq-location inputs/slack-reaction inputs/discord-reaction inputs/traq-reaction inputs/slack-click inputs/attachments inputs/schedule inputs/event inputs/watch inputs/watch-cut inputs/codex-background inputs/interrupted inputs/continuation -->

## Procedures

The model reads these in the heartbeat and rest inputs.

<!-- prompts: procedures/heartbeat procedures/rest -->

## Tool results

The model reads these in the results and errors of [tools](tools.md).

<!-- prompts: results/compact-result results/rest-result results/tool-search results/watch-credentials results/slack-lookup results/slack-mention results/slack-confirm results/slack-limit results/slack-upload results/slack-edit results/discord-mention results/discord-partial results/traq-message results/traq-mention -->

### External MCP tools

These handle MCP servers that are [not connected yet](#mcp-connecting), servers that ask the user a question during a tool call ([form](#mcp-form)), calls that end [without a result](#mcp-no-result), calls that [never reach the server](#mcp-unreachable), and results with [content that noctiluca leaves out](#mcp-omitted).

<!-- prompts: results/mcp-connecting results/mcp-retry results/mcp-form results/mcp-no-result results/mcp-unreachable results/mcp-omitted results/mcp-busy results/mcp-unsupported results/mcp-form-unavailable results/mcp-form-encoding -->
