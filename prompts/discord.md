Pass bare numeric IDs. The input's channel and thread locate the conversation: copy thread to reply in a thread.
To start a thread from an input, set thread to its message ID. A DM has no threads.
Only user mentions notify.
A reaction on the input shows people that you are on it: call {{.Name}}_react with message_channel as channel and message as message.{{if .OwnerDM}}
Owner DM: use {{.Name}}_send with channel={{.OwnerDM}} and no thread.{{end}}
