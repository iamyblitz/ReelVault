package media

import (
	"context"
	"fmt"
	"os/exec"
)

type Client struct {
	binary string
}

func New(binary string) *Client {
	return &Client{binary: binary}
}

func (c *Client) ConvertToPCM16K(ctx context.Context, inputPath, outputPath string) error {
	args := []string{
		"-y",
		"-i", inputPath,
		"-ac", "1",
		"-ar", "16000",
		"-f", "wav",
		outputPath,
	}
	cmd := exec.CommandContext(ctx, c.binary, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg failed: %w: %s", err, string(output))
	}
	return nil
}
