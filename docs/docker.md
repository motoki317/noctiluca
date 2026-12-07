# Running noctiluca in Docker

These steps replace step 1, model CLI installation in step 2, and step 5 of [Running](running.md). The rest of step 2 and steps 3, 4, 6, and 7 still apply, with the exceptions under [Limits](#limits).

The image `ghcr.io/motoki317/noctiluca` contains noctiluca, Git, and CA certificates for `linux/amd64` and `linux/arm64`. Each release publishes the image under its version tag (such as `v1.2.3`) and as `latest`. To build the image locally from a clone, run `docker build -t ghcr.io/motoki317/noctiluca .`.

The image runs noctiluca as user `noctiluca` (UID 1000, GID 1000) with home and working directory `/home/noctiluca`.

## Add the model CLI

The base image includes no model CLI. Build your own image on top of `ghcr.io/motoki317/noctiluca`. This `Dockerfile` adds Claude Code with its official installer:

```dockerfile
FROM ghcr.io/motoki317/noctiluca
USER root
RUN apt-get update \
    && apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/*
# The installer writes to the home directory of root. Copy the CLI to a directory that user noctiluca can run.
RUN curl -fsSL https://claude.ai/install.sh | bash \
    && cp -L /root/.local/bin/claude /usr/local/bin/claude \
    && rm -rf /root/.local /root/.claude
USER noctiluca
```

For FreeHand, replace the last comment and `RUN` with these lines:

```dockerfile
# The installer writes to the home directory of root. Put FreeHand and its Python where user noctiluca can run them.
ENV UV_TOOL_DIR=/opt/uv/tools UV_TOOL_BIN_DIR=/usr/local/bin UV_PYTHON_INSTALL_DIR=/opt/uv/python
RUN curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh
```

Build the image (the examples below name it `my-noctiluca`):

```sh
docker build -t my-noctiluca .
```

**Alternative for Claude Code on Linux.** If you installed Claude Code with its native installer on a Linux host with the same CPU architecture, copy the binary into `.local/bin/claude` inside the host directory you mount as `/home/noctiluca` (such as `~/noctiluca` below). The container's `PATH` starts with `/home/noctiluca/.local/bin`:

```sh
mkdir -p ~/noctiluca/.local/bin
cp "$(readlink -f "$(command -v claude)")" ~/noctiluca/.local/bin/claude
```

Then use `ghcr.io/motoki317/noctiluca` in place of `my-noctiluca` below. Copy the binary again to update the CLI.

## Prepare the home directory

Create a host directory (such as `~/noctiluca`) to mount as `/home/noctiluca`. UID 1000 must own it and its files. If your UID is not 1000, run `sudo chown -R 1000:1000 ~/noctiluca` after placing the files. Mounting this directory preserves the config, database, memory directory, model working directory, and model CLI login across container replacements.

Place `config.yaml` (step 4 of [Running](running.md)) in this host directory. noctiluca reads `config.yaml` from `/home/noctiluca`, so relative paths resolve against `/home/noctiluca`.

For each token in `config.yaml`, use one of these:

- `{file: path}`: place a mode 0600 file in `~/noctiluca`.
- `{env: NAME}`: create a mode 0600 environment file on the host (such as `~/noctiluca.env`) with a `NAME=value` line per token, and pass `--env-file` when starting the container.

Log in to the model CLI once. The CLI stores its login in `/home/noctiluca`.

For Claude Code:

```sh
docker run --rm -it -v ~/noctiluca:/home/noctiluca my-noctiluca claude auth login
```

Open the printed URL in a browser, and paste the code if Claude Code asks for one.

For FreeHand with a ChatGPT sign-in, run with `--network host` and open the printed URL in a host browser. The browser redirects to `127.0.0.1:1455` in the container, which requires `--network host` (see **MCP login** under [Limits](#limits)):

```sh
docker run --rm -it --network host -v ~/noctiluca:/home/noctiluca my-noctiluca freehand login --no-browser
```

## Run

Start the container in the background and follow its log:

```sh
docker run -d --name noctiluca --init --restart unless-stopped -e TZ=Asia/Tokyo \
  -v ~/noctiluca:/home/noctiluca --env-file ~/noctiluca.env my-noctiluca
docker logs -f noctiluca
```

- `-e TZ=` sets the container time zone (default UTC) shown to the agent on each input. Replace `Asia/Tokyo` with your zone.
- Omit `--env-file ~/noctiluca.env` if every token comes from a file.
- `--init` runs an init process to reap exited processes. Without `--init`, noctiluca runs as PID 1 and processes left behind by the agent's commands remain as zombies.
- `--restart unless-stopped` restarts the container on exit and on Docker daemon startup, unless you stopped it with `docker stop noctiluca`.

After editing `config.yaml` or `owner/`, run `docker restart noctiluca`.

To upgrade noctiluca and the model CLI, rebuild without cache, remove the old container, and run `docker run -d` again:

```sh
docker build --pull --no-cache -t my-noctiluca .
docker stop noctiluca && docker rm noctiluca
```

If you copied the Claude binary from the host, run `docker pull ghcr.io/motoki317/noctiluca` instead of `docker build` (and recopy `claude` if you updated it on the host).

## Limits

- **Tools.** The agent can run only tools in the image: noctiluca, Git, the model CLI, and Debian base commands such as bash. Install any other tool the agent needs (such as `gh` or `jq`) in your own image. SSH memory backup requires `openssh-client` in the image and a key in `~/noctiluca/.ssh` (`/home/noctiluca/.ssh`).
- **Events.** `events.listen` must be `127.0.0.1:<port>` ([Events](events.md)), which is the container's loopback address, so `-p` cannot publish it. Run senders inside the container, or add `--network host` when starting `noctiluca`.
- **MCP login.** `noctiluca mcp-login` listens for the browser redirect on `127.0.0.1` on a random port. Run it with `--network host` and restart `noctiluca` afterward:

  ```sh
  docker run --rm -it --network host -v ~/noctiluca:/home/noctiluca my-noctiluca noctiluca mcp-login <name>
  docker restart noctiluca
  ```

  Pass `--env-file` to `mcp-login` if `client_secret` uses `{env: NAME}`.

`--network host` works on Docker Engine on Linux. Docker Desktop 4.34 and newer supports it after you sign in to a Docker account and enable **Enable host networking** under **Settings** > **Resources** > **Network**. It does not work with Enhanced Container Isolation ([Docker's guide](https://docs.docker.com/engine/network/drivers/host/)).
