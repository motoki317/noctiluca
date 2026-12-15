# Design

## How a message becomes a reply

1. A messaging adapter receives a chat event from Slack, Discord, or traQ.
2. The core checks whether the sender can start a turn ([Trust](#trust)) and stores the event in the SQLite inbox. Where the platform expects an acknowledgement, the adapter sends it only after the core stores the row.
3. The reconciler feeds inbox rows, in arrival order, to the single model session, which the model adapter runs via the `claude`, `freehand`, or `agy` CLI.
4. The model processes the input (a turn) using the model CLI’s tools and [noctiluca tool](reference/cli.md#tool).
5. The model replies by calling a messaging adapter's send tool.

Scheduled tasks, delayed notes from `wake_at`, background command results from `watch`, and local HTTP [events](events.md) enter the same inbox as rows.

## Decisions

- **One agent per instance.** Run multiple agents as separate instances that talk to each other in chat.
- **One session for everything.** One model session sees every conversation and task.
- **A turn never waits.** Because turns run one at a time, waiting blocks every conversation. Long work runs via `watch` or a background subagent (with Claude Code or agy), and the model gets its result when the work finishes. With agy, the turn stays open while a subagent works, and new inputs join that turn.
- **Only tools post.** noctiluca never posts the model's final text. The model posts through a send tool, so a turn with nothing to say stays silent.
- **Subagents draft, and the main session posts.** The main session receives each subagent's result and decides which content goes to which conversation. Subagents and `watch` commands inherit the session’s access to the loopback tool hub. Instructions limit delegated runs to read tools. The hub does not enforce that limit.
- **No resend once a turn starts.** Re-sending an input can post duplicate chat messages. noctiluca retries pre-start failures up to three times before notifying you, and notifies you directly on post-start turn failures. Only a crash before noctiluca records the start can repeat an input.
- **The model CLI does the agent's work.** noctiluca drives Claude Code, FreeHand, or agy (Antigravity CLI) on your subscription. Each CLI supplies a shell. Claude Code and agy also supply subagents and on-demand context compaction.
- **Prompts carry intents and mechanisms.** The system prompt and the built-in heartbeat and rest procedures state the owner's intents and the facts about noctiluca that a model cannot infer. They trust the model to choose its own methods, and you can add custom steps in `schedules/`.
- **Memory is Markdown in Git.** The model edits and commits memory with the CLI's tools, so noctiluca needs no memory API and Git tracks every diff and revert.
- **Memory holds tasks, principles, and private facts.** `core.md` holds the rules that every turn needs and loads into every system prompt. `short-term.md` lists at most ten tasks in progress that no input will bring back to the agent. Pages under `private/` hold the other principles and the private facts: facts that only the agent and the owner may see, or that fit no connected knowledge system's role, such as details of the host machine. The model reads them on demand. The model puts any other fact once, where most of the people and agents allowed to see it will look, so that it helps as many of them as possible: it links to the source, keeps the fact with its task's conversation, pull request, or ticket, or puts it in the nearest README or docs page of a repository, or in a connected knowledge system whose role fits. Otherwise the model writes nothing.
- **The agent rests and forgets.** The optional nightly `rest` procedure organizes memory, moving out the facts that others may see and deleting those that are old or unused, distills your corrections into general rules, and restarts with an empty context. Its input lists each memory file's size and the last date on which a model tool call named the file, either by its absolute path or by its relative path alongside the memory directory, so the model can start with unused files.
- **The model chooses when to compact.** With Claude Code or agy, noctiluca includes the context size on each main-session input once it reaches 200k tokens, and the model calls `compact` at a break. With FreeHand, the model prunes its own transcript at a break.

## Trust

- In a DM, every message starts a turn. In a channel the bot joined, top-level messages, mentions of the bot, posts in threads the bot takes part in, and reactions to its posts start a turn. On Slack, the bot takes part in a thread after posting in it or reacting to its parent message. When [`require_mention`](configuration.md#require-mention) is `true`, a top-level message starts a turn only if it mentions the bot.
- Anyone who can reach the bot can trigger these turns unless an optional `trust` allowlist in the config restricts senders.
- Every turn has every tool, including a shell running as noctiluca's Unix user, with no approval prompt from noctiluca.
- An external MCP server on MCP 2026-07-28 or newer can request approval for a tool call. The model asks you in chat, but it can still answer on its own, so this approval does not stop the model from calling the tool.
- Nothing isolates the model from noctiluca's config, tokens, or database. Isolation is out of scope for noctiluca.
