# MCP servers

The agent can use the tools of external MCP servers listed in `mcp_servers`.

## Add a server

Add the server to the config, log in once, and restart noctiluca:

```yaml
mcp_servers:
  - name: tracker
    url: https://tracker.example/mcp
```

::: code-group

```sh [Binary]
noctiluca --config ~/.config/noctiluca/config.yaml mcp-login tracker
```

```sh [Docker]
docker run --rm -it -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca noctiluca mcp-login tracker
```

:::

If the browser does not open automatically, open the URL that `mcp-login` prints. After you sign in, the browser redirects to `127.0.0.1`. If it cannot connect, as in Docker or on a remote host, copy the full URL from the address bar, paste it into the terminal running `mcp-login`, and press Enter.

`mcp-login` saves the login in the database. When a login expires, noctiluca tells you in chat. Run `mcp-login` again and restart noctiluca.

### Log in through the agent

If the agent started the login, send the failed redirect URL back to the agent in a private chat. With PKCE (S256), the code is useless without the verifier held by that `mcp-login` process.

`watch` has no interactive stdin and returns output only when the command exits. In Docker, the agent can create a private directory with `mktemp -d` and run this command with `watch` in that directory:

```sh
mkfifo redirect && noctiluca --config "$HOME/config.yaml" mcp-login tracker 0<>redirect >login-url
```

Opening the FIFO for reading and writing (`0<>`) lets the command start before the agent has a URL to write. Before starting `watch`, the agent can schedule a turn with `wake_at` to read `login-url` and send you the login link. When you reply, the agent writes the full URL to `redirect` as one line and removes the directory after login.

## Keys

| Key | Description |
|---|---|
| `name` | **Required.** Unique, 1 to 64 letters, digits, `.`, `_`, or `-`. noctiluca stores each login under its name, so two entries with the same `url` can log in to two accounts. |
| `url` | **Required.** HTTPS URL, or HTTP on a loopback host. No credentials or fragment. |
| `scopes` | OAuth scopes that `mcp-login` requests. Omit to request every scope the server lists. |
| `tools` | Tools to load. Omit to load all. The list hides tools from the agent, but it does not limit the agent's shell, which can read the stored login ([Trust](design.md#trust)). Limit what the login can do with `scopes`. |
| `client_id` | [Your own OAuth client](#your-own-oauth-client). |
| `client_secret` | The client's [secret](configuration.md#tokens). Requires `client_id`. Omit it if the client has none. |
| `authorization_server` | **Required** with `client_id`. Issuer URL of the authorization server. `mcp-login` stops if the server reports a different issuer. |

## Your own OAuth client

By default, `mcp-login` registers noctiluca with the authorization server by itself. If the server does not allow dynamic client registration, the login fails, and you need your own client.

Register it as a desktop or native app with no redirect URI. `mcp-login` receives the redirect at `http://127.0.0.1:<random port>/callback`, and only a desktop or native client accepts any loopback port.

## Example: Gmail

Google's MCP servers need your own client. Follow [Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers):

- Create a Desktop app client with **Use this client for an AI-powered agent** selected. For a personal account, the guide's Quick setup for personal use creates this client. Check that the option is selected.
- Use the `/mcp/v1` URL from the guide, and `https://accounts.google.com` as `authorization_server`.
- Set `scopes`. Without it, `mcp-login` requests every scope, which for Gmail includes sending mail and full mailbox access.

```yaml
mcp_servers:
  - name: gmail
    url: https://gmailmcp.googleapis.com/mcp/v1
    scopes:
      - SCOPE  # the scopes that you need, from Google's guide
    client_id: CLIENT_ID
    client_secret:
      file: gmail-client-secret
    authorization_server: https://accounts.google.com
```

Gmail asks you to approve reads of mail that Google marks as external, such as a GitHub notification. The model asks you in chat and retries once you allow it. Google keeps **Always allow this tool**, so later calls with the same login can read external mail without asking, including from other programs.
