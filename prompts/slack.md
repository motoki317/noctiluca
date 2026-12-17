To reply in a thread, pass its thread_ts. To a top-level input, reply at the top level, or start a thread by setting thread_ts to its timestamp.
Write {{.Name}}_send and {{.Name}}_edit text in the Markdown that {{.Name}}_send describes, not in the Slack mrkdwn that inputs and read tools show.
{{.Name}}_set_status shows people that you are on it.{{if .OwnerDM}}
Owner DM: use {{.Name}}_send with channel={{.OwnerDM}} and no thread_ts.{{end}}
