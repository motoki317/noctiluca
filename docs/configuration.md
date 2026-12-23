# Configuration

noctiluca reads one YAML file. Every key is optional unless its page says **Required**.

## Keys

| Key | Default | Page |
|---|---|---|
| `messaging` | none. **Required**, at least one entry | [Chat platforms](platforms/) |
| `model` | Claude Code with its default model | [Model CLIs](models/) |
| `memory.dir` | `memory` | [Memory](memory.md#memory-dir) |
| `heartbeat` | on, every `1h` | [Schedules](schedules.md#heartbeat) |
| `rest` | `0 4 * * *` UTC | [Schedules](schedules.md#rest) |
| `mcp_servers` | none | [MCP servers](mcp-servers.md#keys) |
| `events` | off | [Events](events.md#set-up) |
| `database.path` | `noctiluca.db` | [Other keys](#database-path) |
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

## Other keys

### database.path

The SQLite database that holds the inbox, followups, alarms, watches, schedules, sessions, and MCP logins. Default `noctiluca.db`.

To see the agent's open work from a terminal, run these commands with the same config as `run`. They open the database read-only, so you can run them while the agent runs.

| Command | Lists |
|---|---|
| `noctiluca alarm list` | [Alarms](schedules.md#alarms), soonest first. `REPEATS` shows the cron fields of a repeating alarm. |
| `noctiluca watch list` | Unfinished commands that the agent [watches](reference/tools.md#core-watch-create), soonest deadline first. |
| `noctiluca followup list` | Followups in ID order, as `<id>: <request>` followed by `  next: <next>` on the next line. |

`alarm list` and `watch list` cut each prompt or command to 80 characters. To read one in full, add its ID, such as `noctiluca alarm list 64`. A repeating alarm shows its next run in its own time zone. All other times are local.

### log.level

`DEBUG`, `INFO`, `WARN`, or `ERROR`. Default `INFO`. noctiluca writes its log to stderr.
