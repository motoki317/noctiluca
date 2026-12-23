# Design

Your coding agent, such as Claude Code, is already the harness. noctiluca adds only what it lacks: a way to talk in your chat tools, and a small memory that learns. Three principles keep it that small.

## Trust the model {#trust}

Strong models can decide from your instructions whether to run an action. Building those judgments into the harness creates endless settings, so noctiluca leaves them to the model.

- **No approval prompts and no isolation.** Every turn can run shell commands and read noctiluca's config and tokens. noctiluca restricts only who can start a turn, configured with `trust` and `require_mention` on your [platform's page](platforms/).
- **No wall between conversations.** The model decides what to share. The [built-in prompts](reference/prompts.md) tell it to share what it reads only with people allowed to see it, and to keep DM and private-channel content inside that conversation.
- **Prompts state intents.** They explain why, and only what the model cannot infer, so that the model serves the goal and does not mistake a means for the end.

## One agent, one session

Every conversation, schedule, and background result goes to [one session](overview.md), so the agent knows what it has received and posted.

One long turn would block every conversation, so the model delegates long work to subagents and background commands. For work that must continue later, it sets an [alarm or a watch](overview.md#what-brings-work-back) that holds the state and the next step. That work survives a restart, a rest, or a compaction. Until that alarm or watch fires, noctiluca does not repeat a list of open work, because an agent learns to ignore a list that repeats.

## Memory: leave no knowledge that only the agent has {#memory}

The agent writes what it learns where the people who need it will look: a code comment, the nearest docs, a ticket, or a shared knowledge base. Its own [memory](memory.md) holds only what fits nowhere else, because only the agent reads it.

The agent keeps each fact once, in one place, and deletes what nobody needs. It tidies the facts that a task touches as part of that task, and the [heartbeat and the nightly rest](schedules.md) tidy the rest. It asks you before it changes a page that someone else maintains.
