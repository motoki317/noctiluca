# Docker

## Run

```sh
docker run -d --name noctiluca --init --restart unless-stopped -e TZ=Asia/Tokyo \
  -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

- `-v ~/.config/noctiluca:/home/noctiluca` mounts the noctiluca directory as the home directory. The config, tokens, database, memory, model CLI, and its login all live there. The image runs `noctiluca run` with `/home/noctiluca/config.yaml`.
- `--init` reaps the processes that the agent's commands leave behind. Without it, they remain as zombies.
- `--restart unless-stopped` restarts the container when it exits and when the Docker daemon starts, unless you stopped it with `docker stop`.
- `-e TZ` sets the time zone that the agent sees on each input. Default UTC.
- `--env-file ~/.config/noctiluca/environment` passes the tokens that the config reads with `env`, one unquoted `NAME=value` line each.

After you edit `config.yaml` or `owner/`, run `docker restart noctiluca`.

The image `ghcr.io/motoki317/noctiluca` is published for `linux/amd64` and `linux/arm64`, as `latest` and as each release's version tag, such as `v1.2.3`. It contains noctiluca, Git, curl, CA certificates, and the Debian base commands.

## File ownership

The container runs as the user `noctiluca`, UID 1000, which must own the mounted directory and its files. If your UID (`id -u`) is not 1000, run this before the first `docker run`, and again after you write files in the directory:

```sh
sudo chown -R 1000:1000 ~/.config/noctiluca
```

## Add tools

Download tools, such as `gh` or `jq`, into `.local/bin` of the mounted directory, as the Quickstart does for Claude Code. That directory comes first on the container's `PATH`.

```sh
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca bash
```

If a tool needs `apt-get`, build your own image on top of the published one. For example, to back up memory over SSH, install `openssh-client` and put a key in `.ssh` of the mounted directory:

```dockerfile
FROM ghcr.io/motoki317/noctiluca
USER root
RUN apt-get update && apt-get install -y --no-install-recommends openssh-client \
    && rm -rf /var/lib/apt/lists/*
USER noctiluca
```

## Publish the events port

To send [events](../events.md) from the Docker host, set `events.listen` to `0.0.0.0:8790` in the container and add `-p 127.0.0.1:8790:8790` before the image name in `docker run`. This publishes the port only on the host's loopback address. Other containers on the same network can still reach the listener directly.

## Host networking

`--network host` shares the host's network. Use it for logins that redirect the browser to `127.0.0.1`: [`freehand login`](../models/freehand.md#set-up) and [`mcp-login`](../mcp-servers.md#add-a-server).

It works on Docker Engine on Linux. Docker Desktop needs a setting ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).

## Upgrade

Pull the image and recreate the container:

```sh
docker pull ghcr.io/motoki317/noctiluca
docker rm -f noctiluca
# then run the docker run -d command above again
```

To upgrade the model CLI, run `claude update`, `freehand update`, or `agy update` in a container shell.
