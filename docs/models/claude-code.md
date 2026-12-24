# Claude Code

noctiluca runs `claude --print` on your Claude subscription. You need [Claude Code](https://code.claude.com/docs/en/setup) 2.1.316 or newer, [logged in](https://code.claude.com/docs/en/authentication).

```yaml
model:
  type: claude
  command:  # default: claude, without flags
    - claude
    - --strict-mcp-config  # without your MCP servers and connectors
    # plan, dontAsk, and auto block actions that the agent needs
    - --permission-mode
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
  --print --verbose --resume … \
    --input-format stream-json --output-format stream-json \
    --include-partial-messages --replay-user-messages \
    --permission-prompt-tool stdio \
    --append-subagent-system-prompt … \
    --append-system-prompt-file /dev/fd/3
  ```

- noctiluca approves every permission request from Claude Code.
- noctiluca removes `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, and `ANTHROPIC_BASE_URL` from the environment, so that turns use your subscription. For the same reason, do not add `--bare`, which skips the login.
- noctiluca passes `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` to the agent, and the system prompt as file descriptor 3. A wrapper in `command` must keep them.
