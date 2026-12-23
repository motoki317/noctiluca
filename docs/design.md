# Design

Your coding agent, such as Claude Code, is already the harness. noctiluca adds only a lightweight self-learning memory and adapters to your chat tools, and the three principles below keep it that small.

## Trust the model {#trust}

Strong models such as Claude Opus 5.5 can now decide from their owner's instructions whether to run an action. Building those judgments into the harness, as OpenClaw did, creates endless settings. noctiluca leaves judgment to the model, and adds few features of its own: only those that serve the design on this page.

- noctiluca's built-in prompts state the intent behind each instruction, so that the model serves the goal and does not mistake a means for the end. Beyond that, they state only what the model cannot infer.
- noctiluca has no approval prompts and does not isolate the model. Every turn can run shell commands that access noctiluca's config and tokens, so noctiluca restricts only who can start a turn with `trust` and `require_mention`, which your [platform's page](platforms/) explains.
- noctiluca puts no wall between conversations. The model decides what to share: the built-in prompts tell it to share what it reads only with people allowed to see it, and to keep content from a DM or a private channel there.

## One agent, one session

noctiluca sends every conversation, schedule (heartbeat, rest, and alarms), and background result to [one session](overview.md) so the agent knows what it has received and posted. A waiting turn blocks every conversation.

The model delegates work to subagents and background commands as it sees fit, so that the session stays responsive and its context does not overflow. For example, it can hand off research that narrows down open-ended work.

An [alarm or a watch](overview.md#what-brings-work-back) brings each open task back when the agent must act on it. The text of either links to the request and holds the state and the next step, so the work continues across a restart, rest or compaction. noctiluca sends no reminders before that, because the agent learns to ignore a list that repeats.

## Memory: leave no knowledge that only the agent has {#memory}

The agent writes what it learns where the people who need it will look. Examples are a code comment, the nearest docs, a ticket, or a shared knowledge base. These people are the agent in a later session, you, and the people you work with. Its own [memory](memory.md) holds only what fits no other store, because only the agent reads it.

In each store, the agent keeps each fact that someone needs once, and deletes the rest. It tidies the facts that each task touches as part of that task, after the work and the reply. It asks you before it changes a page that someone else maintains. The [heartbeat and the nightly rest](schedules.md) keep organizing all the facts it wrote. It judges each fact by reading it and by how real work used it, not by its age or size.

`core.md` holds the principles the agent has learned and where to look first. It also holds each store's role, unless [you set the roles in `owner/`](memory.md#tell-the-agent-who-it-is-and-who-you-are).
