# FreeHand

noctiluca runs `freehand -p` for each turn. You need [FreeHand](https://github.com/microsoft/FreeHand#install) 0.1.2 or newer.

## Give the agent its own home

FreeHand loads every MCP server in its home directory. A separate home keeps your own MCP servers out and shares only your rules and skills, if you have them:

```sh
mkdir -p ~/.config/noctiluca/freehand
cd ~/.config/noctiluca/freehand
ln -s ~/.freehand/AGENTS.md ~/.freehand/skills .
FREEHAND_HOME=$HOME/.config/noctiluca/freehand freehand login
```

In Docker, the container already has its own home, so skip these commands and only [log in](../service/docker.md#freehand).

## Config

```yaml
model:
  type: freehand
  command:  # default: freehand, without flags
    - env  # in Docker, start at freehand
    # ~ and $HOME do not expand
    - FREEHAND_HOME=/home/you/.config/noctiluca/freehand
    - freehand
    - --model
    - gpt-6.3-astra  # from `freehand models`
    - --effort
    - high
  workdir: /home/you/agent  # default: work/ next to the database
```

- noctiluca appends `--resume … -p - --json`.
- noctiluca puts the whole `command` in the system prompt, so that the agent can start FreeHand workers with the same model and effort. Keep secrets out of `command`.
- noctiluca passes `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` to the agent. A wrapper in `command` and FreeHand's [`shell_environment_policy`](https://github.com/microsoft/FreeHand/blob/main/docs/config.md#commands-trust-and-hooks) must keep them.
- Messages that arrive mid-turn wait for the next turn.
- If noctiluca [restarts](../overview.md#shutdown-and-restart) between turns, the agent's background work is lost without a notice.

## Terms

With a ChatGPT sign-in, FreeHand uses your plan under Section 3.1 of the [Sign in with ChatGPT Terms](https://openai.com/policies/sign-in-with-chatgpt-terms/). Section 3.1 states “Another user’s activity must not trigger requests to the authenticated user’s account.” and forbids “Using one user’s subscription to fulfill another user’s requests.” noctiluca does not enforce these terms. `trust` in your [platform's entry](../platforms/) controls who can start turns.
