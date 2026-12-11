# MCP servers

Add the server to [`mcp_servers`](configuration.md#mcp-servers), log in once, and restart noctiluca:

```sh
noctiluca --config ~/.config/noctiluca/config.yaml mcp-login <name>
```

noctiluca tells you in chat when a login expires. Log in again and restart.

A server can ask you to approve a tool call. The model asks you in chat, but it can also answer in your place ([Trust](design.md#trust)).

## Servers without dynamic client registration

By default, `mcp-login` registers noctiluca with the authorization server by itself. If the server does not allow dynamic registration, register a client yourself and set `client_id`, `authorization_server`, and (if the client has one) `client_secret`.

Register the client as a desktop or native app with no redirect URI. `mcp-login` receives the redirect at `http://127.0.0.1:<random port>/callback`, and only a desktop or native client accepts any loopback port. Open the login URL in a browser that can reach that address, typically on the same machine.

In Docker, run `mcp-login` with [host networking](docker.md#host-networking). Add `--env-file` if the config reads `client_secret` with `env`:

```sh
docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca noctiluca mcp-login <name>
```

## Google Workspace

Google's MCP servers require a client that you register ([Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers)).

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

- Create a Desktop app client with **Use this client for an AI-powered agent** selected. For personal accounts, the guide's Quick setup for personal use creates this client and enables the APIs and MCP services on one page. Check that the option is selected. Quick setup logins do not expire after 7 days, unlike External apps in Testing status. In a Google Workspace organization, an administrator might still need to allow restricted scopes, such as those of Gmail.
- Set `scopes`. Without it, `mcp-login` requests every scope the server lists. For Gmail, that includes sending mail and full mailbox access (`https://mail.google.com/`).
- Use the `/mcp/v1` URLs from Google's guide.
- Gmail asks you to approve reads of mail that Google marks as external, such as a GitHub notification. The model asks you in chat and retries the tool call once you allow it. Google, not noctiluca, keeps **Always allow this tool**, so later calls with the same login might read external mail without asking, including from other programs.
- Google's guide requires membership in the [Google Workspace Developer Preview Program](https://developers.google.com/workspace/preview). Without it, Google might reject each tool call with this error: `Access to this tool requires that your Google Cloud project (<number>) is enrolled in the Google Workspace Developer Preview Program`.
