# Design

## Trust the model {#trust}

Larger harnesses such as OpenClaw grew settings and features until they became hard to use. Every judgment a harness builds in becomes one more rule it must maintain, with no end to them. noctiluca instead leaves judgment to the model and its owner's instructions, and adds a feature only when a real workload needs it.

- Prompts state only the owner's intents and the facts about noctiluca that a model cannot infer, so the model chooses its own methods.
- noctiluca has no approval prompts, because the model decides whether an action is safe each time from its owner's instructions.
- Nothing isolates the model: every turn can run every tool, including a shell as noctiluca's Unix user, with access to noctiluca's config, tokens, and database. Instead, noctiluca controls who can start a turn: [`trust`](platforms/#trust) limits senders, and [`require_mention`](platforms/#require-mention) limits which channel posts start one.

## One agent, one session

You talk to one agent, so that agent needs access to everything it received and posted.

- Every conversation, schedule, and background result goes to one model session, one turn at a time. Multiple agents run as separate instances that talk in chat.
- A turn never waits, because a waiting turn blocks every conversation. Long work runs in subagents or background commands and reports back when it finishes.

## Memory: remember little, find it when needed

Every fact kept in [memory](memory.md) can confuse a later run, and the agent misses facts stored away from the work they belong to. To avoid both, the agent:

- remembers as little as possible.
- keeps each fact where the work happens, such as in a pull request or a shared knowledge base.
- links what it keeps from `core.md`, which noctiluca loads into every system prompt, so that each task finds what it needs.

In the optional nightly [rest](schedules.md#rest), the agent turns your corrections into general rules, forgets what is old or unused, and starts a fresh session.
