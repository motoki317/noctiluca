# Design

## Trust the model {#trust}

Strong models such as Claude Opus 5.5 can now decide from their owner's instructions whether to run an action. Building those judgments into the harness, as OpenClaw did, creates endless settings. noctiluca leaves judgment to the model and adds a feature only when a real workload needs it.

- Prompts state only the owner's intents and what the model cannot infer.
- noctiluca has no approval prompts and does not isolate the model. Every turn can run shell commands that access noctiluca's config and tokens, so noctiluca restricts only who can start a turn with [`trust`](platforms/#trust) and [`require_mention`](platforms/#require-mention).

## One agent, one session

You talk to one agent, so it must know everything it has received and posted. Every conversation, schedule, and background result goes to one session, one turn at a time. A turn never waits, because a waiting turn blocks every conversation.

The model delegates work to subagents and background commands as it sees fit, so that the session stays responsive and its context does not overflow. For example, it can hand off research that narrows down open-ended work. noctiluca gives only this intent and leaves how to delegate to the model.

## Memory: remember little, find it when needed

Facts kept in [memory](memory.md) can confuse later runs, so the agent remembers little and organizes what it keeps with pointers. It actively uses external stores, such as pull requests, tickets, and shared docs, each for its own role, and remembers where to look first.

Memory has two parts:

- `core.md` is long-term memory: general principles and ways of working the agent has learned, plus a few pointers to which external store to check first and each platform's role. noctiluca loads it into every system prompt.
- `short-term.md` is short-term memory: only the tasks in progress that no notification will bring back, with only the concrete details they need. Like a person, who holds about seven things in mind at once, the agent keeps about seven; when more pile up, it finishes tasks or moves their details to the external stores first, because a longer list loses accuracy and gets forgotten.

In the nightly [rest](schedules.md#rest), the agent turns your corrections into rules and drops outdated details.
