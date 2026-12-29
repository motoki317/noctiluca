# Configuration

noctiluca reads one YAML file. Only `messaging` and `model.type` are required.

| Key | Default | Page |
|---|---|---|
| `messaging` | none. **Required** | [Chat platforms](platforms/) |
| `model` | none. **Required** | [Model CLIs](models/) |
| `memory.dir` | `memory` | [Memory](memory.md#memory-dir) |
| `heartbeat` | on, every `1h` | [Schedules](schedules.md#heartbeat) |
| `rest` | `0 4 * * *` UTC | [Schedules](schedules.md#rest) |
| `mcp_servers` | none | [MCP servers](mcp-servers.md), more tools for the agent |
| `events` | off | [Events](events.md), sent by your programs |
| `database.path` | `noctiluca.db` | [Database and log](#database-and-log) |
| `log.level` | `INFO` | [Database and log](#database-and-log) |

Relative paths resolve against the directory of the config file. Restart noctiluca after you change the config file.

## Check the config

`check-config` validates the config file and reads its tokens without starting noctiluca or making connections:

```sh
cd ~/.config/noctiluca
(set -ae; if [ -f environment ]; then . ./environment; fi; exec noctiluca check-config)
```

Without `--config`, every command reads `config.yaml` in the current directory. In Docker, `config.yaml` is in the current directory, so run `docker exec noctiluca noctiluca check-config`.

## Install the model CLI {#auto-install}

`noctiluca run` appends the CLI's install directory to `PATH`, even for a wrapper. A CLI already on `PATH` takes precedence.

If the CLI is missing, the boolean `model.auto_install` controls whether `run` downloads and runs the vendor's installer:

| `auto_install` | When to install |
|---|---|
| Omitted | Only if `model.command` starts with the bare CLI name, such as `claude`, not `./claude` |
| `true` | Even if `model.command` starts with a wrapper |
| `false` | Never |

To install before signing in or to update, run:

```sh
noctiluca --config ~/.config/noctiluca/config.yaml install
```

`install` needs only the `model` block. It always runs the installer, regardless of `auto_install`, and prints the first matching CLI on `PATH`. It never installs a wrapper.

## Tokens

You must give each token or secret as a file or an environment variable, not as the value itself. For example, for `events.token`:

```yaml
events:
  token:
    file: events-token  # or env: EVENTS_TOKEN
```

## Database and log

The following YAML shows the defaults:

```yaml
database:
  path: noctiluca.db  # SQLite: messages, alarms, sessions, MCP logins
log:
  level: INFO         # or DEBUG, WARN, ERROR. Written to stderr
```

noctiluca deletes the following records 90 days after they were made:

- what the agent did in its turns: text, tool calls, and errors
- the queue entries of finished inputs, such as chat messages and alarms that went off

Everything else stays: the messages that noctiluca received and sent, open inputs, [webhook events](events.md), alarms, sessions, MCP logins, and notices to the owner. The file does not shrink, because SQLite reuses the free space.

## See the agent's open work {#open-work}

The following commands only read the database, so you can run them while the agent is running. Add the same `--config` option as `run`.

```sh
noctiluca alarm list     # alarms, soonest first
noctiluca watch list     # running watches, soonest deadline first
noctiluca alarm list 64  # the full prompt of alarm 64
```

An [alarm](schedules.md#alarms) is a prompt for a later time. A [watch](reference/tools.md#core-watch-create) is a command whose result the agent waits for.
