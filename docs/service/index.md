# Run as a service

A service manager keeps noctiluca running after you log out and after reboots: [systemd](systemd.md) on Linux, [launchd](launchd.md) on macOS, or [Docker](docker.md). Each runs `noctiluca run` with `~/.config/noctiluca/config.yaml` and restarts it after a failure.

## Before you start

- **PATH.** The service must find Git and the model CLI on its `PATH`, or the first element of [`model.command`](../models/#model-command) must be the CLI's absolute path. A systemd unit and a launchd agent do not read your login shell's `PATH`, so add any missing directory to the `PATH` line in the unit or the plist. The Docker image already puts `.local/bin` of the mounted directory on its `PATH`.
- **Tokens.** A token that the config reads with `file` works under every service manager. A token read with `env` needs the variable in the service's environment: an environment file under systemd and Docker. launchd has no environment file, so use `file` there.

## What a restart stops

A restart stops noctiluca, the model CLI, and every command that the agent started, including `watch` commands and background jobs. The systemd page shows how to run work that must outlive a restart.

## Upgrade

Release archives exist only after the [Release workflow](https://github.com/motoki317/noctiluca/actions/workflows/release.yml) for the tag succeeds. Keep the old binary, and a copy of `config.yaml` if the release changes the config format, so that you can roll back. Each page shows the upgrade commands.
