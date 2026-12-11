# Model CLIs

noctiluca drives Claude Code, FreeHand, or agy. Each setup below shares your rules and skills with the agent, but not your own MCP servers. [Model CLI reference](reference/model-clis.md) explains each flag.

## Claude Code

The [Quickstart](quickstart.md) sets up Claude Code with this `model` configuration:

```yaml
model:
  command:
    - claude
    - --strict-mcp-config
```

## FreeHand

Install FreeHand, give this instance its own home with links to your rules and skills, and log in:

```sh
curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh
mkdir ~/.config/noctiluca/freehand
ln -s ~/.freehand/AGENTS.md ~/.freehand/skills ~/.config/noctiluca/freehand/
FREEHAND_HOME=$HOME/.config/noctiluca/freehand freehand login
```

Then set `model`, replacing `/home/you` with your home directory:

```yaml
model:
  type: freehand
  command:
    - env
    - FREEHAND_HOME=/home/you/.config/noctiluca/freehand
    - freehand
```

In Docker, run the install in a container shell, skip the links, keep `type: freehand`, and omit `model.command`. Log in with host networking because the ChatGPT sign-in redirects to `127.0.0.1:1455` in the container:

```sh
docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca freehand login --no-browser
```

## agy

Install agy, create a separate `--gemini-dir` with links to your rules and skills, and log in with a personal Google account:

```sh
curl -fsSL https://antigravity.google/cli/install.sh | bash
mkdir -p ~/.config/noctiluca/agy/config
ln -s ~/.gemini/config/AGENTS.md ~/.gemini/config/skills ~/.config/noctiluca/agy/config/
agy acp --gemini-dir $HOME/.config/noctiluca/agy --login
```

Skip any link target that you do not have, and link other rule or skill paths under `~/.gemini` at the same relative path. Then set `model`, replacing `/home/you` with your home directory:

```yaml
model:
  type: agy
  command:
    - agy
    - acp
    - --gemini-dir
    - /home/you/.config/noctiluca/agy
    - --dangerously-skip-permissions
    - --disable-telemetry
  name: gemini-4-hydrogen-low
```

In Docker, run the install in a container shell, skip the links, remove `--gemini-dir` and its path from `model.command`, and log in with `agy acp --login` in the container shell.
