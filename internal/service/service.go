
package service

import (
	"context"
	"fmt"
	"log"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"reelvault/internal/ai"
	"reelvault/internal/config"
	"reelvault/internal/domain"
	"reelvault/internal/downloader"
	"reelvault/internal/embed"
	"reelvault/internal/ingest"
	"reelvault/internal/media"
	"reelvault/internal/store"
	"reelvault/internal/transcribe"
)

const startMessage = `Привет! Я сохраняю Instagram Reels и TikTok в твою личную базу знаний.

Отправь мне ссылку на Reel или TikTok-видео — скачаю, расшифрую речь и сделаю AI-описание.

Команды:
/find <запрос> — поиск по смыслу в твоей коллекции
/recent — последние сохранённые
/item <id> — подробности о ролике
/note <id> <текст> — добавить заметку к ролику
/tags — список твоих хештегов
/tag <хештег> — ролики по хештегу
/retry <id> — повторно обработать ролик, если он не обработался`

// Notifier sends a text message to a user's Telegram chat. Implemented by
// *telegram.Bot; defined here (rather than imported) so this package does
// not depend on the telegram package.
type Notifier interface {
	Notify(ctx context.Context, telegramUserID int64, text string) error
}

type Service struct {
	cfg         config.Config
	store       *store.PostgresStore
	storage     *store.ObjectStorage
	downloader  *downloader.Client
	media       *media.Client
	transcriber *transcribe.AssemblyAIClient
	embedder    *embed.Client
	llm         ai.LLMClient
	notifier    Notifier
}

func New(cfg config.Config, pgStore *store.PostgresStore, objectStorage *store.ObjectStorage, downloaderClient *downloader.Client, mediaClient *media.Client, transcriber *transcribe.AssemblyAIClient, embedder *embed.Client, llm ai.LLMClient) *Service {
	return &Service{
		cfg:         cfg,
		store:       pgStore,
		storage:     objectStorage,
		downloader:  downloaderClient,
		media:       mediaClient,
		transcriber: transcriber,
		embedder:    embedder,
		llm:         llm,
	}
}

// SetNotifier wires up outbound Telegram notifications. Optional: if never
// called, processing simply skips notifying users.
func (s *Service) SetNotifier(n Notifier) {
	s.notifier = n
}

func (s *Service) notify(ctx context.Context, userID, text string) {
	if s.notifier == nil {
		return
	}
	telegramUserID, err := s.store.GetTelegramUserID(ctx, userID)
	if err != nil {
		log.Printf("notify: resolve telegram user for %s: %v", userID, err)
		return
	}
	if err := s.notifier.Notify(ctx, telegramUserID, text); err != nil {
		log.Printf("notify: send to user %s: %v", userID, err)
	}
}

func (s *Service) HandleIncomingText(ctx context.Context, telegramUserID int64, text string) (string, error) {
	user, err := s.store.EnsureUser(ctx, telegramUserID)
	if err != nil {
		return "", err
		
	}
	sourceURL, canonical, platform, ok := ingest.ExtractAndNormalize(text)
	if !ok {
		return "Отправь ссылку на Instagram Reel или TikTok или используй /find, /recent, /item, /note.", nil
	}

	item, exists, err := s.store.CreateMediaItemIfNotExists(ctx, user.ID, sourceURL, canonical, platform)
	if err != nil {
		return "", err
	}
	if exists {
		return fmt.Sprintf("Already saved: %s\nStatus: %s / %s / %s", item.ID, item.DownloadStatus, item.TranscriptStatus, item.IndexStatus), nil
	}
	if err := s.store.EnqueueJob(ctx, item.ID, domain.JobKindIngest); err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved %s and queued for processing.", item.ID), nil
}

func (s *Service) HandleCommand(ctx context.Context, telegramUserID int64, command, args string) (string, error) {
	user, err := s.store.EnsureUser(ctx, telegramUserID)
	if err != nil {
		return "", err
	}
	switch command {
	case "/start":
		return startMessage, nil
	case "/find":
		return s.find(ctx, user.ID, args)
	case "/recent":
		return s.recent(ctx, user.ID)
	case "/item":
		return s.item(ctx, user.ID, args)
	case "/note":
		return s.note(ctx, user.ID, args)
	case "/tags":
		return s.tags(ctx, user.ID)
	case "/tag":
		return s.byTag(ctx, user.ID, args)
	case "/retry":
		return s.retry(ctx, user.ID, args)
	default:
		return "Unknown command.", nil
	}
}

func (s *Service) ProcessJob(ctx context.Context, job domain.Job) error {
	switch job.Kind {
	case domain.JobKindIngest:
		return s.processIngestJob(ctx, job)
	case domain.JobKindReindex:
		return s.processReindexJob(ctx, job.MediaItemID)
	default:
		return fmt.Errorf("unsupported job kind: %s", job.Kind)
	}
}

func (s *Service) processIngestJob(ctx context.Context, job domain.Job) error {
	item, err := s.store.GetMediaItem(ctx, job.MediaItemID)
	if err != nil {
		return err
	}

	tempDir, err := os.MkdirTemp("", "reelvault-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tempDir)

	downloadResult, err := s.downloader.Download(ctx, item.SourceURL, tempDir)
	if err != nil {
		if markErr := s.store.MarkDownloadFailed(ctx, item.ID, err.Error()); markErr != nil {
			return fmt.Errorf("mark download failed after yt-dlp error: %w", markErr)
		}
		if embedErr := s.processReindexJob(ctx, item.ID); embedErr != nil {
			log.Printf("reindex bookmark-only item %s: %v", item.ID, embedErr)
		}
		s.notify(ctx, item.UserID, fmt.Sprintf("⚠️ Не удалось скачать ролик %s. Сохранён как закладка — попробуй /retry %s.", item.ID, item.ID))
		return nil
	}

	hashtags := ingest.ExtractHashtags(downloadResult.Metadata.Description)
	if err := s.store.UpdateMediaMetadata(ctx, item.ID, downloadResult.Metadata.Uploader, downloadResult.Metadata.Description, downloadResult.Metadata.Timestamp, hashtags); err != nil {
		return err
	}

	videoKey := ""
	if s.cfg.MediaRetentionMode == "all" {
		videoKey = filepath.ToSlash(filepath.Join("media", item.ID, "source"+filepath.Ext(downloadResult.VideoPath)))
		if err := s.storage.UploadFile(ctx, videoKey, downloadResult.VideoPath, contentTypeForPath(downloadResult.VideoPath)); err != nil {
			return err
		}
	}
	if err := s.store.MarkDownloadSuccess(ctx, item.ID, videoKey, downloadResult.FileSize); err != nil {
		return err
	}

	wavPath := filepath.Join(tempDir, "audio.wav")
	if err := s.media.ConvertToPCM16K(ctx, downloadResult.VideoPath, wavPath); err != nil {
		return err
	}

	if s.cfg.MediaRetentionMode == "all" || s.cfg.MediaRetentionMode == "audio" {
		audioKey := filepath.ToSlash(filepath.Join("media", item.ID, "audio.wav"))
		if err := s.storage.UploadFile(ctx, audioKey, wavPath, "audio/wav"); err != nil {
			return err
		}
		if err := s.store.SaveAudioObjectKey(ctx, item.ID, audioKey); err != nil {
			return err
		}
	}

	transcription, err := s.transcriber.TranscribeFile(ctx, wavPath)
	if err != nil {
		_ = s.store.MarkTranscriptFailed(ctx, item.ID)
		return err
	}

	if err := s.store.SaveTranscript(ctx, item.ID, domain.Transcript{
		MediaItemID:   item.ID,
		Provider:      "assemblyai",
		ProviderJobID: transcription.ProviderJobID,
		FullText:      transcription.Text,
		Segments:      transcription.Segments,
		LanguageCode:  transcription.LanguageCode,
	}); err != nil {
		return err
	}

	if err := s.enrichItem(ctx, item.ID, transcription.Text); err != nil {
		log.Printf("llm enrichment failed for item %s: %v", item.ID, err)
	}

	if err := s.processReindexJob(ctx, item.ID); err != nil {
		return err
	}
	s.notify(ctx, item.UserID, fmt.Sprintf("✅ Обработка завершена: %s\nПодробности: /item %s", item.ID, item.ID))
	return nil
}

func (s *Service) enrichItem(ctx context.Context, mediaItemID, transcript string) error {
	item, err := s.store.GetMediaItem(ctx, mediaItemID)
	if err != nil {
		return err
	}
	notes, err := s.store.GetNotesText(ctx, mediaItemID)
	if err != nil {
		return err
	}
	enrichment, err := ai.EnrichReel(ctx, s.llm, ai.EnrichmentInput{
		Caption:    item.PlatformCaption,
		Transcript: transcript,
		Notes:      notes,
	})
	if err != nil {
		return err
	}
	return s.store.SaveEnrichment(ctx, mediaItemID, enrichment, map[string]any{
		"provider": "llm",
		"model":    s.cfg.LLMModel,
	})
}

func (s *Service) processReindexJob(ctx context.Context, mediaItemID string) error {
	document, err := s.store.BuildEmbeddingDocument(ctx, mediaItemID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(document) == "" {
		return s.store.UpdateIndexStatus(ctx, mediaItemID, domain.IndexStatusSkipped, domain.TextQualityLow)
	}

	embedding, err := s.embedder.Embed(ctx, document)
	if err != nil {
		_ = s.store.UpdateIndexStatus(ctx, mediaItemID, domain.IndexStatusFailed, domain.TextQualityLow)
		return err
	}

	quality := domain.TextQualityGood
	if len(document) < 80 {
		quality = domain.TextQualityLow
	}
	if err := s.store.SaveEmbedding(ctx, mediaItemID, document, embedding); err != nil {
		return err
	}
	return s.store.UpdateIndexStatus(ctx, mediaItemID, domain.IndexStatusIndexed, quality)
}

func (s *Service) find(ctx context.Context, userID, query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "Usage: /find your search text", nil
	}
	embedding, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return "", err
	}
	results, err := s.store.SearchSimilar(ctx, userID, embedding, 5)
	if err != nil {
		return "", err
	}
	if len(results) == 0 {
		return "No results found.", nil
	}
	lines := []string{"Results:"}
	for _, result := range results {
		lines = append(lines, fmt.Sprintf(
			"%s | %.3f | %s\n%s",
			result.Item.ID,
			result.Score,
			result.Item.DownloadStatus,
			trimForTelegram(result.Snippet, 140),
		))
	}
	return strings.Join(lines, "\n\n"), nil
}


func (s *Service) recent(ctx context.Context, userID string) (string, error) {
	items, err := s.store.ListRecent(ctx, userID, 5)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "No saved reels yet.", nil
	}
	lines := []string{"Recent items:"}
	for _, result := range items {
		item := result.Item
		lines = append(lines, fmt.Sprintf(
			"%s | %s / %s / %s\n%s",
			item.ID,
			item.DownloadStatus,
			item.TranscriptStatus,
			item.IndexStatus,
			item.CanonicalURL,
		))
	}
	return strings.Join(lines, "\n\n"), nil
}

func (s *Service) item(ctx context.Context, userID, mediaItemID string) (string, error) {
	item, err := s.store.GetMediaItem(ctx, strings.TrimSpace(mediaItemID))
	if err != nil {
		return "", err
	}
	if item.UserID != userID {
		return "Item not found.", nil
	}
	lines := []string{
		fmt.Sprintf("Item: %s", item.ID),
		fmt.Sprintf("URL: %s", item.CanonicalURL),
		fmt.Sprintf("Status: %s / %s / %s", item.DownloadStatus, item.TranscriptStatus, item.IndexStatus),
		fmt.Sprintf("Text quality: %s", item.TextQuality),
	}
	if item.CreatorHandle != "" {
		lines = append(lines, "Creator: "+item.CreatorHandle)
	}
	if item.PlatformCaption != "" {
		lines = append(lines, "Caption: "+trimForTelegram(item.PlatformCaption, 240))
	}
	if item.Summary != "" {
		lines = append(lines, "Summary: "+trimForTelegram(item.Summary, 300))
	}
	if len(item.KeyPoints) > 0 {
		lines = append(lines, "Key points: "+strings.Join(item.KeyPoints, "; "))
	}
	if len(item.Topics) > 0 {
		lines = append(lines, "Topics: "+strings.Join(item.Topics, ", "))
	}
	if len(item.Hashtags) > 0 {
		tagLine := make([]string, len(item.Hashtags))
		for i, tag := range item.Hashtags {
			tagLine[i] = "#" + tag
		}
		lines = append(lines, "Hashtags: "+strings.Join(tagLine, " "))
	}
	if item.ContentType != "" {
		lines = append(lines, "Content type: "+item.ContentType)
	}
	if item.Language != "" {
		lines = append(lines, "Language: "+item.Language)
	}
	if item.DownloadStatus == domain.DownloadStatusBookmarkOnly ||
		item.TranscriptStatus == domain.TranscriptStatusFailed ||
		item.IndexStatus == domain.IndexStatusFailed {
		lines = append(lines, fmt.Sprintf("Обработка не завершилась — попробуй /retry %s", item.ID))
	}
	return strings.Join(lines, "\n"), nil
}

func (s *Service) tags(ctx context.Context, userID string) (string, error) {
	counts, err := s.store.ListHashtags(ctx, userID, 30)
	if err != nil {
		return "", err
	}
	if len(counts) == 0 {
		return "Хештегов пока нет. Они распознаются автоматически из подписи к ролику.", nil
	}
	lines := []string{"Хештеги:"}
	for _, c := range counts {
		lines = append(lines, fmt.Sprintf("#%s (%d)", c.Tag, c.Count))
	}
	lines = append(lines, "", "Используй /tag <хештег>, чтобы посмотреть ролики.")
	return strings.Join(lines, "\n"), nil
}

func (s *Service) byTag(ctx context.Context, userID, args string) (string, error) {
	tag := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(args), "#"))
	if tag == "" {
		return "Usage: /tag <хештег>", nil
	}
	items, err := s.store.SearchByHashtag(ctx, userID, tag, 10)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return fmt.Sprintf("Ничего не найдено по хештегу #%s.", tag), nil
	}
	lines := []string{fmt.Sprintf("По хештегу #%s:", tag)}
	for _, result := range items {
		item := result.Item
		lines = append(lines, fmt.Sprintf(
			"%s | %s / %s / %s\n%s",
			item.ID,
			item.DownloadStatus,
			item.TranscriptStatus,
			item.IndexStatus,
			item.CanonicalURL,
		))
	}
	return strings.Join(lines, "\n\n"), nil
}

func (s *Service) retry(ctx context.Context, userID, mediaItemID string) (string, error) {
	mediaItemID = strings.TrimSpace(mediaItemID)
	if mediaItemID == "" {
		return "Использование: /retry <id>", nil
	}
	item, err := s.store.GetMediaItem(ctx, mediaItemID)
	if err != nil {
		return "", err
	}
	if item.UserID != userID {
		return "Ролик не найден.", nil
	}
	failed := item.DownloadStatus == domain.DownloadStatusBookmarkOnly ||
		item.TranscriptStatus == domain.TranscriptStatusFailed ||
		item.IndexStatus == domain.IndexStatusFailed
	if !failed {
		return fmt.Sprintf("У ролика %s нет ошибок обработки (%s / %s / %s), повторно обрабатывать нечего.", item.ID, item.DownloadStatus, item.TranscriptStatus, item.IndexStatus), nil
	}
	if err := s.store.ResetForRetry(ctx, item.ID); err != nil {
		return "", err
	}
	if err := s.store.EnqueueJob(ctx, item.ID, domain.JobKindIngest); err != nil {
		return "", err
	}
	return fmt.Sprintf("Ролик %s поставлен в очередь на повторную обработку.", item.ID), nil
}

func (s *Service) note(ctx context.Context, userID, args string) (string, error) {
	parts := strings.SplitN(strings.TrimSpace(args), " ", 2)
	if len(parts) != 2 {
		return "Usage: /note <item_id> <text>", nil
	}
	mediaItemID := strings.TrimSpace(parts[0])
	noteText := strings.TrimSpace(parts[1])
	if noteText == "" {
		return "Note text cannot be empty.", nil
	}

	item, err := s.store.GetMediaItem(ctx, mediaItemID)
	if err != nil {
		return "", err
	}
	if item.UserID != userID {
		return "Item not found.", nil
	}

	if err := s.store.SaveUserNote(ctx, userID, mediaItemID, noteText); err != nil {
		return "", err
	}
	if err := s.store.EnqueueJob(ctx, mediaItemID, domain.JobKindReindex); err != nil {
		return "", err
	}
	return "Note saved. Reindex queued.", nil
}

func contentTypeForPath(path string) string {
	if contentType := mime.TypeByExtension(filepath.Ext(path)); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}

func trimForTelegram(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit-3] + "..."
}


func backoffForAttempts(attempt int) time.Duration {
	if attempt <= 1 {
		return 10 * time.Second
	}
	return time.Duration(attempt*attempt) * 15 * time.Second
}
