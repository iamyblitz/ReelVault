package ingest

func ExtractAndNormalize(text string) (sourceURL, canonical, platform string, ok bool) {
	if url, found := ExtractInstagramURL(text); found {
		canonical, err := NormalizeInstagramURL(url)
		if err == nil {
			return url, canonical, "instagram", true
		}
	}
	if url, found := ExtractTikTokURL(text); found {
		canonical, err := NormalizeTikTokURL(url)
		if err == nil {
			return url, canonical, "tiktok", true
		}
	}
	return "", "", "", false
}
