---
layout: home
hero:
  name: noctiluca
  tagline: A lightweight wrapper that lets your coding agent live in your chat and learn by itself.
  image:
    light: /logo.svg
    dark: /logo-dark.svg
    alt: noctiluca logo
  actions:
    - theme: brand
      text: Quickstart
      link: /quickstart
    - theme: alt
      text: Design
      link: /design
    - theme: alt
      text: GitHub
      link: https://github.com/motoki317/noctiluca
---

noctiluca is not a heavy harness but a lightweight wrapper around your coding agent: Claude Code, [FreeHand](https://github.com/microsoft/FreeHand), or [agy](https://antigravity.google/docs/getting-started) (Antigravity CLI), on your own subscription. It adds only a lightweight self-learning memory feature and provides adapters to your favorite chat tools, such as Slack, Discord, and [traQ](https://github.com/traPtitech/traQ), so you can talk to the agent from there.

- **[Trust the model.](design.md#trust)** The model decides what to run from your instructions. noctiluca has no approval prompts or judgment settings, and it restricts only who can talk to the agent.
- **[One agent, one session.](design.md#one-agent-one-session)** Every conversation, schedule, and background result goes to one session, so the agent knows everything it has received and posted. The agent delegates work to subagents and background commands so that it can keep answering.
- **[Remember little, find it when needed.](design.md#memory-remember-little-find-it-when-needed)** The agent keeps a few principles and the tasks in progress, and looks up the rest in your pull requests, tickets, and docs. Each night it turns your corrections into rules.

noctiluca uses the [MIT License](https://github.com/motoki317/noctiluca/blob/main/LICENSE). [THIRD_PARTY_NOTICES.md](https://github.com/motoki317/noctiluca/blob/main/THIRD_PARTY_NOTICES.md) credits the projects and papers behind it.
