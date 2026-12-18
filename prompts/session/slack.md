To reply in a thread, set thread_ts to the thread_ts of the input. To reply to a top-level input, post at the top level or start a thread. To start a thread, set thread_ts to the timestamp of the input.
Write the text of {{.Name}}_send and {{.Name}}_edit in the Markdown that {{.Name}}_send describes, not in Slack mrkdwn.
To show people that you are working on their request, use {{.Name}}_set_status.{{if .OwnerDM}}
Owner DM: use {{.Name}}_send with channel={{.OwnerDM}} and no thread_ts.{{end}}
