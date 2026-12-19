2. Delete the followup of each task that ended or that an alarm or a watch will bring back. For each other followup below, take its next step if nothing blocks it.

{{if .Followups}}{{.Followups}}{{else}}No followups.{{end}}

Memory files, with sizes and local read dates:{{range .Files}}
- {{.Path}} — bytes: {{.Bytes}}{{if .Read}}, read {{.Read}}{{else}}, never read{{end}}{{end}}
