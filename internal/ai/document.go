package ai

import (
	"fmt"
	"strings"
)

type SearchDocumentInput struct {
	ID           string
	CanonicalURL string
	Caption      string
	Summary      string
	KeyPoints    []string
	Topics       []string
	Notes        string
	Transcript   string
}

func BuildSearchDocument(input SearchDocumentInput) string {
	hasEnrichment := strings.TrimSpace(input.Summary) != "" || len(input.KeyPoints) > 0 || len(input.Topics) > 0
	if !hasEnrichment {
		return strings.TrimSpace(strings.Join(nonEmpty(input.Caption, input.Transcript, input.Notes), "\n\n"))
	}

	var sections []string
	if strings.TrimSpace(input.ID) != "" || strings.TrimSpace(input.CanonicalURL) != "" {
		sections = append(sections, "Title/URL:\n"+strings.TrimSpace(strings.Join(nonEmpty(input.ID, input.CanonicalURL), "\n")))
	}
	if strings.TrimSpace(input.Caption) != "" {
		sections = append(sections, "Caption:\n"+strings.TrimSpace(input.Caption))
	}
	if strings.TrimSpace(input.Summary) != "" {
		sections = append(sections, "Summary:\n"+strings.TrimSpace(input.Summary))
	}
	if len(input.KeyPoints) > 0 {
		sections = append(sections, "Key points:\n"+formatBullets(input.KeyPoints))
	}
	if len(input.Topics) > 0 {
		sections = append(sections, "Topics:\n"+strings.Join(input.Topics, ", "))
	}
	if strings.TrimSpace(input.Notes) != "" {
		sections = append(sections, "User notes:\n"+strings.TrimSpace(input.Notes))
	}
	if strings.TrimSpace(input.Transcript) != "" {
		sections = append(sections, "Transcript:\n"+strings.TrimSpace(input.Transcript))
	}
	return strings.TrimSpace(strings.Join(sections, "\n\n"))
}

func formatBullets(values []string) string {
	lines := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			lines = append(lines, fmt.Sprintf("- %s", value))
		}
	}
	return strings.Join(lines, "\n")
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}
