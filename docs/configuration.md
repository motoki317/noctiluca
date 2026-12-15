# Configuration

noctiluca reads one YAML file. Every key is optional unless its page says **Required**.

## Keys

| Key | Default | Page |
|---|---|---|
| `messaging` | none. **Required**, at least one entry | [Chat platforms](platforms/) |
| `model` | Claude Code with its default model | [Model CLIs](models/) |
| `memory.dir` | `memory` | [Memory](memory.md#memory-dir) |
| `heartbeat` | on, every `1h` | [Schedules](schedules.md#heartbeat) |
| `rest` | off, at `0 4 * * *` UTC when on | [Schedules](schedules.md#rest) |
| `cron` | none | [Schedules](schedules.md#cron) |
| `mcp_servers` | none | [MCP servers](mcp-servers.md#keys) |
| `events` | off | [Events](events.md#set-up) |
| `database.path` | `noctiluca.db` | [Other keys](#database-path) |
| `toolhub.listen` | `127.0.0.1:0` | [Other keys](#toolhub-listen) |
| `log.level` | `INFO` | [Other keys](#log-level) |

## Config file

`noctiluca --config <path> run` reads the file at `<path>` (`-c` for short). Without `--config`, noctiluca reads `config.yaml` in the current directory if that file exists.

- Relative paths in the file resolve against the directory of the config file.
- A duration, such as `heartbeat.interval`, is a number with a unit: `30m`, `1h`, `1h30m`.

To check the file without starting noctiluca, run `check-config`. It also reads the tokens, but it creates no files and connects to nothing. It prints `Config OK` and exits with status 0, or prints the error and exits with status 1.

```sh
noctiluca --config ~/.config/noctiluca/config.yaml check-config
```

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

## Other keys

### database.path

The SQLite database that holds the inbox, schedules, sessions, and MCP logins. Default `noctiluca.db`.

### toolhub.listen

The local address where noctiluca serves its tools to the model CLI. Default `127.0.0.1:0`, which picks a free port. It must be `127.0.0.1:<port>`.

### log.level

`DEBUG`, `INFO`, `WARN`, or `ERROR`. Default `INFO`. noctiluca writes its log to stderr.
