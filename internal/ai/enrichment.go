package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	ContentTypeTutorial      = "tutorial"
	ContentTypeOpinion       = "opinion"
	ContentTypeRecipe        = "recipe"
	ContentTypeFitness       = "fitness"
	ContentTypeEntertainment = "entertainment"
	ContentTypeEducational   = "educational"
	ContentTypeProductReview = "product_review"
	ContentTypeOther         = "other"

	LanguageRU    = "ru"
	LanguageEN    = "en"
	LanguageOther = "other"
)

type LLMClient interface {
	GenerateJSON(ctx context.Context, prompt string, schemaName string) ([]byte, error)
}

type ReelEnrichment struct {
	Summary      string   `json:"summary"`
	KeyPoints    []string `json:"key_points"`
	Topics       []string `json:"topics"`
	ContentType  string   `json:"content_type"`
	Language     string   `json:"language"`
	QualityScore float64  `json:"quality_score"`
}

type EnrichmentInput struct {
	Caption    string
	Transcript string
	Notes      string
}

func EnrichReel(ctx context.Context, client LLMClient, input EnrichmentInput) (ReelEnrichment, error) {
	if strings.TrimSpace(input.Caption+input.Transcript+input.Notes) == "" {
		return ReelEnrichment{}, fmt.Errorf("empty enrichment input")
	}
	prompt := BuildEnrichmentPrompt(input)
	payload, err := client.GenerateJSON(ctx, prompt, "reel_enrichment")
	if err != nil {
		return ReelEnrichment{}, err
	}
	enrichment, err := ParseAndValidateReelEnrichment(payload)
	if err == nil {
		return enrichment, nil
	}

	repairPrompt := BuildEnrichmentRepairPrompt(prompt, string(payload), err)
	repairedPayload, repairErr := client.GenerateJSON(ctx, repairPrompt, "reel_enrichment_repair")
	if repairErr != nil {
		return ReelEnrichment{}, fmt.Errorf("validate enrichment: %w; repair failed: %v", err, repairErr)
	}
	return ParseAndValidateReelEnrichment(repairedPayload)
}

func ParseAndValidateReelEnrichment(payload []byte) (ReelEnrichment, error) {
	var enrichment ReelEnrichment
	if err := json.Unmarshal(payload, &enrichment); err != nil {
		return ReelEnrichment{}, fmt.Errorf("decode enrichment json: %w", err)
	}
	return ValidateReelEnrichment(enrichment)
}

func ValidateReelEnrichment(enrichment ReelEnrichment) (ReelEnrichment, error) {
	enrichment.Summary = strings.TrimSpace(enrichment.Summary)
	if enrichment.Summary == "" {
		return ReelEnrichment{}, fmt.Errorf("summary is required")
	}
	enrichment.KeyPoints = cleanList(enrichment.KeyPoints, 5)
	enrichment.Topics = cleanList(enrichment.Topics, 8)
	enrichment.ContentType = normalizeContentType(enrichment.ContentType)
	enrichment.Language = normalizeLanguage(enrichment.Language)
	if enrichment.QualityScore < 0 {
		enrichment.QualityScore = 0
	}
	if enrichment.QualityScore > 1 {
		enrichment.QualityScore = 1
	}
	return enrichment, nil
}

func cleanList(values []string, limit int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, min(len(values), limit))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
		if len(out) == limit {
			break
		}
	}
	return out
}

func normalizeContentType(value string) string {
	switch strings.TrimSpace(strings.ToLower(value)) {
	case ContentTypeTutorial, ContentTypeOpinion, ContentTypeRecipe, ContentTypeFitness,
		ContentTypeEntertainment, ContentTypeEducational, ContentTypeProductReview:
		return strings.TrimSpace(strings.ToLower(value))
	default:
		return ContentTypeOther
	}
}

func normalizeLanguage(value string) string {
	switch strings.TrimSpace(strings.ToLower(value)) {
	case LanguageRU, LanguageEN:
		return strings.TrimSpace(strings.ToLower(value))
	default:
		return LanguageOther
	}
}
