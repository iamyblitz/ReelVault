package transcribe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"reelvault/internal/domain"
)

type AssemblyAIClient struct {
	baseURL      string
	apiKey       string
	speechModel  string
	pollInterval time.Duration
	httpClient   *http.Client
}

type uploadResponse struct {
	UploadURL string `json:"upload_url"`
}

type transcriptCreateRequest struct {
	AudioURL     string   `json:"audio_url"`
	SpeechModels []string `json:"speech_models"`
}

type transcriptCreateResponse struct {
	ID string `json:"id"`
}

type transcriptStatusResponse struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Text         string `json:"text"`
	LanguageCode string `json:"language_code"`
	Error        string `json:"error"`
	Words        []struct {
		Text  string `json:"text"`
		Start int64  `json:"start"`
		End   int64  `json:"end"`
	} `json:"words"`
}

type Result struct {
	ProviderJobID string
	Text          string
	Segments      []domain.TranscriptSegment
	LanguageCode  string
}

func NewAssemblyAIClient(baseURL, apiKey, speechModel string, pollInterval time.Duration) *AssemblyAIClient {
	return &AssemblyAIClient{
		baseURL:      strings.TrimRight(baseURL, "/"),
		apiKey:       apiKey,
		speechModel:  strings.TrimSpace(speechModel),
		pollInterval: pollInterval,
		httpClient:   &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *AssemblyAIClient) TranscribeFile(ctx context.Context, path string) (Result, error) {
	uploadURL, err := c.upload(ctx, path)
	if err != nil {
		return Result{}, err
	}

	speechModel := c.speechModel
	if speechModel == "" {
		speechModel = "universal-2"
	}
	reqBody, err := json.Marshal(transcriptCreateRequest{
		AudioURL:     uploadURL,
		SpeechModels: []string{speechModel},
	})
	if err != nil {
		return Result{}, fmt.Errorf("marshal transcript request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v2/transcript", bytes.NewReader(reqBody))
	if err != nil {
		return Result{}, fmt.Errorf("create transcript request: %w", err)
	}
	req.Header.Set("Authorization", c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("assemblyai create transcript: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return Result{}, fmt.Errorf("assemblyai create transcript status %d: %s", resp.StatusCode, string(body))
	}

	var created transcriptCreateResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return Result{}, fmt.Errorf("decode transcript create response: %w", err)
	}
	if created.ID == "" {
		return Result{}, fmt.Errorf("assemblyai returned empty transcript id")
	}

	for {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(c.pollInterval):
		}

		status, err := c.getTranscript(ctx, created.ID)
		if err != nil {
			return Result{}, err
		}
		switch status.Status {
		case "completed":
			return Result{
				ProviderJobID: status.ID,
				Text:          strings.TrimSpace(status.Text),
				Segments:      wordsToSegments(status.Words),
				LanguageCode:  status.LanguageCode,
			}, nil
		case "error":
			return Result{}, fmt.Errorf("assemblyai transcription error: %s", status.Error)
		}
	}
}

func (c *AssemblyAIClient) upload(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open transcript source: %w", err)
	}
	defer file.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v2/upload", file)
	if err != nil {
		return "", fmt.Errorf("create upload request: %w", err)
	}
	req.Header.Set("Authorization", c.apiKey)
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("assemblyai upload: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("assemblyai upload status %d: %s", resp.StatusCode, string(body))
	}

	var payload uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode upload response: %w", err)
	}
	if payload.UploadURL == "" {
		return "", fmt.Errorf("assemblyai returned empty upload url")
	}
	return payload.UploadURL, nil
}

func (c *AssemblyAIClient) getTranscript(ctx context.Context, id string) (transcriptStatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v2/transcript/"+id, nil)
	if err != nil {
		return transcriptStatusResponse{}, fmt.Errorf("create transcript status request: %w", err)
	}
	req.Header.Set("Authorization", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return transcriptStatusResponse{}, fmt.Errorf("assemblyai transcript status: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return transcriptStatusResponse{}, fmt.Errorf("assemblyai transcript status %d: %s", resp.StatusCode, string(body))
	}

	var payload transcriptStatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return transcriptStatusResponse{}, fmt.Errorf("decode transcript status: %w", err)
	}
	return payload, nil
}

func wordsToSegments(words []struct {
	Text  string `json:"text"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}) []domain.TranscriptSegment {
	if len(words) == 0 {
		return nil
	}

	segments := make([]domain.TranscriptSegment, 0, len(words)/12+1)
	const segmentWordLimit = 12
	var current domain.TranscriptSegment
	var parts []string

	for idx, word := range words {
		if len(parts) == 0 {
			current.StartMS = word.Start
		}
		current.EndMS = word.End
		parts = append(parts, word.Text)

		if len(parts) >= segmentWordLimit || idx == len(words)-1 {
			current.Text = strings.Join(parts, " ")
			segments = append(segments, current)
			current = domain.TranscriptSegment{}
			parts = parts[:0]
		}
	}
	return segments
}
