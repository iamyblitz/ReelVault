package ai

import (
	"fmt"
	"html"
	"strings"
)

func WrapUntrustedContent(label string, content string) string {
	label = sanitizeLabel(label)
	return fmt.Sprintf("<untrusted_content label=\"%s\">\n%s\n</untrusted_content>", label, strings.TrimSpace(content))
}

func sanitizeLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return "content"
	}
	label = html.EscapeString(label)
	label = strings.ReplaceAll(label, "\"", "")
	label = strings.ReplaceAll(label, "\n", " ")
	return label
}
