package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv                 string
	HTTPAddr               string
	PublicBaseURL          string
	WebhookSecret          string
	TelegramBotToken       string
	DatabaseURL            string
	S3Endpoint             string
	S3AccessKey            string
	S3SecretKey            string
	S3Bucket               string
	S3UseSSL               bool
	S3Region               string
	MediaRetentionMode     string
	AssemblyAIApiKey       string
	AssemblyAIBaseURL      string
	AssemblyAISpeechModel  string
	AssemblyAIPollInterval time.Duration
	EmbeddingsAPIKey       string
	EmbeddingsAPIURL       string
	EmbeddingsModel        string
	LLMAPIBaseURL          string
	LLMAPIKey              string
	LLMModel               string
	LLMTimeout             time.Duration
	RAGTopK                int
	RAGMaxContextChars     int
	RAGAnswerMaxTokens     int
	YTDLPBin               string
	YTDLPCookiesFile       string
	FFMPEGBin              string
	WorkerConcurrency      int
	MaxVideoDurationSec    int
	MaxVideoSizeMB         int
	JobPollInterval        time.Duration
}

func Load() (Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return Config{}, err
	}

	cfg := Config{
		AppEnv:                env("APP_ENV", "development"),
		HTTPAddr:              env("HTTP_ADDR", ":8080"),
		PublicBaseURL:         env("PUBLIC_BASE_URL", ""),
		WebhookSecret:         env("WEBHOOK_SECRET", ""),
		TelegramBotToken:      env("TELEGRAM_BOT_TOKEN", ""),
		DatabaseURL:           env("DATABASE_URL", ""),
		S3Endpoint:            env("S3_ENDPOINT", ""),
		S3AccessKey:           env("S3_ACCESS_KEY", ""),
		S3SecretKey:           env("S3_SECRET_KEY", ""),
		S3Bucket:              env("S3_BUCKET", ""),
		S3UseSSL:              envBool("S3_USE_SSL", false),
		S3Region:              env("S3_REGION", "us-east-1"),
		MediaRetentionMode:    env("MEDIA_RETENTION_MODE", "all"),
		AssemblyAIApiKey:      env("ASSEMBLYAI_API_KEY", ""),
		AssemblyAIBaseURL:     env("ASSEMBLYAI_BASE_URL", "https://api.assemblyai.com"),
		AssemblyAISpeechModel: env("ASSEMBLYAI_SPEECH_MODEL", "universal-2"),
		EmbeddingsAPIKey:      env("EMBEDDINGS_API_KEY", ""),
		EmbeddingsAPIURL:      env("EMBEDDINGS_API_URL", "http://localhost:11434/v1/embeddings"),
		EmbeddingsModel:       env("EMBEDDINGS_MODEL", "nomic-embed-text"),
		LLMAPIBaseURL:         env("LLM_API_BASE_URL", "https://api.openai.com/v1"),
		LLMAPIKey:             env("LLM_API_KEY", ""),
		LLMModel:              env("LLM_MODEL", "gpt-4o-mini"),
		RAGTopK:               envInt("RAG_TOP_K", 5),
		RAGMaxContextChars:    envInt("RAG_MAX_CONTEXT_CHARS", 12000),
		RAGAnswerMaxTokens:    envInt("RAG_ANSWER_MAX_TOKENS", 700),
		YTDLPBin:              env("YT_DLP_BIN", "yt-dlp"),
		YTDLPCookiesFile:      env("YT_DLP_COOKIES_FILE", ""),
		FFMPEGBin:             env("FFMPEG_BIN", "ffmpeg"),
		WorkerConcurrency:     envInt("WORKER_CONCURRENCY", 1),
		MaxVideoDurationSec:   envInt("MAX_VIDEO_DURATION", 180),
		MaxVideoSizeMB:        envInt("MAX_VIDEO_SIZE_MB", 150),
	}

	var err error
	cfg.JobPollInterval, err = envDuration("JOB_POLL_INTERVAL", 3*time.Second)
	if err != nil {
		return Config{}, fmt.Errorf("JOB_POLL_INTERVAL: %w", err)
	}
	cfg.AssemblyAIPollInterval, err = envDuration("ASSEMBLYAI_POLL_INTERVAL", 5*time.Second)
	if err != nil {
		return Config{}, fmt.Errorf("ASSEMBLYAI_POLL_INTERVAL: %w", err)
	}
	cfg.LLMTimeout = time.Duration(envInt("LLM_TIMEOUT_SECONDS", 45)) * time.Second

	if cfg.TelegramBotToken == "" {
		return Config{}, fmt.Errorf("TELEGRAM_BOT_TOKEN is required")
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.MediaRetentionMode != "none" && cfg.MediaRetentionMode != "audio" && cfg.MediaRetentionMode != "all" {
		return Config{}, fmt.Errorf("MEDIA_RETENTION_MODE must be one of: none, audio, all")
	}
	if cfg.MediaRetentionMode != "none" && (cfg.S3Endpoint == "" || cfg.S3Bucket == "") {
		return Config{}, fmt.Errorf("S3 endpoint and bucket are required")
	}
	if cfg.AssemblyAIApiKey == "" {
		return Config{}, fmt.Errorf("ASSEMBLYAI_API_KEY is required")
	}
	if cfg.WebhookSecret == "" {
		return Config{}, fmt.Errorf("WEBHOOK_SECRET is required")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func loadDotEnv(path string) error {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s:%d: expected KEY=VALUE", path, lineNumber)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" {
			return fmt.Errorf("%s:%d: empty key", path, lineNumber)
		}
		value = strings.Trim(value, `"'`)
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	return time.ParseDuration(value)
}
