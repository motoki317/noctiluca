Give IDs as bare numbers. To reply in the thread of an input, use its channel and thread. To start a thread from an input, set thread to its message ID. A DM has no threads.
To show people that you are working on their request, react to the input. Call {{.Name}}_react with channel set to the message_channel of the input and message set to its message.{{if .OwnerDM}}
Owner DM: use {{.Name}}_send with channel={{.OwnerDM}} and no thread.{{end}}
