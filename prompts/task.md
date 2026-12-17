Task {{.Name}} | system | {{.Time}}{{if .Workdir}}
workdir: {{.Workdir}}{{end}}

{{.Body}}
