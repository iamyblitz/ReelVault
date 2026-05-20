package ingest

import "testing"

func TestNormalizeInstagramURL(t *testing.T) {
	t.Parallel()

	got, err := NormalizeInstagramURL("https://www.instagram.com/reel/CxYz-123_Ab/?igsh=abc")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if got != "https://www.instagram.com/reel/CxYz-123_Ab/" {
		t.Fatalf("unexpected normalized url: %q", got)
	}
}

func TestExtractInstagramURL(t *testing.T) {
	t.Parallel()

	url, ok := ExtractInstagramURL("hello check this https://instagram.com/reel/ABCdef123__/ and bye")
	if !ok {
		t.Fatalf("expected to extract url")
	}
	if url != "https://instagram.com/reel/ABCdef123__/" {
		t.Fatalf("unexpected url: %q", url)
	}
}

func TestNormalizeInstagramURLRejectsNonReel(t *testing.T) {
	t.Parallel()

	_, err := NormalizeInstagramURL("https://www.instagram.com/p/abc/")
	if err == nil {
		t.Fatalf("expected error for non-reel url")
	}
}
