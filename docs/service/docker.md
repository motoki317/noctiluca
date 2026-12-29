# Docker

The container uses `~/.config/noctiluca` as its home. It runs with your user ID so that you can edit the files. Replacing the container keeps the model CLI, logins, sessions, and memory.

## Run

Prepare `config.yaml` and `environment` as in the [Quickstart](../quickstart.md). If the model CLI needs a login, [sign in](#sign-in) before the first start.

```sh
docker run -d --name noctiluca --restart unless-stopped \
  --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca --env-file ~/.config/noctiluca/environment \
  ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

After you edit `config.yaml` or the [`owner/` files](../memory.md#tell-the-agent-who-it-is-and-who-you-are), run `docker restart noctiluca`.

### Environment variables {#environment}

In `~/.config/noctiluca/environment` (mode 0600), write one unquoted `NAME=value` per line. For example, set the [Claude Code token](../models/claude-code.md#sign-in) or `TZ=Asia/Tokyo` (default UTC). Docker reads the file only when it creates a container, so [recreate the container](#upgrade) after you edit it.

## Sign in

For [Claude Code](../models/claude-code.md#sign-in), [OpenCode](../models/opencode.md#sign-in), [Pi](../models/pi.md#sign-in), and [Codex](../models/codex.md#sign-in) on a Business or Enterprise plan, add only a token to the [environment file](#environment).

For any other sign-in, install the CLI that `config.yaml` names, and then log in. Do both once, before the first start:

```sh
docker run --rm -it --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca noctiluca install
```

### Codex

```sh
docker run --rm -it --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca codex login --device-auth
```

### FreeHand

```sh
docker run --rm -it --network host --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca freehand login --no-browser
```

The login listens on `127.0.0.1:1455` inside the container. Docker Desktop requires [a setting](https://docs.docker.com/engine/network/drivers/host/) for `--network host`.

### agy

```sh
docker run --rm -it --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca agy acp --login
```

## Open a container shell {#container-shell}

```sh
docker run --rm -it --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
  -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca bash
```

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

To update the model CLI, run `noctiluca install` in a container shell.
