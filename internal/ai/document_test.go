package ai

import (
	"strings"
	"testing"
)

func TestBuildSearchDocumentWithEnrichment(t *testing.T) {
	document := BuildSearchDocument(SearchDocumentInput{
		ID:           "med_1",
		CanonicalURL: "https://instagram.com/reel/abc",
		Caption:      "breakfast",
		Summary:      "Quick breakfast ideas.",
		KeyPoints:    []string{"Use yogurt", "Add berries"},
		Topics:       []string{"recipes", "breakfast"},
		Notes:        "try this",
		Transcript:   "mix oats and yogurt",
	})

	for _, expected := range []string{"Summary:", "Quick breakfast ideas.", "Key points:", "recipes, breakfast", "Transcript:"} {
		if !strings.Contains(document, expected) {
			t.Fatalf("document missing %q:\n%s", expected, document)
		}
	}
}

func TestBuildSearchDocumentWithoutEnrichmentFallback(t *testing.T) {
	document := BuildSearchDocument(SearchDocumentInput{
		Caption:    "caption",
		Notes:      "note",
		Transcript: "transcript",
	})

	if strings.Contains(document, "Summary:") || strings.Contains(document, "Topics:") {
		t.Fatalf("fallback document should not use rich labels:\n%s", document)
	}
	if document != "caption\n\ntranscript\n\nnote" {
		t.Fatalf("unexpected fallback document: %q", document)
	}
}
