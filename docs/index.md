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

noctiluca is not a heavy harness but a lightweight wrapper around your coding agent: Claude Code, [FreeHand](https://github.com/microsoft/FreeHand), or [agy](https://antigravity.google/docs/getting-started) (Antigravity CLI), on your own subscription. It adds only a lightweight self-learning memory and adapters to your chat tools, such as Slack, Discord, and [traQ](https://github.com/traPtitech/traQ), so that you can talk to the agent there.

- **[Trust the model.](design.md#trust)** The model decides what to run from your instructions. noctiluca has no approval prompts or judgment settings, and it restricts only who can talk to the agent.
- **[One agent, one session.](design.md#one-agent-one-session)** Every conversation, schedule, and background result goes to one session, so the agent knows everything it has received and posted. The agent delegates work to subagents and background commands so that it can keep answering.
- **[Leave no knowledge that only the agent has.](design.md#memory)** The agent writes what it learns in your pull requests, tickets, and docs, where you and your team will look. Its own memory keeps only a few principles and the tasks in progress. Each night it turns your corrections into principles.

noctiluca uses the [MIT License](https://github.com/motoki317/noctiluca/blob/main/LICENSE). [THIRD_PARTY_NOTICES.md](https://github.com/motoki317/noctiluca/blob/main/THIRD_PARTY_NOTICES.md) credits the projects and papers behind it.
