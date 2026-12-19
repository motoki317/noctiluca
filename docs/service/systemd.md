# systemd

## Install

[contrib/noctiluca.service](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.service) is a user unit. It runs `~/.local/bin/noctiluca` with `~/.config/noctiluca/config.yaml`, reads the optional environment file, and restarts noctiluca after a failure.

```sh
curl -fsSLo ~/.config/systemd/user/noctiluca.service --create-dirs \
  https://raw.githubusercontent.com/motoki317/noctiluca/main/contrib/noctiluca.service
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
journalctl --user -u noctiluca.service -f
```

The environment file is `~/.config/noctiluca/environment`, mode 0600, with one unquoted `NAME=value` line for each token that the config reads with `env`.

## Upgrade

Before you [restart noctiluca](../overview.md#shutdown-and-restart), check `systemctl --user status noctiluca.service` for running jobs. Wait for them to finish before restarting. Run jobs that must survive a restart in separate systemd units from the start.

```sh
cp ~/.local/bin/noctiluca ~/.local/bin/noctiluca.old
curl -fsSL https://github.com/motoki317/noctiluca/releases/download/vX.Y.Z/noctiluca_linux_amd64.tar.gz | tar -xz -C ~/.local/bin noctiluca
systemctl --user restart noctiluca.service
```

If noctiluca does not stay active, move `noctiluca.old` back, restore the old `config.yaml` if you changed it, and restart again.

After the restart, ask the agent to check the job status for each interrupted watch before recreating it. For a job still running in a separate unit, watch that unit instead of starting the job again.
