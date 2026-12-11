# Docker image reference

Facts about `ghcr.io/motoki317/noctiluca` and the `docker run` flags that the docs use. [Docker](../docker.md) shows how to use them.

## Tags

Each release publishes the image under its version tag, such as `v1.2.3`, and as `latest`.

## Platforms

`linux/amd64` and `linux/arm64`.

## Contents

noctiluca, Git, curl, CA certificates, and the Debian base commands, such as bash.

## User

`noctiluca`, UID 1000, GID 1000. UID 1000 must own the mounted directory and its files.

## Home directory

`/home/noctiluca`, which is also the working directory. Mount the noctiluca directory here.

## Command

`noctiluca run`, which reads `/home/noctiluca/config.yaml`.

## PATH

Starts with `/home/noctiluca/.local/bin`, so tools downloaded into `.local/bin` of the mounted directory run without a full path.

## -v ~/.config/noctiluca:/home/noctiluca

Mounts the noctiluca directory as the home directory. The config, tokens, database, memory, model CLI, and its login all live there.

## --init

Reaps the processes that the agent's commands leave behind. Without it, they remain as zombies.

## --restart unless-stopped

Restarts the container when it exits and when the Docker daemon starts, unless you stopped it with `docker stop`.

## -e TZ

The time zone that the agent sees on each input. Default UTC.

## --env-file

Passes environment variables from a file, such as `~/.config/noctiluca/environment`. Needed only for tokens that the config reads with `env`. The file format is in [Service files](service.md#environment-file).

## --network host

Shares the host's network. Needed for:

- Logins that redirect the browser to `127.0.0.1`: [`freehand login`](../models.md#freehand) and [`mcp-login`](cli.md#mcp-login).
- [Events](events.md) senders outside the container. [`events.listen`](../configuration.md#events) must be `127.0.0.1:<port>`, the container's own loopback address, so `-p` cannot publish it.

It works on Docker Engine on Linux. Docker Desktop 4.34 and newer supports it after you sign in to a Docker account and turn on **Enable host networking** under **Settings** > **Resources** > **Network**. It does not work with Enhanced Container Isolation ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).
