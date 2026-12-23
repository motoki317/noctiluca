# FreeHand

## Requirements

FreeHand 0.1.2 or newer.

## Set up

Install FreeHand, give this instance its own home with links to your rules and skills, and log in. In Docker, the container already gives the instance its own home.

::: code-group

```sh [Binary]
curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh
mkdir ~/.config/noctiluca/freehand
ln -s ~/.freehand/AGENTS.md ~/.freehand/skills ~/.config/noctiluca/freehand/
FREEHAND_HOME=$HOME/.config/noctiluca/freehand freehand login
```

```sh [Docker]
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca ghcr.io/motoki317/noctiluca \
  bash -c 'curl -LsSf https://raw.githubusercontent.com/microsoft/FreeHand/main/install.sh | sh'
# The ChatGPT sign-in redirects to 127.0.0.1:1455 in the container, so log in with host networking.
docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca freehand login --no-browser
```

:::

Then set `model`. For the binary setup, replace `/home/you` with your home directory. In Docker, set only `type: freehand`.

```yaml
model:
  type: freehand
  command:
    - env
    - FREEHAND_HOME=/home/you/.config/noctiluca/freehand
    - freehand
```

[Model CLIs](index.md) explains the `model` keys that every CLI shares.

## Flags and environment

### FREEHAND_HOME

FreeHand's home directory (default `~/.freehand`). It holds FreeHand's login, rules (`AGENTS.md`), skills, and MCP servers. The agent gets every MCP server in `$FREEHAND_HOME/config.json`. Set `FREEHAND_HOME` with `env` in `model.command` or in noctiluca's environment. In Docker, the container's `~/.freehand` already belongs to the instance.

### --model and --effort {#model-and-effort}

Sets the model and the reasoning effort. Use a model name that `freehand models` prints and an effort that `freehand --help` lists. Without these flags, FreeHand uses its own defaults. Add them after `freehand` in `model.command`:

```yaml
model:
  type: freehand
  command:
    - env
    - FREEHAND_HOME=/home/you/.config/noctiluca/freehand
    - freehand
    - --model
    - gpt-6.3-astra
    - --effort
    - high
```

In Docker, leave out the `env` and `FREEHAND_HOME` items.

### shell_environment_policy

If you customize this FreeHand setting, preserve `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` in shells so the agent can call noctiluca's tools.

### model.command in the system prompt

noctiluca puts the whole `model.command` in the system prompt so the agent can call FreeHand from its shell. The FreeHand workers that the agent starts this way use the same model and effort. Keep API keys and other secrets in noctiluca's environment, not in `model.command`.

## How it works with noctiluca

- Messages that arrive mid-turn wait for the next turn, which takes them as one batch.
- FreeHand manages its own transcript, so noctiluca does not [compact](../overview.md#compaction) it.
- FreeHand does not report its background work. A [restart](../overview.md#shutdown-and-restart) between turns drops that work without notifying the agent.

## Terms

With a ChatGPT sign-in, FreeHand uses your plan under Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/). Section 3.1 states “Another user’s activity must not trigger requests to the authenticated user’s account.” and forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. [`trust`](../platforms/#trust) controls who can start turns.
