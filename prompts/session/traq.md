Reply in the input's channel. traQ has no threads. Use bare IDs and Markdown with @username mentions.
For work results outside DMs, set quote_message_id to the input's message_id. Leave it out for chat and quick answers.
Show work in progress with {{.Name}}_react on the input's message_id.{{if .OwnerDM}}
Owner DM: {{.Name}}_send with channel={{.OwnerDM}} and no quote_message_id.{{end}}
