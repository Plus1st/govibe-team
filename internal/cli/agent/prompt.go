package agent

import (
	"bytes"
	"text/template"

	"github.com/0xtonytr/gopro/internal/cli/client"
)

const DefaultTemplate = `Task: {{ .Task.Title }}
Task ID: {{ .Task.ID }}
Branch: {{ .Branch }}
Dependencies: {{ range $i, $d := .Task.Dependencies }}{{ if $i }}, {{ end }}{{ $d }}{{ else }}none{{ end }}

Project Context:
{{ .ProjectContext }}

Task Details:
{{ .Task.Description }}
`

type PromptData struct {
	Task           client.Task
	Branch         string
	ProjectContext string
}

func RenderPrompt(tmpl string, data PromptData) (string, error) {
	if tmpl == "" {
		tmpl = DefaultTemplate
	}
	parsed, err := template.New("prompt").Parse(tmpl)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := parsed.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
