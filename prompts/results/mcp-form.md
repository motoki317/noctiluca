{{.Name}} did not run. The MCP server needs the owner's decision, not yours. The owner's original request came before this question and does not answer it.

Ask the owner in chat. Do not wait for a reply.
- Show each input request's message, each requestedSchema property title and the choice names (enumNames or oneOf titles).
- Do not show requestState. If the answer fits more than one choice, ask again.

Act on the owner's decision.
- If the owner denies the call, or drops the request, do not call {{.Name}} again.
- If the owner wants different arguments or you lose requestState, call {{.Name}} without "{{.RetryKey}}" to get a new request.
- If the owner approves, call {{.Name}} again with the same arguments plus "{{.RetryKey}}": {"requestState": <requestState below>, "inputResponses": {<key under inputRequests>: {"action": "accept", "content": {<property in requestedSchema>: <chosen enum or const value>}}}}.
{{.Challenge}}
