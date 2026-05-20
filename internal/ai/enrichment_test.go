package ai

import "testing"

func TestValidateReelEnrichmentNormal(t *testing.T) {
	got, err := ValidateReelEnrichment(ReelEnrichment{
		Summary:      "Useful reel",
		KeyPoints:    []string{"one", "two"},
		Topics:       []string{"AI"},
		ContentType:  ContentTypeEducational,
		Language:     LanguageEN,
		QualityScore: 0.8,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentType != ContentTypeEducational || got.Language != LanguageEN || got.QualityScore != 0.8 {
		t.Fatalf("unexpected validation result: %+v", got)
	}
}

func TestValidateReelEnrichmentTrimsAndClamps(t *testing.T) {
	got, err := ValidateReelEnrichment(ReelEnrichment{
		Summary:      "ok",
		KeyPoints:    []string{"1", "2", "3", "4", "5", "6"},
		Topics:       []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"},
		ContentType:  "bad",
		Language:     "bad",
		QualityScore: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.KeyPoints) != 5 || len(got.Topics) != 8 {
		t.Fatalf("lists were not capped: %+v", got)
	}
	if got.QualityScore != 1 || got.ContentType != ContentTypeOther || got.Language != LanguageOther {
		t.Fatalf("fallbacks were not applied: %+v", got)
	}
}

func TestValidateReelEnrichmentEmptySummary(t *testing.T) {
	if _, err := ValidateReelEnrichment(ReelEnrichment{}); err == nil {
		t.Fatal("expected empty summary error")
	}
}
