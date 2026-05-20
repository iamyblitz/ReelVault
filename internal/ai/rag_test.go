package ai

import (
	"strings"
	"testing"

	"reelvault/internal/domain"
)

func TestBuildRAGContextLimitsLengthAndIncludesIDs(t *testing.T) {
	results := []domain.RAGSearchResult{
		{
			Item: domain.MediaItem{
				ID:           "med_1",
				CanonicalURL: "https://instagram.com/reel/1",
				Summary:      strings.Repeat("a", 500),
			},
			TranscriptExcerpt: strings.Repeat("b", 500),
		},
	}

	got := BuildRAGContext(results, 260)
	if len(got.Context) > 260 {
		t.Fatalf("context exceeded limit: %d", len(got.Context))
	}
	if !strings.Contains(got.Context, "med_1") {
		t.Fatalf("context missing item id: %s", got.Context)
	}
	if len(got.Sources) != 1 {
		t.Fatalf("expected one source, got %d", len(got.Sources))
	}
}

func TestBuildRAGContextEmptyResults(t *testing.T) {
	got := BuildRAGContext(nil, 12000)
	if got.Context != "" || len(got.Sources) != 0 {
		t.Fatalf("unexpected empty context result: %+v", got)
	}
}
