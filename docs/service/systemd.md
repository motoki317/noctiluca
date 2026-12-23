# systemd

[contrib/noctiluca.service](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.service) is a user unit that runs `~/.local/bin/noctiluca`.

## Install

```sh
curl -fsSLo ~/.config/systemd/user/noctiluca.service --create-dirs \
  https://raw.githubusercontent.com/motoki317/noctiluca/main/contrib/noctiluca.service
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
loginctl enable-linger  # start at boot, and keep running after logout
journalctl --user -u noctiluca.service -f
```

## PATH and environment {#path}

The unit does not read your login shell's `PATH`. If Git or the model CLI is not in `~/.local/bin`, `/usr/local/bin`, `/usr/bin`, `/bin`, or a Nix profile, add its directory to the `PATH` line in `~/.config/systemd/user/noctiluca.service`. Then run `systemctl --user daemon-reload` and `systemctl --user restart noctiluca.service`.

The unit also reads `~/.config/noctiluca/environment`, if it exists. Put the tokens that the config reads with `env` in that file, with mode 0600:

```ini
SLACK_BOT_TOKEN=xoxb-…
```

## Upgrade

A restart [stops the agent's running commands](../overview.md#shutdown-and-restart). `systemctl --user status noctiluca.service` lists those commands. If the [release notes](https://github.com/motoki317/noctiluca/releases) change the config, keep a copy of the old one first.

```sh
cp ~/.local/bin/noctiluca ~/.local/bin/noctiluca.old
# Or linux_arm64
curl -fsSL https://github.com/motoki317/noctiluca/releases/latest/download/noctiluca_linux_amd64.tar.gz \
  | tar -xz -C ~/.local/bin noctiluca
systemctl --user restart noctiluca.service
```

To roll back, restore the old binary and your old config:

```sh
mv ~/.local/bin/noctiluca.old ~/.local/bin/noctiluca
systemctl --user restart noctiluca.service
```
