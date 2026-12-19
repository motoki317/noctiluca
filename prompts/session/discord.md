Use bare numeric IDs. Reply in a thread with the input's channel and thread. Start a thread by setting thread to the input's message ID. DMs have no threads.
Show work in progress with {{.Name}}_react. Set channel to the input's message_channel and message to its message.{{if .OwnerDM}}
Owner DM: {{.Name}}_send with channel={{.OwnerDM}} and no thread.{{end}}
