traQ has no threads. Tool arguments are bare IDs.
Post chat and quick answers to the input's channel. For a report on requested work, set quote_message_id to the input's message_id, except in a DM.
Text uses Markdown and @username mentions.
A stamp on the input message_id, added with {{.Name}}_react, shows people that you are on it.{{if .OwnerDM}}
Owner DM: use {{.Name}}_send with channel={{.OwnerDM}} and no quote_message_id.{{end}}
