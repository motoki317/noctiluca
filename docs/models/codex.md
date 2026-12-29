# Codex

noctiluca runs [Codex CLI](https://github.com/openai/codex#quickstart) in `app-server` mode. With the defaults, `type: codex` is the only setting you need under `model`.

## Sign in

- **ChatGPT Business or Enterprise:** Create an [access token](https://chatgpt.com/admin/access-tokens) and set `CODEX_ACCESS_TOKEN` in noctiluca's environment. Choose a lifetime of 7–90 days and replace the token before it expires.
- **Other plans:** Run `codex login` as the user that runs noctiluca. On a server without a browser, run `codex login --device-auth` instead. See [Codex authentication](https://learn.chatgpt.com/docs/auth).

## Config

```yaml
model:
  type: codex
  command:
    - codex
    - app-server
    - -c
    - model=gpt-6-sol
    - -c
    - model_reasoning_effort=xhigh
    - -c  # --yolo
    - approval_policy=never
    - -c
    - sandbox_mode=danger-full-access
  daybreak: true
  workdir: /home/you/agent  # default: work/ next to the database
```

::: warning
Before `app-server`, Codex silently ignores `-m`, `--yolo`, `-s`, and `-a`. Use `-c` as above.
:::

- The default `command` is `codex app-server -c approval_policy=never -c sandbox_mode=danger-full-access`. This gives the agent full access as the service user. The sandbox can block the network connection to noctiluca's tools. Even with a custom `command`, noctiluca approves every permission request from Codex.
- noctiluca runs `command` as written, without a shell or extra flags. A wrapper must pass `NOCTILUCA_HUB_URL` and `NOCTILUCA_HUB_BEARER` through to the agent's shell.
- `daybreak` is a boolean, off by default. Set it to `true` to request Daybreak on each turn. `-c daybreak=true` alone has no effect over `app-server`. Codex decides whether your account and model have access.
