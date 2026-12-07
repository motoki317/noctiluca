<p align="center"><img src="assets/social-16x9.png" alt="noctiluca: a self-hosted agent harness that sleeps, dreams, and learns by itself"></p>

# noctiluca

noctiluca is a minimal, self-hosted agent harness. One process runs one agent as a chat bot on Slack, Discord, or [traQ](https://github.com/traPtitech/traQ), driving Claude Code or [FreeHand](https://github.com/microsoft/FreeHand) on your own subscription. It keeps one continuous session across channels, schedules, and background work.

- **One session.** Every chat message, schedule, and background result reaches one model session, keeping the full state in view.
- **Durable SQLite inbox.** Every message and task is a row in SQLite. noctiluca retries a row that fails before the model starts on it and reports failures to you.
- **Memory in Git.** The agent edits Markdown memory files with the CLI's own tools, giving every change a Git diff.
- **Nightly rest.** An optional nightly procedure turns your corrections into rules, tidies memory, and starts a fresh session.

## Quick start

This path uses Slack and Claude Code. You need Git and Claude Code CLI 2.1.316 or newer, logged in with a Claude subscription.

1. **Install noctiluca.** Download `noctiluca_<version>_<os>_<arch>.tar.gz` (`linux/amd64`, `linux/arm64`, or `darwin/arm64`) from [Releases](https://github.com/motoki317/noctiluca/releases), extract `noctiluca`, and place it on your `PATH`. Other ways to install (Nix, Go) are in [Running](docs/running.md#1-install). For the `ghcr.io/motoki317/noctiluca` container image, see [Docker](docs/docker.md).

2. **Create a Slack app.** Create an app from [contrib/slack-app-manifest.yaml](contrib/slack-app-manifest.yaml) and install it to your workspace. In the app settings, copy the Bot User OAuth Token (`xoxb-…`) from **OAuth & Permissions**, and generate an app-level token (`xapp-…`) with the `connections:write` scope under **Basic Information**.

3. **Write `config.yaml`.** Replace `U_OWNER_ID` with your Slack user ID (in Slack, open your profile, then the "⋮" (More) menu, then "Copy member ID"). [config.example.yaml](config.example.yaml) documents every key and default.

   ```yaml
   messaging:
     - name: slack
       type: slack
       owner: U_OWNER_ID
       slack:
         app_token: {env: SLACK_APP_TOKEN}
         bot_token: {env: SLACK_BOT_TOKEN}
       trust: {}
   ```

   `trust: {}` lets only the owner start turns. Anyone who can start a turn can make the agent run shell commands as your Unix user, so read [Trust](docs/design.md#trust) before you add others.

4. **Run and message the bot.** Export the tokens, start noctiluca, and DM the bot in Slack:

   ```sh
   export SLACK_APP_TOKEN=xapp-...
   export SLACK_BOT_TOKEN=xoxb-...
   noctiluca --config config.yaml run
   ```

## Docs

- [Running](docs/running.md): Discord, traQ, FreeHand, systemd and launchd services, [memory](docs/running.md#6-set-up-memory), and MCP servers.
- [Docker](docs/docker.md): run `ghcr.io/motoki317/noctiluca` with Claude Code or FreeHand.
- [Events](docs/events.md): push events from local programs over HTTP.
- [Design](docs/design.md): architecture, design choices, and [trust](docs/design.md#trust).

noctiluca uses the [MIT License](LICENSE). [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) credits the projects and papers behind it.
