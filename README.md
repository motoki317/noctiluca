<p align="center"><img src="assets/social-16x9.png" alt="noctiluca: a self-hosted agent harness that sleeps, dreams, and learns by itself"></p>

# noctiluca

noctiluca is a minimal, self-hosted agent harness. One process runs one agent as a chat bot on Slack, Discord, or [traQ](https://github.com/traPtitech/traQ), driving Claude Code, [FreeHand](https://github.com/microsoft/FreeHand), or [agy](https://antigravity.google/docs/getting-started) (Antigravity CLI) on your own subscription. It keeps one continuous session across channels, schedules, and background work.

- **One session.** Every chat message, schedule, and background result reaches one model session, keeping the full state in view.
- **Durable SQLite inbox.** Every message and task is a row in SQLite. noctiluca retries a row that fails before the model starts on it and reports failures to you.
- **Memory in Git.** The agent edits Markdown memory files with the CLI's own tools, giving every change a Git diff.
- **Nightly rest.** An optional nightly procedure turns your corrections into rules, tidies memory, and starts a fresh session.

To run noctiluca, follow [Running](docs/running.md). It sets up a Slack bot with the release binary or the Docker image in five steps.

## Docs

- [Running](docs/running.md): set up a Slack bot with the release binary or the Docker image. Its appendix covers services, Discord, traQ, FreeHand, agy, memory, and MCP servers.
- [Events](docs/events.md): push events from local programs over HTTP.
- [Design](docs/design.md): architecture, design choices, and [trust](docs/design.md#trust).

noctiluca uses the [MIT License](LICENSE). [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) credits the projects and papers behind it.
