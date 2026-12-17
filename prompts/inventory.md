Memory files (last read in local time):{{range .}}
- {{.Path}} — bytes: {{.Bytes}}{{if .Entries}}, entries: {{.Entries}}{{end}}{{if .Read}}, read {{.Read}}{{else}}, never read{{end}}{{end}}
