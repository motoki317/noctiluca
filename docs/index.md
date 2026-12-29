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

noctiluca wraps the coding agent that you already use: Claude Code, [Codex](models/codex.md), [FreeHand](https://github.com/microsoft/FreeHand), [agy](https://antigravity.google/docs/getting-started) (Antigravity CLI), [OpenCode](models/opencode.md), or [Pi](models/pi.md). It adds only adapters for Slack, Discord, and [traQ](https://github.com/traPtitech/traQ), and a small memory that the agent maintains itself.

- **[Trust the model.](design.md#trust)** The model decides what to run, without approval prompts. noctiluca restricts only who can talk to the agent.
- **[One agent, one session.](design.md#one-agent-one-session)** Every conversation, schedule, and background result goes to one session, so the agent knows everything it has received and posted.
- **[Leave no knowledge that only the agent has.](design.md#memory)** The agent writes what it learns in your pull requests, tickets, and docs, where your team will look.

noctiluca uses the [MIT License](https://github.com/motoki317/noctiluca/blob/main/LICENSE). [THIRD_PARTY_NOTICES.md](https://github.com/motoki317/noctiluca/blob/main/THIRD_PARTY_NOTICES.md) credits the projects and papers behind it.
