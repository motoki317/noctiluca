# agy

noctiluca runs `agy acp` on your Google AI plan. You need [agy](https://antigravity.google/docs/getting-started/?tab=cli) (Antigravity CLI) 1.5.25 or newer, and a personal Google account with a [Google AI Pro or Ultra plan](https://antigravity.google/docs/plans/).

## Give the agent its own directory

agy loads every MCP server in its directory, `~/.gemini`. A separate directory keeps your own MCP servers out and shares only your rules and skills, if you have them:

```sh
mkdir -p ~/.config/noctiluca/agy/config
cd ~/.config/noctiluca/agy/config
ln -s ~/.gemini/config/AGENTS.md ~/.gemini/config/skills .
agy acp --gemini-dir $HOME/.config/noctiluca/agy --login
```

agy still loads the MCP servers in `.agents/` of `workdir` and its parent directories, up to the root of the Git repository.

In Docker, the container already has its own directory, so skip these commands and only [log in](../service/docker.md#agy).

## Config

```yaml
model:
  type: agy
  command:  # default: agy acp
    - agy
    - acp  # required, right after agy. Flags go after it
    - --gemini-dir  # in Docker, leave out this flag and its path
    - /home/you/.config/noctiluca/agy  # ~ and $HOME do not expand
  name: gemini-4-hydrogen-low  # from `agy models`
  workdir: /home/you/agent  # default: work/ next to the database
```

- Without `name`, agy uses your account's default model.
- `acp` starts agy's [ACP server](https://antigravity.google/docs/ide/extensions/acp/), which noctiluca talks to. noctiluca appends `--process-per-session --add-dir …`.
- noctiluca approves every permission request from agy.
- noctiluca removes `GEMINI_API_KEY`, `GOOGLE_API_KEY`, and `AGY_ADC_AUTH` from the environment, so that turns use your plan.
- noctiluca passes `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` to the agent. A wrapper in `command` must keep them.
- If noctiluca [restarts](../overview.md#shutdown-and-restart) between turns, the agent's background work is lost without a notice.

## Terms

Google's [Antigravity terms](https://antigravity.google/terms) allow running agy behind another interface through ACP, but forbid sharing, pooling, or reselling individual entitlements across multiple users. noctiluca does not endorse uses that violate a provider's terms. `trust` in your [platform's entry](../platforms/) controls who can start turns.
