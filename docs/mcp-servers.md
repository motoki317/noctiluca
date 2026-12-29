# MCP servers

The agent can use tools from remote MCP servers listed in `mcp_servers`. These servers log in with OAuth. Set up any other server, such as a local server or one that uses an API key, in the [model CLI](models/) itself.

## Add a server

1. Add the server to `config.yaml`:

   ```yaml
   mcp_servers:
     - name: tracker
       url: https://tracker.example/mcp
   ```

2. Log in:

   ::: code-group

   ```sh [Binary]
   noctiluca --config ~/.config/noctiluca/config.yaml \
     mcp-login tracker
   ```

   ```sh [Docker]
   docker run --rm -it --user "$(id -u):$(id -g)" -e HOME=/home/noctiluca \
     -v ~/.config/noctiluca:/home/noctiluca \
     ghcr.io/motoki317/noctiluca noctiluca mcp-login tracker
   ```

   :::

   Open the URL that the command prints. After you sign in, the browser redirects to a `127.0.0.1` page. If that page does not load (for example, in Docker or on a remote host), paste its full URL from the address bar into the terminal.

3. Restart noctiluca.

When a login expires, noctiluca notifies you in chat. Repeat steps 2 and 3. If a tool call fails because the login lacks a scope, add that scope to [`scopes`](#keys) first.

### Let the agent log in

If you do not have a terminal, the agent can run these commands in a new private directory with [`watch_create`](reference/tools.md#core-watch-create):

::: code-group

```sh [Binary]
mkfifo redirect
noctiluca --config ~/.config/noctiluca/config.yaml \
  mcp-login tracker 0<>redirect >login-url
```

```sh [Docker]
mkfifo redirect
noctiluca --config ~/config.yaml \
  mcp-login tracker 0<>redirect >login-url
```

:::

The agent sends you the URL written to `login-url`. Send the `127.0.0.1` URL back in a private chat, and the agent writes it to `redirect` as one line.

## Keys

```yaml
mcp_servers:
  - name: tracker  # required. The login is saved under this name
    url: https://tracker.example/mcp  # required
    scopes:  # default: every scope that the server lists
      - read
    # Only for a server that needs your own OAuth client.
    # client_id then requires authorization_server.
    client_id: CLIENT_ID
    client_secret:  # leave out if the client has none
      file: tracker-client-secret
    authorization_server: https://login.example
```

- `name` must be unique, with 1 to 64 letters, digits, `.`, `_`, or `-`. To use two accounts on one server, add two entries with the same `url`.
- `url` must use HTTPS, except on a loopback host.

## Your own OAuth client

If login fails because the server does not support dynamic client registration, register a desktop or native app OAuth client yourself. `mcp-login` receives the redirect at `http://127.0.0.1:<random port>/callback`.

### Example: Gmail

1. Create a client with [Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers). It must be a Desktop app with **Use this client for an AI-powered agent** selected.
2. Add the server with only the scopes that you need. Without `scopes`, `mcp-login` requests every scope, including sending mail and full mailbox access.

   ```yaml
   mcp_servers:
     - name: gmail
       url: https://gmailmcp.googleapis.com/mcp/v1
       scopes:
         - SCOPE  # from Google's guide
       client_id: CLIENT_ID
       client_secret:
         file: gmail-client-secret
       authorization_server: https://accounts.google.com
   ```

When Google asks you to approve reading external mail, the agent passes the question to you in chat. Choosing **Always allow this tool** turns off that prompt for every program that uses this login.
