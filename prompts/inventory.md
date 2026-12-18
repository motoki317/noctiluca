Use file sizes and local read dates to guide memory upkeep:{{range .Files}}
- {{.Path}} — bytes: {{.Bytes}}{{if .Read}}, read {{.Read}}{{else}}, never read{{end}}{{end}}

{{if .Tasks}}{{.Tasks}}{{else}}No open tasks.{{end}}
