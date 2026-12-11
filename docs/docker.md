# Docker

The [Quickstart](quickstart.md) runs the image with `~/.config/noctiluca` mounted as its home directory. Everything that noctiluca and the model CLI write stays in that directory. [Docker image reference](reference/docker.md) explains the image and each flag.

## File ownership

The container runs as UID 1000. If your UID (`id -u`) is not 1000, run this command before the first `docker run`, and again after you write files in the directory:

```sh
sudo chown -R 1000:1000 ~/.config/noctiluca
```

## Add tools

Download tools, such as `gh` or `jq`, into `.local/bin` of the mounted directory, as the Quickstart does for Claude Code:

```sh
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca bash
```

If a tool needs `apt-get`, build your own image on top of the published one:

```dockerfile
FROM ghcr.io/motoki317/noctiluca
USER root
RUN apt-get update && apt-get install -y --no-install-recommends openssh-client \
    && rm -rf /var/lib/apt/lists/*
USER noctiluca
```

To back up memory over SSH, install `openssh-client` this way and put a key in `.ssh` of the mounted directory.

## Build the image from source

```sh
docker build -t ghcr.io/motoki317/noctiluca .
```
