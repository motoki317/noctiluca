# Run as a service

Keep noctiluca running after you log out and after reboots. Before you start, check the [`PATH`](reference/service.md#path) and [tokens](reference/service.md#tokens-in-a-service) that the service needs.

## systemd (Linux)

```sh
curl -fsSLo ~/.config/systemd/user/noctiluca.service --create-dirs \
  https://raw.githubusercontent.com/motoki317/noctiluca/main/contrib/noctiluca.service
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
journalctl --user -u noctiluca.service -f
```

### Upgrade

Wait until the [Release workflow](https://github.com/motoki317/noctiluca/actions/workflows/release.yml) for the tag succeeds, because the archive exists only after it. Keep the running binary (and a copy of `config.yaml` if the release changes the config format) for a rollback, install the new binary, and restart:

```sh
cp ~/.local/bin/noctiluca ~/.local/bin/noctiluca.old
curl -fsSL https://github.com/motoki317/noctiluca/releases/download/vX.Y.Z/noctiluca_linux_amd64.tar.gz | tar -xz -C ~/.local/bin noctiluca
systemctl --user restart noctiluca.service
```

If noctiluca does not stay active, move `noctiluca.old` back, restore the old `config.yaml` if you changed it, and restart again.

A restart stops every process in the unit, including the agent's `watch` commands and background jobs ([run](reference/cli.md#run)). When the agent upgrades noctiluca itself, it must run the commands in their own unit, after a delay that lets its turn end:

```sh
systemd-run --user --unit=noctiluca-upgrade /bin/sh -c 'sleep 20; <upgrade commands>'
```

The agent can call `wake_at` to check the new version after the restart.

### Work that outlives a restart

Run work that must survive a restart, such as a coding run that takes hours, in its own unit. A `watch` command can wait for it:

```sh
systemd-run --user --wait --collect --unit=<name> /bin/sh -c '<command> > <log> 2>&1'
```

A restart stops the `watch` command, not the unit. Check the unit with `systemctl --user status <name>` before you start the work again.

## launchd (macOS)

Save [contrib/noctiluca.plist](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.plist) as `~/Library/LaunchAgents/noctiluca.plist`, replace each `/Users/you` with your home directory, and load it:

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
launchctl kickstart -k gui/$(id -u)/noctiluca  # restart
```

## Docker

```sh
docker run -d --name noctiluca --init --restart unless-stopped -e TZ=Asia/Tokyo \
  -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

After you edit `config.yaml` or `owner/`, run `docker restart noctiluca`. [Docker image reference](reference/docker.md) explains each flag.

To upgrade noctiluca, pull the image and recreate the container:

```sh
docker pull ghcr.io/motoki317/noctiluca
docker rm -f noctiluca
# then run the docker run -d command above again
```

To upgrade the model CLI, run `claude update`, `freehand update`, or `agy update` in a container shell.
