# Claude Code

noctiluca runs `claude --print` on your Claude subscription. You need [Claude Code](https://code.claude.com/docs/en/setup) 2.1.316 or newer.

## Sign in

On your own machine, `claude auth login` is enough. For a server or a container, use a token, which is valid for one year:

1. Run `claude setup-token` on any machine, and open the URL that it prints.
2. Set `CLAUDE_CODE_OAUTH_TOKEN=<token>` in noctiluca's environment, for example in the [environment file](../service/docker.md#environment).

::: warning
Unset `ANTHROPIC_API_KEY` and `ANTHROPIC_AUTH_TOKEN` to use your subscription. Claude Code [prefers them](https://code.claude.com/docs/en/authentication#authentication-precedence) over the token and the login, and an API key bills you per use.
:::

## Config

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
- Do not add `--bare`. It ignores the token and the login.
- noctiluca passes `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` to the agent, and the system prompt as file descriptor 3. A wrapper in `command` must keep them.
