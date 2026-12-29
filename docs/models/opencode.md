# OpenCode

noctiluca runs `opencode serve` through the [OpenCode](https://opencode.ai/docs/) API.

## Sign in

For [OpenCode Go](https://opencode.ai/docs/go/), create a [personal API key](https://opencode.ai/docs/console/api/#personal-api-keys) with **Expiration** set to **Never**. Set `OPENCODE_API_KEY` in noctiluca's environment. A saved OpenCode sign-in takes precedence over `OPENCODE_API_KEY`.

The [terms](https://opencode.ai/legal/terms-of-service) do not make clear whether Go permits unattended use. Do not use a [Claude subscription](https://code.claude.com/docs/en/legal-and-compliance) with OpenCode.

## Config

```yaml
model:
  type: opencode
  command:  # default: opencode serve
    - opencode
    - serve
  name: opencode-go/kimi-k3  # provider/model from `opencode models`
  workdir: /home/you/agent  # default: work/ next to the database
```

- `name` applies to new and resumed sessions. Omit it to let OpenCode choose.
- noctiluca appends `--stdio`, disables self-updates, and approves every permission request.
- A wrapper in `command` must keep the environment and file descriptor 3, which carries the session instructions.

## Known limits

- The API is experimental. noctiluca installs the tested version, 2.6.7. Other versions on `PATH` may not work.
- After a crash, OpenCode can receive the same input twice. If OpenCode received an input and noctiluca did not record that, noctiluca sends the input again so the agent can answer.
