---
layout: home
hero:
  name: noctiluca
  tagline: A self-hosted agent harness that sleeps, dreams, and learns by itself.
  image:
    light: /logo.svg
    dark: /logo-dark.svg
    alt: noctiluca logo
  actions:
    - theme: brand
      text: Quickstart
      link: /quickstart
    - theme: alt
      text: Configuration
      link: /configuration
    - theme: alt
      text: GitHub
      link: https://github.com/motoki317/noctiluca
---

noctiluca runs one agent as a chat bot on Slack, Discord, or [traQ](https://github.com/traPtitech/traQ). The agent is Claude Code, [FreeHand](https://github.com/microsoft/FreeHand), or [agy](https://antigravity.google/docs/getting-started) (Antigravity CLI), running on your own subscription.

- **One session.** Every chat message, schedule, and background result reaches one model session, keeping the full state in view.
- **Durable SQLite inbox.** Every message and task is a row in SQLite. noctiluca retries a row that fails before the model starts on it and reports failures to you.
- **Memory in Git.** The agent edits Markdown memory files with the CLI's own tools, giving every change a Git diff.
- **Nightly rest.** An optional nightly procedure turns your corrections into rules, tidies memory, and starts a fresh session.

noctiluca uses the [MIT License](https://github.com/motoki317/noctiluca/blob/main/LICENSE). [THIRD_PARTY_NOTICES.md](https://github.com/motoki317/noctiluca/blob/main/THIRD_PARTY_NOTICES.md) credits the projects and papers behind it.
