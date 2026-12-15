# Design

## Trust the model {#trust}

Strong models such as Claude Opus 5.5 can now decide from their owner's instructions whether to run an action. Building those judgments into the harness, as OpenClaw did, adds settings without end. noctiluca leaves judgment to the model and adds a feature only when a real workload needs it.

- Prompts state only the owner's intents and what the model cannot infer.
- noctiluca has no approval prompts and does not isolate the model. Every turn can run a shell that reaches noctiluca's config and tokens, so noctiluca limits only who can start a turn with [`trust`](platforms/#trust) and [`require_mention`](platforms/#require-mention).

## One agent, one session

You talk to one agent, so it must know everything it received and posted. Every conversation, schedule, and background result goes to one session, one turn at a time. A turn never waits, because a waiting turn blocks every conversation. Long work runs in the background and reports back.

## Memory: remember little, find it when needed

Every fact kept in [memory](memory.md) can confuse a later run, so the agent remembers as little as possible. It keeps each fact where the work happens, such as in a pull request, and links what it keeps in memory from `core.md`, which noctiluca loads into every system prompt. In the optional nightly [rest](schedules.md#rest), the agent turns your corrections into rules and forgets what is old.
