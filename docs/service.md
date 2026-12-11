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
