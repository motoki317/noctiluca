# MCP servers

Add the server to [`mcp_servers`](configuration.md#mcp-servers), log in once, and restart noctiluca:

```yaml
mcp_servers:
  - name: tracker
    url: https://tracker.example/mcp
```

```sh
noctiluca --config ~/.config/noctiluca/config.yaml mcp-login tracker
```

In Docker, log in with host networking because the login redirects to `127.0.0.1` in the container:

```sh
docker run --rm -it --network host -v ~/.config/noctiluca:/home/noctiluca \
  ghcr.io/motoki317/noctiluca noctiluca mcp-login tracker
```

If the login fails because the server does not allow dynamic client registration, [register your own client](reference/mcp-servers.md#your-own-oauth-client).

## Example: Gmail

Google's servers need your own client ([values](reference/mcp-servers.md#google-workspace)):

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
