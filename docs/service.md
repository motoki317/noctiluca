# Run as a service

The service manager must put Git and the model CLI on `PATH`, or you can put the model CLI's absolute path first in [`model.command`](configuration.md#model-command). If the config reads a token with `env`, the service manager must also provide that variable. Tokens read with `file` work everywhere.

## systemd (Linux)

```sh
curl -fsSLo ~/.config/systemd/user/noctiluca.service --create-dirs \
  https://raw.githubusercontent.com/motoki317/noctiluca/main/contrib/noctiluca.service
systemctl --user daemon-reload
systemctl --user enable --now noctiluca.service
journalctl --user -u noctiluca.service -f
```

- The unit runs `~/.local/bin/noctiluca` with `~/.config/noctiluca/config.yaml`.
- A user unit does not read your login shell's `PATH`. Add any missing directory for Git or the model CLI to the `PATH` line in the unit.
- For tokens read with `env`, write an unquoted `NAME=value` line for each in `~/.config/noctiluca/environment` (mode 0600).

## launchd (macOS)

Put the binary at `~/.local/bin/noctiluca` and [contrib/noctiluca.plist](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.plist) at `~/Library/LaunchAgents/noctiluca.plist`, replacing each `/Users/you` with your home directory. Then:

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
launchctl kickstart -k gui/$(id -u)/noctiluca  # restart
```

- launchd has no environment file, so read every token with `file`, from a file with mode 0600.
- launchd does not read your login shell's `PATH` either. Add any missing directory for Git or the model CLI to the `PATH` in the plist.
- If noctiluca crashes under launchd, the model CLI and the commands it started can keep running. noctiluca starts each in its own process group, and launchd cleans up only noctiluca's group.

## Docker

```sh
docker run -d --name noctiluca --init --restart unless-stopped -e TZ=Asia/Tokyo \
  -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

- `-e TZ=` sets the time zone (default UTC) that the agent sees on each input.
- `--restart unless-stopped` restarts the container when it exits and when the Docker daemon starts, unless you stopped it with `docker stop noctiluca`.
- For tokens read with `env`, write the environment file as for systemd and add `--env-file ~/.config/noctiluca/environment`.
- After you edit `config.yaml` or `owner/`, run `docker restart noctiluca`.

To upgrade noctiluca, pull the image and recreate the container:

```sh
docker pull ghcr.io/motoki317/noctiluca
docker rm -f noctiluca
# then run the docker run -d command above again
```

To upgrade the model CLI, run `claude update`, `freehand update`, or `agy update` in a container shell.
