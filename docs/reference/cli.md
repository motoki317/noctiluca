# Command line

```sh
noctiluca [--config <path>] <command>
```

## --config

The config file to read, also written as `-c`. Without it, noctiluca reads `config.yaml` in the current directory if that file exists. [Configuration](../configuration.md) describes the file.

## run

Runs noctiluca in the foreground until it receives SIGINT (Ctrl-C) or SIGTERM. When noctiluca stops, it also stops the model CLI and the commands that the agent started. noctiluca writes its log to stderr at [`log.level`](../configuration.md#log-level).

## check-config

```sh
noctiluca --config ~/.config/noctiluca/config.yaml check-config
```

Checks the config and reads the tokens that `run` needs, without creating files, opening the database, or connecting to any service. It prints `Config OK` to stderr and exits with status 0 on success. On failure it prints the error to stderr and exits with status 1.

## mcp-login

```sh
noctiluca --config ~/.config/noctiluca/config.yaml mcp-login <name>
```

Logs in to the [`mcp_servers`](../configuration.md#mcp-servers) entry named `<name>` and saves the login in the database. `mcp-login` opens the login URL in a browser and also prints it. Restart noctiluca afterward. [MCP server reference](mcp-servers.md) lists the OAuth requirements.

## version

Prints the version and the Git revision of the build.

## tool

Run these commands in a model or `watch` shell. They use `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` from the session environment, not the config file. Keep the bearer secret.

```sh
noctiluca tool list [WORDS...]
noctiluca tool call NAME - < arguments.json
```

`list` prints names only, grouped by the prefix before the first underscore. For example, `slack: read send` means `slack_read` and `slack_send`. Names without an underscore stand alone.

`list WORDS...` searches names and descriptions without regard to case. Every word must match somewhere in the name or description. For example, `noctiluca tool list create task` finds tools that mention both words, in either order. The CLI prints up to five names with the first line of each description. Tools with more search words in their names come first. The CLI breaks ties alphabetically by name. Add words to narrow the results. If nothing matches, the CLI prints a message and exits successfully.

`list NAME` with an exact tool name prints its full description and JSON input schema.

`call` reads a JSON object from stdin and prints the result text to stdout. On failure it writes the error to stderr and exits nonzero.
