package ai

import (
	"fmt"
	"strings"

	"reelvault/internal/domain"
)

type RAGContextResult struct {
	Context string
	Sources []domain.RAGSearchResult
}

func BuildRAGContext(results []domain.RAGSearchResult, maxChars int) RAGContextResult {
	if maxChars <= 0 {
		maxChars = 12000
	}
	var builder strings.Builder
	included := make([]domain.RAGSearchResult, 0, len(results))
	for _, result := range results {
		block := buildRAGItemBlock(result)
		if strings.TrimSpace(block) == "" {
			continue
		}
		if builder.Len() > 0 {
			block = "\n\n" + block
		}
		if builder.Len()+len(block) > maxChars {
			remaining := maxChars - builder.Len()
			if remaining <= 80 {
				break
			}
			block = block[:remaining]
		}
		builder.WriteString(block)
		included = append(included, result)
		if builder.Len() >= maxChars {
			break
		}
	}
	return RAGContextResult{Context: strings.TrimSpace(builder.String()), Sources: included}
}

func buildRAGItemBlock(result domain.RAGSearchResult) string {
	item := result.Item
	parts := []string{
		fmt.Sprintf("Item ID: %s", item.ID),
		fmt.Sprintf("URL: %s", item.CanonicalURL),
	}
	if item.PlatformCaption != "" {
		parts = append(parts, "Caption: "+item.PlatformCaption)
	}
	if item.Summary != "" {
		parts = append(parts, "Summary: "+item.Summary)
	}
	if len(item.KeyPoints) > 0 {
		parts = append(parts, "Key points: "+strings.Join(item.KeyPoints, "; "))
	}
	if len(item.Topics) > 0 {
		parts = append(parts, "Topics: "+strings.Join(item.Topics, ", "))
	}
	if strings.TrimSpace(result.Notes) != "" {
		parts = append(parts, "User notes: "+strings.TrimSpace(result.Notes))
	}
	if strings.TrimSpace(result.TranscriptExcerpt) != "" {
		parts = append(parts, "Transcript excerpt: "+strings.TrimSpace(result.TranscriptExcerpt))
	}
	return WrapUntrustedContent("retrieved_reel_"+item.ID, strings.Join(parts, "\n"))
}
