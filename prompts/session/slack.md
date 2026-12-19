Reply in a thread with the input's thread_ts. For a top-level input, reply at the top level or start a thread with thread_ts set to the input's timestamp.
Use the Markdown described by {{.Name}}_send for both {{.Name}}_send and {{.Name}}_edit, not Slack mrkdwn.
Show work in progress with {{.Name}}_set_status.{{if .OwnerDM}}
Owner DM: {{.Name}}_send with channel={{.OwnerDM}} and no thread_ts.{{end}}
