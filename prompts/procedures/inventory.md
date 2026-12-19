## Open tasks

Delete followups for tasks that ended or that an alarm or watch will bring back.
Take the next step on each remaining followup unless something blocks it.

{{if .Followups}}{{.Followups}}{{else}}No followups.{{end}}

Report each item that needs a person to act before work can continue.
- Use the item's conversation, or the owner DM if it has none.
- Read your last report there first. Repeat an item on the same day only if its state changed.

## Memory files

Sizes and local read dates:{{range .Files}}
- {{.Path}} — bytes: {{.Bytes}}{{if .Read}}, read {{.Read}}{{else}}, never read{{end}}{{end}}
