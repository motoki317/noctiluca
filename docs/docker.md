# Docker image

`ghcr.io/motoki317/noctiluca` contains noctiluca, Git, curl, and CA certificates for `linux/amd64` and `linux/arm64`. Each release publishes it under its version tag (such as `v1.2.3`) and as `latest`.

The image runs `noctiluca run` as user `noctiluca` (UID 1000, GID 1000). Its home and working directory is `/home/noctiluca`, so noctiluca reads `/home/noctiluca/config.yaml`. Its `PATH` starts with `/home/noctiluca/.local/bin`.

## Ownership

UID 1000 must own the mounted directory and its files. If your UID (`id -u`) is not 1000, run this before the first `docker run`, and again after you write files in the directory:

```sh
sudo chown -R 1000:1000 ~/.config/noctiluca
```

## Tools

The agent can run the tools in the image, Debian base commands such as bash, and anything in `.local/bin` of the mounted directory. Download other tools, such as `gh` or `jq`, into `.local/bin`, as the Quickstart does for Claude Code.

If a tool needs `apt-get`, such as `openssh-client` for memory backup over SSH, build your own image `FROM ghcr.io/motoki317/noctiluca`. Memory backup over SSH also needs a key in `.ssh` of the mounted directory.

## Host networking

Some steps need the container to share the host's network: a login that redirects to `127.0.0.1` ([FreeHand](models.md#freehand), [`mcp-login`](mcp-servers.md#servers-without-dynamic-client-registration)), and [events](events.md). `events.listen` must be `127.0.0.1:<port>`, the container's own loopback address, so `-p` cannot publish it. Run event senders inside the container, or run the container with `--network host`.

`--network host` works on Docker Engine on Linux. Docker Desktop 4.34 and newer supports it after you sign in to a Docker account and turn on **Enable host networking** under **Settings** > **Resources** > **Network**. It does not work with Enhanced Container Isolation ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).

## Build the image

```sh
docker build -t ghcr.io/motoki317/noctiluca .
```
