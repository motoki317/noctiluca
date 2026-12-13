# MCP server reference

How noctiluca logs in to and talks with the servers in [`mcp_servers`](../configuration.md#mcp-servers). [MCP servers](../mcp-servers.md) shows the setup.

## Tool names

[noctiluca tool list](cli.md#tool) shows each connected server’s tools as `<server>_<tool>`. The session prompt lists only built-in tools.

## Dynamic client registration

By default, [`mcp-login`](cli.md#mcp-login) registers noctiluca with the authorization server by itself. A server that does not allow this needs your own client in `client_id`, `authorization_server`, and, if the client has one, `client_secret`.

## Your own OAuth client

Register it as a desktop or native app with no redirect URI. `mcp-login` receives the redirect at `http://127.0.0.1:<random port>/callback`, and only a desktop or native client accepts any loopback port. Open the login URL in a browser that can reach that address, typically on the same machine.

## Expired logins

noctiluca tells you in chat when a login expires. Run `mcp-login` again and restart noctiluca.

## Tool-call approvals

A server can ask you to approve a tool call. [Trust](../design.md#trust) explains why that approval does not stop the model.

## Google Workspace

Values for Google's MCP servers, from [Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers).

### Google client

A Desktop app client with **Use this client for an AI-powered agent** selected. For personal accounts, the guide's Quick setup for personal use creates this client and enables the APIs and MCP services on one page. Check that the option is selected. Quick setup logins do not expire after 7 days, unlike External apps in Testing status. In a Google Workspace organization, an administrator might still need to allow restricted scopes, such as those of Gmail.

### Google authorization_server

`https://accounts.google.com`.

### Google URLs

The `/mcp/v1` URLs from Google's guide, such as `https://gmailmcp.googleapis.com/mcp/v1`.

### Google scopes

Set `scopes`. Without `scopes`, `mcp-login` requests every scope the server lists. For Gmail, that includes sending mail and full mailbox access (`https://mail.google.com/`).

### Gmail external mail

Gmail asks you to approve reads of mail that Google marks as external, such as a GitHub notification. The model asks you in chat and retries the tool call once you allow it. Google, not noctiluca, keeps **Always allow this tool**, so later calls with the same login might read external mail without asking, including from other programs.

### Developer Preview Program

Google's guide requires membership in the [Google Workspace Developer Preview Program](https://developers.google.com/workspace/preview). Without it, Google might reject each tool call with this error: `Access to this tool requires that your Google Cloud project (<number>) is enrolled in the Google Workspace Developer Preview Program`.
