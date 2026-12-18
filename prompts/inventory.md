Memory files, with sizes and local read dates:{{range .Files}}
- {{.Path}} — bytes: {{.Bytes}}{{if .Read}}, read {{.Read}}{{else}}, never read{{end}}{{end}}

{{if .Tasks}}{{.Tasks}}{{else}}No open tasks.{{end}}
