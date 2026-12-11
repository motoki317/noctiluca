# Service files

What the service files in [contrib/](https://github.com/motoki317/noctiluca/tree/main/contrib) expect. [Run as a service](../service.md) shows how to install them.

## PATH

The service manager must put Git and the model CLI on `PATH`, or the first element of [`model.command`](../configuration.md#model-command) must be the CLI's absolute path. A systemd user unit and a launchd agent do not read your login shell's `PATH`. Add any missing directory to the `PATH` line in the unit or the plist.

## Tokens in a service

A token that the config reads with `file` works under every service manager. A token read with `env` needs the variable in the service's environment: the [environment file](#environment-file) for systemd and Docker. launchd has no environment file, so use `file` there.

## noctiluca.service

[contrib/noctiluca.service](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.service) is a systemd user unit for `~/.config/systemd/user/`.

It runs `~/.local/bin/noctiluca` with `~/.config/noctiluca/config.yaml`, reads the optional [environment file](#environment-file), and restarts noctiluca after a failure.

## Environment file

`~/.config/noctiluca/environment`, mode 0600, with one unquoted `NAME=value` line for each token that the config reads with `env`.

## noctiluca.plist

[contrib/noctiluca.plist](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.plist) is a launchd agent for `~/Library/LaunchAgents/`. Replace each `/Users/you` with your home directory (launchd does not expand `~` or `$HOME`). It runs `~/.local/bin/noctiluca` with `~/.config/noctiluca/config.yaml`, restarts noctiluca after a failure, and writes the log to `~/Library/Logs/noctiluca.log`.

## Crashes under launchd

If noctiluca crashes under launchd, the model CLI and the commands it started can keep running. noctiluca starts each in its own process group, and launchd cleans up only noctiluca's group.
