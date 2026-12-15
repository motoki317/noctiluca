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

```sh
cp ~/.local/bin/noctiluca ~/.local/bin/noctiluca.old
curl -fsSL https://github.com/motoki317/noctiluca/releases/download/vX.Y.Z/noctiluca_linux_amd64.tar.gz | tar -xz -C ~/.local/bin noctiluca
systemctl --user restart noctiluca.service
```

If noctiluca does not stay active, move `noctiluca.old` back, restore the old `config.yaml` if you changed it, and restart again.

When the agent upgrades noctiluca itself, the restart also stops the upgrade commands. Have the agent run the commands in their own unit, after a delay that lets its turn end, and call `wake_at` to check the new version:

```sh
systemd-run --user --unit=noctiluca-upgrade /bin/sh -c 'sleep 20; <upgrade commands>'
```

## Work that outlives a restart

Run work that must survive a restart, such as a coding run that takes hours, in its own unit. A `watch` command can wait for it:

```sh
systemd-run --user --wait --collect --unit=<name> /bin/sh -c '<command> > <log> 2>&1'
```

A restart stops the `watch` command, not the unit. Check the unit with `systemctl --user status <name>` before you start the work again.
