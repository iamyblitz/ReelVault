package ingest

import "testing"

func TestNormalizeTikTokURL(t *testing.T) {
	ok := map[string]string{
		"https://www.tiktok.com/@cook/video/7234567890123456789":         "https://www.tiktok.com/@cook/video/7234567890123456789",
		"https://www.tiktok.com/@cook/video/7234567890123456789?lang=en": "https://www.tiktok.com/@cook/video/7234567890123456789",
		"https://tiktok.com/@user.name/video/123":                        "https://www.tiktok.com/@user.name/video/123",
	}
	for in, want := range ok {
		got, err := NormalizeTikTokURL(in)
		if err != nil {
			t.Errorf("NormalizeTikTokURL(%q) вернул ошибку: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("NormalizeTikTokURL(%q) = %q, хочу %q", in, got, want)
		}
	}
	bad := []string{
		"https://www.instagram.com/reel/ABC123/",
		"https://www.tiktok.com/@cook",
		"not a url",
	}
	for _, in := range bad {
		if _, err := NormalizeTikTokURL(in); err == nil {
			t.Errorf("NormalizeTikTokURL(%q) должен был вернуть ошибку", in)
		}
	}
}
