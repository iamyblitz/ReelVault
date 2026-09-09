package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"reelvault/internal/ai"
	"reelvault/internal/config"
	"reelvault/internal/downloader"
	"reelvault/internal/embed"
	"reelvault/internal/jobs"
	"reelvault/internal/media"
	"reelvault/internal/service"
	"reelvault/internal/store"
	"reelvault/internal/telegram"
	"reelvault/internal/transcribe"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pgStore, err := store.NewPostgresStore(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pgStore.Close()

	if err := pgStore.EnsureSchema(ctx); err != nil {
		log.Fatalf("ensure schema: %v", err)
	}

	var objectStorage *store.ObjectStorage
	if cfg.MediaRetentionMode != "none" {
		objectStorage, err = store.NewObjectStorage(cfg)
		if err != nil {
			log.Fatalf("init object storage: %v", err)
		}
		if err := objectStorage.EnsureBucket(ctx); err != nil {
			log.Fatalf("ensure bucket: %v", err)
		}
	}

	downloaderClient := downloader.New(cfg.YTDLPBin, cfg.MaxVideoDurationSec, cfg.MaxVideoSizeMB, cfg.YTDLPCookiesFile)
	mediaClient := media.New(cfg.FFMPEGBin)
	transcriber := transcribe.NewAssemblyAIClient(cfg.AssemblyAIBaseURL, cfg.AssemblyAIApiKey, cfg.AssemblyAISpeechModel, cfg.AssemblyAIPollInterval)
	embedder := embed.NewClient(cfg.EmbeddingsAPIURL, cfg.EmbeddingsAPIKey, cfg.EmbeddingsModel)
	llmClient := ai.NewChatClient(cfg.LLMAPIBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMTimeout)

	appService := service.New(cfg, pgStore, objectStorage, downloaderClient, mediaClient, transcriber, embedder, llmClient)
	telegramBot := telegram.NewBot(cfg.TelegramBotToken, appService)
	appService.SetNotifier(telegramBot)
	jobRunner := jobs.NewRunner(cfg.JobPollInterval, cfg.WorkerConcurrency, pgStore, appService)

	go jobRunner.Run(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/telegram/webhook/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/"+cfg.WebhookSecret) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if err := telegramBot.HandleWebhook(r.Context(), w, r); err != nil {
			log.Printf("telegram webhook error: %v", err)
		}
	})
	mux.HandleFunc("/jobs/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/retry") {
			http.NotFound(w, r)
			return
		}
		jobID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/jobs/"), "/retry")
		jobID = strings.Trim(jobID, "/")
		if jobID == "" {
			http.NotFound(w, r)
			return
		}
		if err := pgStore.RetryJob(r.Context(), jobID); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("retried"))
	})

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           loggingMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("server listening on %s", cfg.HTTPAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("server error: %v", err)
		os.Exit(1)
	}
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}
