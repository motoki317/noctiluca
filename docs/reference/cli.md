# Command line

```sh
noctiluca [--config <path>] <command>
```

## --config

The config file to read, also written as `-c`. Without it, noctiluca reads `config.yaml` in the current directory if that file exists. [Configuration](../configuration.md) describes the file.

## run

Runs noctiluca in the foreground until it receives SIGINT (Ctrl-C) or SIGTERM. When noctiluca stops, it also stops the model CLI and the commands that the agent started. noctiluca writes its log to stderr at [`log.level`](../configuration.md#log-level).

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
noctiluca tool list [PATTERN]
noctiluca tool call NAME - < arguments.json
```

`list` prints each matching name and the first line of its description. A pattern matches any part of the name. An exact name prints only that tool, with its full description and JSON input schema.

`call` reads a JSON object from stdin and prints the result text to stdout. On failure it writes the error to stderr and exits nonzero.
