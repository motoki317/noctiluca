# Design

Your coding agent, such as Claude Code, is already the harness. noctiluca adds only a lightweight self-learning memory and adapters to your chat tools, and the three principles below keep it that small.

## Trust the model {#trust}

Strong models such as Claude Opus 5.5 can now decide from their owner's instructions whether to run an action. Building those judgments into the harness, as OpenClaw did, creates endless settings. noctiluca leaves judgment to the model, and adds few features of its own: only those that serve the design on this page.

- noctiluca's built-in prompts state the intent behind each instruction, so that the model serves the goal and does not mistake a means for the end. Beyond that, they state only what the model cannot infer.
- noctiluca has no approval prompts and does not isolate the model. Every turn can run shell commands that access noctiluca's config and tokens, so noctiluca restricts only who can start a turn with [`trust`](platforms/#trust) and [`require_mention`](platforms/#require-mention).
- noctiluca puts no wall between conversations. The model decides what to share: the built-in prompts tell it to share what it reads only with people allowed to see it, and to keep content from a DM or a private channel there.

## One agent, one session

noctiluca sends every conversation, scheduled task, and background result to [one session](overview.md) so the agent knows what it has received and posted. A waiting turn blocks every conversation.

The model delegates work to subagents and background commands as it sees fit, so that the session stays responsive and its context does not overflow. For example, it can hand off research that narrows down open-ended work.

To continue the same work across a restart, rest or compaction, noctiluca keeps open tasks in SQLite. Each task links to the conversation that holds the details. A task stays on the list even while the agent waits for someone else. [Reminders](overview.md#compaction) bring the list back into context.

## Memory: remember little, find it when needed

The agent keeps each fact once, in the store where its readers look, such as a pull request, a ticket, or a shared doc. Its own [memory](memory.md) holds only what fits no other store, because nobody else reads it and facts kept there can confuse later runs.

The task and the reply come first. As part of a task, the agent moves, merges, or deletes any misplaced, duplicated, or unneeded fact it touches, between memory and a store or between stores. It asks you before changing a page someone else maintains. The [heartbeat and the nightly rest](schedules.md) tidy facts the same way.

`core.md` holds the principles and ways of working the agent has learned, pointers to which store to check first, and each store's role, unless [you set the roles in `owner/`](memory.md#tell-the-agent-who-it-is-and-who-you-are).
