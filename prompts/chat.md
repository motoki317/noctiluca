{{if .Direct}}DM with {{end}}{{.Where}} · {{if .Thread}}thread{{if .ThreadAt}} {{.ThreadAt}}{{end}}{{if .RootDeleted}} (root deleted){{else if .QuotedRoot}} {{.QuotedRoot}}{{end}}{{if .Broadcast}} (also sent to channel){{end}}{{else}}top level{{end}} | {{.Sender}}{{if .Owner}} (owner){{end}}{{if .Mentioned}} → you{{end}} | {{.Time}}
{{if .Edited}}{{if .Deleted}}Message deleted.{{else}}Message edited.{{end}}
{{end}}{{if .Reaction}}Reaction.
{{end}}{{if .LastReply}}Sent at {{.Time}}, before your reply at {{.LastReply}} in this {{if .ReplyInThread}}thread{{else}}conversation{{end}}.
{{end}}{{if .Location}}{{.Location}}
{{end}}
{{.Body}}
