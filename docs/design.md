# Design

Your coding agent, such as Claude Code, is already the harness. noctiluca adds only a lightweight self-learning memory and adapters to your chat tools, and the three principles below keep it that small.

## Trust the model {#trust}

Strong models such as Claude Opus 5.5 can now decide from their owner's instructions whether to run an action. Building those judgments into the harness, as OpenClaw did, creates endless settings. noctiluca leaves judgment to the model, and adds few features of its own: only those that serve the design on this page.

- noctiluca's built-in prompts state the intent behind each instruction, so that the model serves the goal and does not mistake a means for the end. Beyond that, they state only what the model cannot infer.
- noctiluca has no approval prompts and does not isolate the model. Every turn can run shell commands that access noctiluca's config and tokens, so noctiluca restricts only who can start a turn with [`trust`](platforms/#trust) and [`require_mention`](platforms/#require-mention).
- noctiluca puts no wall between conversations. The model decides what to share: the built-in prompts tell it to share what it reads only with people allowed to see it, and to keep content from a DM or a private channel there.

## One agent, one session

noctiluca sends every conversation, scheduled task, and background result to [one session](overview.md) so the agent knows what it has received and posted. A waiting turn blocks every conversation.

The model delegates work to subagents and background commands as it sees fit, so that the session stays responsive and its context does not overflow. For example, it can hand off research that narrows down open-ended work. The session itself works on about as many tasks as short-term memory holds, and its subagents and background commands carry the rest. noctiluca gives only this intent and leaves how to delegate to the model.

## Memory: remember little, find it when needed

Facts kept in [memory](memory.md) can confuse later runs, so the agent remembers little and organizes what it keeps with pointers. It actively uses external stores, such as pull requests, tickets, and shared docs, each for its own role, and remembers where to look first.

Memory has two parts:

- `core.md` is long-term memory: general principles and ways of working the agent has learned, plus a few pointers to which external store to check first and each platform's role.
- `short-term.md` is short-term memory: only the tasks whose next step is the agent's now, with only the concrete details they need. The agent makes every other task safe to forget: the task's source says what remains and who acts next, and a notification, a `watch`, or a `wake_at` brings it back when the agent must act. A person holds about four things in mind at once ([Cowan 2001](https://doi.org/10.1017/S0140525X01003922)), and a model follows instructions less reliably as they grow in number ([IFScale](https://arxiv.org/abs/2507.11538)). So the agent keeps about four. When more pile up, it finishes tasks or moves their details to the external stores first.
