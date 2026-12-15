# Design

## A minimal harness that trusts the model

Larger harnesses such as OpenClaw grew settings and features that made them hard to use. noctiluca adds a feature only when a real workload needs it, and leaves the rest to the model CLI (Claude Code, FreeHand, or agy).

- Prompts state only the owner's intents and the facts about noctiluca that a model cannot infer. The model chooses its own methods.
- noctiluca adds no approval prompts, because approvals work against minimalism and the agent's autonomy.
- The core contains no chat platform or model names, so adding a platform or model touches only its adapter. Each platform keeps its own adapter code, because platforms use threads differently.

## One agent, one session

You talk to one agent, and that agent knows everything it received and posted.

- Each instance runs one agent. Several agents run as separate instances that talk in chat.
- Every conversation, schedule, and background result goes to one model session, one turn at a time.
- A turn never waits, because a waiting turn blocks every conversation. Long work runs in subagents or background commands and reports back when it finishes.

## Memory: remember little, find it when needed

Every fact kept in [memory](memory.md) can confuse a later run, so the agent:

- remembers as little as possible.
- keeps each fact where it is needed, such as in its pull request or a shared knowledge base, so that it is in view at that moment.
- links what it keeps from `core.md`, which noctiluca loads into every system prompt, so that each task finds what it needs.

In the optional nightly [rest](schedules.md#rest), the agent turns your corrections into general rules, forgets what is old or unused, and starts a fresh session.

## Trust

Anyone who can reach the bot can start turns unless [`trust`](platforms/#trust) limits senders, and [`require_mention`](platforms/#require-mention) limits which channel posts start them. Every turn can run every tool, including a shell as noctiluca's Unix user, and nothing isolates the model from noctiluca's config, tokens, or database.
