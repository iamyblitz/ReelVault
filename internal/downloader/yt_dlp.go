package downloader

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type Client struct {
	binary         string
	maxDurationSec int
	maxSizeMB      int
}

type Metadata struct {
	Description string
	Uploader    string
	Timestamp   *time.Time
}

type Result struct {
	VideoPath string
	FileSize  int64
	Metadata  Metadata
}

type infoJSON struct {
	Description string `json:"description"`
	Uploader    string `json:"uploader"`
	Timestamp   int64  `json:"timestamp"`
}

func New(binary string, maxDurationSec, maxSizeMB int) *Client {
	return &Client{binary: binary, maxDurationSec: maxDurationSec, maxSizeMB: maxSizeMB}
}

func (c *Client) Download(ctx context.Context, mediaURL, dir string) (Result, error) {
	output := filepath.Join(dir, "source.%(ext)s")
	args := []string{
		"--no-playlist",
		"--write-info-json",
		"--output", output,
		"--match-filter", fmt.Sprintf("duration <= %d", c.maxDurationSec),
		"--max-filesize", fmt.Sprintf("%dM", c.maxSizeMB),
		mediaURL,
	}

	cmd := exec.CommandContext(ctx, c.binary, args...)
	outputBytes, err := cmd.CombinedOutput()
	if err != nil {
		return Result{}, fmt.Errorf("yt-dlp failed: %w: %s", err, string(outputBytes))
	}

	files, err := filepath.Glob(filepath.Join(dir, "source.*"))
	if err != nil {
		return Result{}, fmt.Errorf("glob source: %w", err)
	}

	var videoPath string
	var meta Metadata
	for _, file := range files {
		switch filepath.Ext(file) {
		case ".json":
			parsed, err := readInfoJSON(file)
			if err == nil {
				meta = parsed
			}
		default:
			videoPath = file
		}
	}
	if videoPath == "" {
		return Result{}, fmt.Errorf("downloaded file not found")
	}
	stat, err := os.Stat(videoPath)
	if err != nil {
		return Result{}, fmt.Errorf("stat video: %w", err)
	}
	return Result{
		VideoPath: videoPath,
		FileSize:  stat.Size(),
		Metadata:  meta,
	}, nil
}

func readInfoJSON(path string) (Metadata, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, err
	}
	var payload infoJSON
	if err := json.Unmarshal(bytes, &payload); err != nil {
		return Metadata{}, err
	}
	meta := Metadata{
		Description: payload.Description,
		Uploader:    payload.Uploader,
	}
	if payload.Timestamp > 0 {
		t := time.Unix(payload.Timestamp, 0).UTC()
		meta.Timestamp = &t
	}
	return meta, nil
}
