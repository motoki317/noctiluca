---
pageClass: prompt-reference
---

# Tool reference

These are the agent's built-in tools, with the descriptions that the model reads. A platform tool starts with the name of its `messaging` entry: with a Slack entry named `team`, `send` becomes `team_send`.

- **Main session**: the tool acts on the main session, even when a subagent calls it.
- **Read-only**: the tool changes nothing. Clients get this as a hint.

The tools of your [MCP servers](../mcp-servers.md) are not listed here, because each server describes its own.

<!-- tools -->
