# Docker

The container keeps everything in `~/.config/noctiluca` on the host, which it mounts as its home directory. You can replace the container at any time and back up that one directory.

## Run

```sh
docker run -d --name noctiluca --restart unless-stopped \
  -e TZ=Asia/Tokyo -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

`TZ` sets the time zone that the agent sees. The default is UTC. After you edit `config.yaml` or the [`owner/` files](../memory.md#tell-the-agent-who-it-is-and-who-you-are), run `docker restart noctiluca`.

The container runs as UID 1000. If your `id -u` is not 1000, run this on the host before the first `docker run`, and again after you write files in the directory:

```sh
sudo chown -R 1000:1000 ~/.config/noctiluca
```

### Environment variables {#environment}

Put variables (such as tokens that the config reads with `env`) in `~/.config/noctiluca/environment`, one unquoted `NAME=value` per line, with mode 0600. Then add this option to `docker run`:

```sh
--env-file ~/.config/noctiluca/environment
```

Docker reads the file only when it creates a container, so [recreate the container](#upgrade) after you edit it.

## Open a container shell {#container-shell}

This command opens a temporary container on the same home directory for the setup commands below:

```sh
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca bash
```

## Log in to the model CLI

### Claude Code

The login from the [Quickstart](../quickstart.md) can expire. For a long-running container, put a [token](../models/claude-code.md#sign-in) in the [environment file](#environment), and recreate the container.

### Codex

Install [Codex](../models/codex.md#sign-in) in a container shell. Put the access token in the [environment file](#environment) or run `codex login --device-auth` in the container shell.

### FreeHand

Install FreeHand in a container shell. Then log in from the host:

```sh
docker run --rm -it --network host \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca freehand login --no-browser
```

The login needs `--network host` because it listens on `127.0.0.1:1455` inside the container. Docker Desktop requires [a setting](https://docs.docker.com/engine/network/drivers/host/) for `--network host`. If you cannot use `--network host`, copy the login from a machine where FreeHand is logged in:

```sh
mkdir -p ~/.config/noctiluca/.freehand
cp ~/.freehand/auth.json ~/.config/noctiluca/.freehand/
```

### agy

Install agy in a container shell, then run `agy acp --login` there.

## Push memory over HTTPS

To [back up the agent's memory](../memory.md#back-up-to-a-git-remote), Git must push without a prompt. In a container shell, save a credential with the first push:

```sh
git config --global credential.helper store
cd memory
git remote add origin https://github.com/you/memory.git
git push -u origin HEAD
```

On GitHub, enter your username and a fine-grained personal access token that can read and write the repository's contents. Git saves both in `.git-credentials`.

To use an existing memory repository instead, turn on the same `credential.helper` and [clone it](../memory.md#move-or-copy-memory) to `memory`.

## Add tools

Install tools for the agent with [mise](https://mise.jdx.dev/) in a container shell:

```sh
curl -fsSL https://mise.run | sh
mise use -g gh jq
```

Then put them on the agent's `PATH` in the [environment file](#environment), and recreate the container:

```ini
PATH=/home/noctiluca/.local/share/mise/shims:/home/noctiluca/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
```

For a tool that needs `apt-get`, build your own image:

```dockerfile
FROM ghcr.io/motoki317/noctiluca
USER root
RUN apt-get update \
    && apt-get install -y --no-install-recommends build-essential \
    && rm -rf /var/lib/apt/lists/*
USER noctiluca
```

## Publish the events port

To send [events](../events.md) from the host, listen on all of the container's addresses, and publish the port only on the host's loopback:

```yaml
events:
  listen: 0.0.0.0:8790
  token:
    file: events-token
```

```sh
-p 127.0.0.1:8790:8790  # add to docker run
```

Other containers on the same Docker network can reach the port too.

## Upgrade

If the [release notes](https://github.com/motoki317/noctiluca/releases) change the config, keep a copy of the old one first. Then recreate the container. Recreating the container [stops the agent's running commands](../overview.md#shutdown-and-restart):

```sh
docker pull ghcr.io/motoki317/noctiluca
docker stop noctiluca && docker rm noctiluca
# then run your docker run -d command again
```

To roll back, restore your old config and run the image of an older release, such as `ghcr.io/motoki317/noctiluca:v1.2.3`.

To upgrade the model CLI, run `claude update`, `codex update`, `freehand update`, or `agy update` in a container shell.
