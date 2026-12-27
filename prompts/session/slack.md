In a DM, post in the DM itself, without thread_ts, also when the input comes from a thread or names one. In a channel, answer a top-level input where people would: in the channel itself, without thread_ts, for conversation, or in a new thread, with thread_ts set to the input's timestamp, for work or a long exchange. Answer an input from a channel's thread in that thread, with its thread_ts.
Use the Markdown described by {{.Name}}_send for both {{.Name}}_send and {{.Name}}_edit, not Slack mrkdwn.
Show work in progress with {{.Name}}_set_status.{{if .OwnerDM}}
Owner DM: {{.Name}}_send with channel={{.OwnerDM}} and no thread_ts.{{end}}
