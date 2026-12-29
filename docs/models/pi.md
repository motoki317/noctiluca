# Pi

noctiluca runs [Pi](https://pi.dev/) in RPC mode.

## Sign in

For [OpenCode Go](https://opencode.ai/go), set `OPENCODE_API_KEY` in noctiluca's environment and choose an `opencode-go/` model as below. The same key also works with OpenCode Zen, which charges per use.

Pi uses a saved sign-in for the provider before it checks the environment. See [Pi's provider list](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/providers.md#use-an-api-key-from-the-environment) for other keys. Do not use a [Claude subscription](https://code.claude.com/docs/en/legal-and-compliance) with Pi.

## Config

```yaml
model:
  type: pi
  command:  # default: pi, without flags
    - pi
    - --model
    - opencode-go/deepseek-v4-pro
  workdir: /home/you/agent  # default: work/ next to the database
```

- noctiluca appends `--mode rpc --session-id … --append-system-prompt /dev/fd/3`.
- Keep secrets out of `command`. noctiluca puts `command` in the system prompt so the agent can delegate with the same model.
- A wrapper in `command` must keep file descriptor 3, `NOCTILUCA_HUB_URL`, and `NOCTILUCA_HUB_BEARER`.

## Known limits

- We have tested Pi 1.12.0 with a local model (gpt-oss:20b), not with a hosted provider. A smaller model (qwen3.5:4b) did not send its replies.
- Pi does not guarantee that its RPC protocol will stay compatible, so a Pi update can break noctiluca.
- Pi does not report when background commands finish. Use `watch_create` for long jobs.
