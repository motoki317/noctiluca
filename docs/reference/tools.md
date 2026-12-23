---
pageClass: prompt-reference
---

# Tool reference

The agent runs `noctiluca tool list NAME` to read a tool's description and input schema. Each platform tool takes the configured messaging entry's name as a prefix. For example, with a Slack entry named `team`, `send` becomes `team_send`.

**Main session** means the tool acts on the main session or reports back to it, even when a subagent or a watched command calls it. **Read-only** is a hint to the client. Only adapters that support [compaction](../overview.md#compaction) register `session_compact`.

[External MCP servers](../mcp-servers.md) supply their own descriptions and schemas at runtime. Their tools appear in `noctiluca tool list` as `server_tool`, not in the session prompt. See [MCP form instructions](prompts.md#external-mcp-tools).

To see alarms, watches, and followups outside a session, use the [list commands](../configuration.md#database-path).

<!-- tools -->
