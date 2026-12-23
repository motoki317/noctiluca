# Claude Code

noctiluca runs `claude --print` on your Claude subscription. You need [Claude Code](https://code.claude.com/docs/en/setup) 2.1.316 or newer, [logged in](https://code.claude.com/docs/en/authentication).

```yaml
model:
  type: claude
  command:  # default: claude, without flags
    - claude
    - --strict-mcp-config  # keeps your own MCP servers and claude.ai connectors out
    - --permission-mode  # plan, dontAsk, and auto block actions that the agent needs
    - default
    - --model
    - opus
    - --effort
    - high
  workdir: /home/you/agent  # default: work/ next to the database
```

The agent shares the settings, rules, and skills in your `~/.claude`. For other flags, see the [CLI reference](https://code.claude.com/docs/en/cli-reference#cli-flags).

## What noctiluca changes

- noctiluca runs `command` without a shell, so `~` and `$HOME` do not expand, and appends these flags:

  ```sh
  --print --input-format stream-json --output-format stream-json --verbose \
    --include-partial-messages --replay-user-messages --permission-prompt-tool stdio \
    --resume … --append-system-prompt-file … --append-subagent-system-prompt …
  ```

- noctiluca removes `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, and `ANTHROPIC_BASE_URL` from the environment, so that turns use your subscription. For the same reason, do not add `--bare`, which skips the login.
- noctiluca passes `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` to the agent. A wrapper in `command` must keep them.
