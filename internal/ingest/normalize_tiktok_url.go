package ingest

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var tiktokIDPattern = regexp.MustCompile(`/@([\w.]+)/video/(\d+)`)

func NormalizeTikTokURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}
	host := strings.ToLower(parsed.Host)
	if !strings.Contains(host, "tiktok.com") {
		return "", fmt.Errorf("unsupported host")
	}
	match := tiktokIDPattern.FindStringSubmatch(parsed.Path)

	if len(match) != 3 {
		return "", fmt.Errorf("expected tiktok reel url")
	}
	return "https://www.tiktok.com/@" + match[1] + "/video/" + match[2], nil

}

func ExtractTikTokURL(text string) (string, bool) {
	fields := strings.Fields(text)
	for _, field := range fields {
		parsed, err := url.Parse(field)
		if err != nil {
			continue
		}
		host := strings.ToLower(parsed.Host)
		if strings.Contains(host, "tiktok.com") && tiktokIDPattern.MatchString(parsed.Path) {
			return field, true
		}
	}
	return "", false
}
