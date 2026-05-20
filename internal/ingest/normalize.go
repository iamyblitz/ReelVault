package ingest

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var reelIDPattern = regexp.MustCompile(`/reel/([A-Za-z0-9_-]+)`)

func ExtractInstagramURL(text string) (string, bool) {
	fields := strings.Fields(text)
	for _, field := range fields {
		parsed, err := url.Parse(field)
		if err != nil {
			continue
		}
		host := strings.ToLower(parsed.Host)
		if strings.Contains(host, "instagram.com") && reelIDPattern.MatchString(parsed.Path) {
			return field, true
		}
	}
	return "", false
}

func NormalizeInstagramURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}
	host := strings.ToLower(parsed.Host)
	if !strings.Contains(host, "instagram.com") {
		return "", fmt.Errorf("unsupported host")
	}
	match := reelIDPattern.FindStringSubmatch(parsed.Path)
	if len(match) != 2 {
		return "", fmt.Errorf("expected instagram reel url")
	}
	return "https://www.instagram.com/reel/" + match[1] + "/", nil
}
