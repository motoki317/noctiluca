# Docker

## Run

```sh
docker run -d --name noctiluca --restart unless-stopped -e TZ=Asia/Tokyo \
  -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca
docker logs -f noctiluca
```

- `-v ~/.config/noctiluca:/home/noctiluca` mounts the noctiluca directory as the [home directory](#home-directory). The image runs `noctiluca run` with `/home/noctiluca/config.yaml`.
- `--restart unless-stopped` restarts the container when it exits and when the Docker daemon starts, unless you stopped it with `docker stop`.
- `-e TZ` sets the time zone that the agent sees on each input. The default is UTC.
- Add `--env-file ~/.config/noctiluca/environment` to pass environment variables, such as the tokens that the config reads with `env`, one unquoted `NAME=value` line each.

After you edit `config.yaml` or `owner/`, run `docker restart noctiluca`.

The image `ghcr.io/motoki317/noctiluca` is published for `linux/amd64` and `linux/arm64`, as `latest` and as each release's version tag, such as `v1.2.3`. It contains noctiluca, tini, Git, curl, CA certificates, and the Debian base commands.

## Home directory

The container keeps everything that must survive an upgrade in its home directory, `/home/noctiluca`, which is `~/.config/noctiluca` on the host. Back up this directory as a whole.

| Path | Contents |
|---|---|
| `config.yaml`, token files, `environment` | noctiluca's config and tokens |
| `noctiluca.db` | noctiluca's database, including messages and `mcp-login` logins |
| `memory/` | The agent's memory, a Git repository |
| `work/` | The model's working directory |
| `.local/bin/` | The model CLI, mise, and other commands, first on the container's `PATH` |
| `.claude/`, `.claude.json` | Claude Code's login and settings |
| `.freehand/` | FreeHand's login and settings |
| `.gemini/` | agy's login and settings |
| `.config/mise/`, `.local/share/mise/` | Tools installed with mise |
| `.gitconfig`, `.git-credentials` | Git settings and the HTTPS token |

Unless a section specifies the host, run its commands in a container shell:

```sh
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca bash
```

## File ownership

The container runs as the user `noctiluca`, UID 1000, which must own the mounted directory and its files. If your UID (`id -u`) is not 1000, run this on the host before the first `docker run`, and again after you write files in the directory:

```sh
sudo chown -R 1000:1000 ~/.config/noctiluca
```

## Log in to the model CLI

### Claude Code

A login from the Quickstart's `claude auth login` can expire. For a long-running container, create a token that is valid for one year:

1. Run `claude setup-token` in a container shell, open the URL that it prints, and paste the code back.
2. Save the token on the host:

   ```sh
   cd ~/.config/noctiluca
   (umask 077; read -rp 'Claude token: ' t && echo "CLAUDE_CODE_OAUTH_TOKEN=$t" >> environment)
   ```

3. Add `--env-file ~/.config/noctiluca/environment` to `docker run`.
4. Create a new token before the year ends.

### FreeHand

The ChatGPT sign-in redirects the browser to `127.0.0.1:1455`, where `freehand login` listens on the container's own loopback address. `-p` cannot publish that address, so log in with `--network host`, as [FreeHand](../models/freehand.md#set-up) shows. `--network host` works on Docker Engine on Linux. Docker Desktop needs a setting ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).

Without host networking, copy the login from a machine where FreeHand is logged in. On the host:

```sh
mkdir -p ~/.config/noctiluca/.freehand
cp ~/.freehand/auth.json ~/.config/noctiluca/.freehand/
```

### agy and MCP servers

Run agy's install and login in a container shell, as [agy](../models/agy.md#set-up) shows. For [`mcp-login`](../mcp-servers.md#add-a-server), paste the failed redirect URL into the terminal.

## Memory over HTTPS

The agent pushes `memory` after each commit, so Git must push without a prompt ([Back up to a Git remote](../memory.md#back-up-to-a-git-remote)). Turn on Git's credential store once in a container shell:

```sh
git config --global credential.helper store
```

noctiluca creates a new repository in [`memory.dir`](../memory.md#memory-dir), `memory` by default, only when it has no `.git`. Clone an existing repository before the first start, or stop noctiluca and move its `memory` aside first. Also stop the instance that used the repository before, because each instance overwrites the remote with its own history.

Connect `memory` to a private repository in a container shell:

::: code-group

```sh [New repository]
cd memory
git remote add origin https://github.com/you/memory.git
git push -u origin HEAD
```

```sh [Existing repository]
git clone https://github.com/you/memory.git memory
```

:::

Git asks for a username and password. On GitHub, enter your username and a fine-grained personal access token with read and write access to the repository's contents. Git saves both in `.git-credentials`, and later pushes reuse them.

## Add tools

Install the tools that the agent needs, such as `gh` or `jq`, with [mise](https://mise.jdx.dev/) in a container shell. mise and its tools live in the home directory:

```sh
curl -fsSL https://mise.run | sh
mise use -g gh jq
```

To put mise's shims on the agent's `PATH`, add this line to `environment` on the host and pass `--env-file ~/.config/noctiluca/environment` to `docker run`:

```sh
echo 'PATH=/home/noctiluca/.local/share/mise/shims:/home/noctiluca/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin' >> ~/.config/noctiluca/environment
```

The agent can then add tools itself with `mise use -g`.

If a tool needs `apt-get`, build your own image on top of the published one. For example, to install a C compiler:

```dockerfile
FROM ghcr.io/motoki317/noctiluca
USER root
RUN apt-get update && apt-get install -y --no-install-recommends build-essential \
    && rm -rf /var/lib/apt/lists/*
USER noctiluca
```

## Publish the events port

To send [events](../events.md) from the Docker host, set `events.listen` to `0.0.0.0:8790` in `config.yaml` and add `-p 127.0.0.1:8790:8790` before the image name in `docker run`. This publishes the port only on the host's loopback address. Other containers on the same network can still reach the listener directly.

## Upgrade

Pull the image and recreate the container:

```sh
docker pull ghcr.io/motoki317/noctiluca
docker rm -f noctiluca
# then run the docker run -d command above again
```

To upgrade a model CLI, run `claude update`, `freehand update`, or `agy update` in a container shell.
