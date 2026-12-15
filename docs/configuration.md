# Configuration

noctiluca reads one YAML file. Every key below is optional unless it says **Required**.

| Key | Default |
|---|---|
| [`messaging`](#messaging) | none. **Required**, at least one entry |
| [`model.type`](#model-type) | `claude` |
| [`model.command`](#model-command) | the CLI that `model.type` names, or `agy acp` |
| [`model.name`](#model-name) | the CLI's default model |
| [`model.reasoning_effort`](#model-reasoning-effort) | the CLI's default effort |
| [`model.workdir`](#model-workdir) | `work` beside `database.path` |
| [`memory.dir`](#memory-dir) | `memory` |
| [`database.path`](#database-path) | `noctiluca.db` |
| [`toolhub.listen`](#toolhub-listen) | `127.0.0.1:0` |
| [`events`](#events) | off |
| [`heartbeat`](#heartbeat) | on, every `1h` |
| [`rest`](#rest) | off, at `0 4 * * *` UTC when on |
| [`cron`](#cron) | none |
| [`mcp_servers`](#mcp-servers) | none |
| [`log.level`](#log-level) | `INFO` |

## Config file

noctiluca reads the file that [`--config`](reference/cli.md#config) names.

- Relative paths in the file resolve against the directory of the config file.
- A duration, such as `heartbeat.interval`, is a number with a unit: `30m`, `1h`, `1h30m`.

## Tokens

Write each token or secret as one of these:

```yaml
bot_token:
  env: SLACK_BOT_TOKEN   # read from environment variable SLACK_BOT_TOKEN
```

```yaml
bot_token:
  file: slack-bot-token  # read from this file
```

noctiluca trims surrounding whitespace and stops at startup if the value is empty or contains whitespace. Use either `env` or `file`, not both.

## Environment variables

`NOCTILUCA_` followed by the key in upper case, with `.` replaced by `_`, overrides that key. For example, `NOCTILUCA_LOG_LEVEL=DEBUG` sets `log.level`.

- The variable overrides only a key that the file sets or that has a default. `NOCTILUCA_EVENTS_LISTEN` alone does not turn on events.
- `model.command` cannot come from the environment. noctiluca stops at startup if `NOCTILUCA_MODEL_COMMAND` is set.
- Do not name a token variable `NOCTILUCA_EVENTS_TOKEN`. It overrides `events.token` itself, and startup fails.

## messaging

A list with one entry per chat bot. noctiluca sends its own failures as a DM to the owner of the first entry.

```yaml
messaging:
  - name: slack
    type: slack
    owner: U0123ABCD
    slack:
      app_token:
        file: slack-app-token
      bot_token:
        file: slack-bot-token
    trust: {}
```

### name

**Required.** A unique name matching `^[a-z][a-z0-9_]*$`. It prefixes the entry's tool names (`slack_send`) and the conversations stored in the database, so renaming an entry detaches its history.

### type

**Required.** `slack`, `discord`, or `traq`. Set only the platform block that matches the type.

### owner

**Required.** Your user ID on the platform: a Slack member ID, a Discord user ID, or a traQ user UUID. The owner is always trusted.

### slack

| Key | Description |
|---|---|
| `app_token` | **Required.** App-level token (`xapp-…`) with the `connections:write` scope. |
| `bot_token` | **Required.** Bot User OAuth Token (`xoxb-…`). All posts use this token. |
| `user_token` | A user token (`xoxp-…`). With it, the agent can read the public channels that the token's user joined and search the workspace. It needs the [user scopes](reference/platforms.md#slack-user-token-scopes). |
| `group_refresh_interval` | How often noctiluca refreshes the members of Slack user groups in `trust.groups`. Default `1h`. |

To create the app, see the [Quickstart](quickstart.md#_2-create-the-slack-app).

### discord

| Key | Description |
|---|---|
| `token` | **Required.** Bot token. |

To create the bot, see [Discord and traQ](discord-traq.md#discord).

### traq

| Key | Description |
|---|---|
| `origin` | **Required.** The traQ origin, such as `https://q.example.com`, with no path. |
| `access_token` | **Required.** Bot access token. |

On traQ, every ID in the entry (`owner`, `trust`, `conversations`) must be a UUID in lowercase. To create the bot, see [Discord and traQ](discord-traq.md#traq).

### trust

Who can start turns. Every turn can run shell commands, so read [Trust](design.md#trust) before you widen it.

| Value | Who can start turns |
|---|---|
| omitted | Anyone who can reach the bot |
| `trust: {}` | Only the owner |
| `trust` with `users`, `groups`, or `bots` | The owner and the listed senders |

`trust: {}` uses `{}` because YAML has no block form for an empty mapping, and omitting `trust` lets anyone start turns. To list senders:

```yaml
    trust:
      users:
        - U0123FRIEND
      groups:
        - S0123TEAM
```

- `users`: user IDs.
- `groups`: Slack user group IDs (`S…`), Discord role IDs, or traQ group UUIDs. Discord roles need the [Server Members intent](reference/platforms.md#discord-intents).
- `bots`: bot sender IDs. A Slack post without a user ID, such as an incoming webhook post, carries only its bot ID (`B…`). If unsure, list both the bot's user ID and bot ID. A Slack post that a person makes through an app with their own user token carries their user ID and a bot ID. noctiluca treats it as a bot post from that user ID, even for the owner, so list the user ID in `bots` to trust such posts.

noctiluca trusts a bot in `bots` in every channel. If people you do not trust can make a bot post, list that bot only in a [conversation override](#conversations).

`trust: null` is an error. Omit the key instead.

### require_mention

Default `false`. When `true`, channels in the entry start turns only for:

- a mention of the bot
- a post in a thread the bot takes part in
- a reaction to the bot's post or a click on its [choice buttons](reference/platforms.md#slack-choice-buttons)

A top-level post without a mention does not start a turn, even from the owner. DMs always start turns.

You can set `require_mention` for a single channel in [`conversations`](#conversations), for example to start turns on every post in a team channel:

```yaml
    require_mention: true
    conversations:
      - id: C0123TEAM
        require_mention: false
```

### conversations

Overrides for single channels or DMs. Each override also covers the threads in that conversation.

```yaml
    conversations:
      - id: C0123NOISY
        ignore: true
      - id: C0123SUPPORT
        require_mention: true
      - id: C0123ALERTS
        trust:
          groups:
            - S0123ONCALL
          bots:
            - U0123ALERTBOT
```

| Key | Description |
|---|---|
| `id` | **Required.** The channel ID, unique within the entry. Slack: `C…`, `D…`, or `G…`. Discord: a numeric ID. traQ: a UUID. |
| `ignore` | `true` ignores every message, including the owner's. An ignored conversation allows only `id` and `ignore`. |
| `require_mention` | Replaces the entry's [`require_mention`](#require-mention) in this conversation. Omit it to keep the entry's value. |
| `trust` | Replaces the entry's `trust` in this conversation. Omit it to keep the entry's `trust`. |

## model

The model CLI that runs the agent. [Model CLIs](models.md) shows a setup for each CLI.

### model.type

`claude` (Claude Code), `freehand` (FreeHand), or `agy` (Antigravity CLI). Default `claude`. Changing the type normally starts a fresh session. If you set `model.command`, update it when you change `model.type`.

### model.command

The CLI and your flags, as a YAML list:

```yaml
model:
  command:
    - claude
    - --strict-mcp-config
```

- noctiluca runs the command without a shell, so `~` and `$HOME` do not expand, and appends the arguments it needs.
- If a wrapper filters environment variables, preserve the [tool session variables](reference/cli.md#tool) for the model and its shells.
- A first element that contains `/` resolves against the config file.
- Default: the CLI named by `model.type` with no flags, or `agy acp` for agy.

### model.name

The model name that the CLI accepts, such as `opus`. Omit it to use the CLI's default. noctiluca passes it as `--model` to Claude Code and FreeHand, and selects it in the agy session.

### model.reasoning_effort

FreeHand only. noctiluca passes it as `--effort`. Setting it with another `model.type` is an error.

### model.workdir

The directory where the model runs. Default `work` in the directory of `database.path`. noctiluca creates it with mode 0700. It must not contain, or sit inside, the config file, the database, token files, or `memory.dir`.

## memory.dir

The agent's memory, a Git repository that noctiluca creates on the first run. Default `memory`. See [Memory directory](reference/memory.md).

## database.path

The SQLite database that holds the inbox, schedules, sessions, and MCP logins. Default `noctiluca.db`.

## toolhub.listen

The local address where noctiluca serves its tools to the model CLI. Default `127.0.0.1:0`, which picks a free port. It must be `127.0.0.1:<port>`.

## events

An HTTP endpoint for local programs that push events. Off unless `listen` is set. See [Events](events.md) and the [Events API](reference/events.md).

| Key | Description |
|---|---|
| `listen` | `127.0.0.1:<port>`, with a fixed port from 1 to 65535. |
| `token` | **Required** with `listen`. The [token](#tokens) that every sender presents as `Authorization: Bearer <token>`. |

## heartbeat

The heartbeat makes the agent check its open work regularly.

| Key | Description |
|---|---|
| `enabled` | Default `true`. |
| `interval` | Time between heartbeats. Default `1h`. |

To add steps, write [`schedules/heartbeat.md`](reference/memory.md#schedules-heartbeat-md).

## rest

The nightly rest saves session context, turns your corrections into general rules, forgets what is old or unused, and starts a fresh session. To add steps, write [`schedules/rest.md`](reference/memory.md#schedules-rest-md).

| Key | Description |
|---|---|
| `enabled` | Default `false`. |
| `cron` | When to rest, as five cron fields. Default `0 4 * * *`. |
| `tz` | IANA time zone for `cron`. Default `UTC`. |

## cron

Scheduled tasks. Each sends its prompt to the agent on schedule.

```yaml
cron:
  - name: morning
    cron: '0 9 * * *'
    tz: Asia/Tokyo
    prompt: Read schedules/morning.md in your memory and follow it.
```

| Key | Description |
|---|---|
| `name` | **Required.** `heartbeat` and `rest` are reserved. |
| `cron` | **Required.** Five cron fields. |
| `tz` | **Required.** IANA time zone. |
| `prompt` | The text that the agent receives. |
| `workdir` | A path shown to the agent in the task input as a hint. The model still runs in `model.workdir`. |

The agent can also add and remove tasks with its `schedule_add` and `schedule_remove` tools. A task from the config returns on restart even if the agent removed it.

## mcp_servers

External MCP servers whose tools the agent can use. Log in to each once with [`mcp-login`](reference/cli.md#mcp-login). [MCP servers](mcp-servers.md) shows the setup.

```yaml
mcp_servers:
  - name: tracker
    url: https://tracker.example/mcp
    scopes:
      - read
    tools:
      - search
```

| Key | Description |
|---|---|
| `name` | **Required.** Unique, 1 to 64 letters, digits, `.`, `_`, or `-`. noctiluca stores each login under its name, so two entries with the same `url` can log in to two accounts. |
| `url` | **Required.** HTTPS URL, or HTTP on a loopback host. No credentials or fragment. |
| `scopes` | OAuth scopes that `mcp-login` requests. Omit to request every scope the server lists. |
| `tools` | Tools to load. Omit to load all. The list hides tools from the agent, but it does not limit the agent's shell, which can read the stored login ([Trust](design.md#trust)). Limit what the login can do with `scopes`. |
| `client_id` | [Your own OAuth client](reference/mcp-servers.md#your-own-oauth-client), for a server that does not allow dynamic client registration. |
| `client_secret` | The client's [secret](#tokens). Requires `client_id`. Omit it if the client has none. |
| `authorization_server` | **Required** with `client_id`. Issuer URL of the authorization server. `mcp-login` stops if the server reports a different issuer. |

## log.level

`DEBUG`, `INFO`, `WARN`, or `ERROR`. Default `INFO`.
