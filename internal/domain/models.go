package domain

import "time"

const (
	PlatformInstagram = "instagram"
	PlatformTikTok    = "tiktok"

	JobKindIngest  = "ingest"
	JobKindReindex = "reindex"

	JobStatusPending    = "pending"
	JobStatusProcessing = "processing"
	JobStatusCompleted  = "completed"
	JobStatusFailed     = "failed"

	DownloadStatusQueued       = "queued"
	DownloadStatusDownloaded   = "downloaded"
	DownloadStatusBookmarkOnly = "bookmark_only"

	TranscriptStatusPending   = "pending"
	TranscriptStatusCompleted = "completed"
	TranscriptStatusSkipped   = "skipped"
	TranscriptStatusFailed    = "failed"

	IndexStatusPending    = "pending"
	IndexStatusIndexed    = "indexed"
	IndexStatusSkipped    = "skipped"
	IndexStatusFailed     = "failed"
	IndexStatusReindexing = "reindexing"

	TextQualityUnknown = "unknown"
	TextQualityLow     = "low_text_quality"
	TextQualityGood    = "good"
)

type User struct {
	ID             string
	TelegramUserID int64
	CreatedAt      time.Time
}

type MediaItem struct {
	ID               string
	UserID           string
	Platform         string
	SourceURL        string
	CanonicalURL     string
	CreatorHandle    string
	PublishedAt      *time.Time
	PlatformCaption  string
	DownloadStatus   string
	TranscriptStatus string
	IndexStatus      string
	TextQuality      string
	Summary          string
	KeyPoints        []string
	Topics           []string
	Hashtags         []string
	ContentType      string
	Language         string
	QualityScore     *float64
	AIMetadata       map[string]any
	EnrichedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type MediaAsset struct {
	MediaItemID    string
	VideoObjectKey string
	AudioObjectKey string
	DownloadError  string
	FileSizeBytes  int64
}

type TranscriptSegment struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Text    string `json:"text"`
}

type Transcript struct {
	MediaItemID   string
	Provider      string
	ProviderJobID string
	FullText      string
	Segments      []TranscriptSegment
	LanguageCode  string
}

type Job struct {
	ID          string
	MediaItemID string
	Kind        string
	Status      string
	Attempts    int
	MaxAttempts int
	LastError   string
	RunAfter    time.Time
	LockedAt    *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type SearchResult struct {
	Item          MediaItem
	Snippet       string
	Score         float64
	ThumbnailData []byte
}

type RecentResult struct {
	Item          MediaItem
	ThumbnailData []byte
}

type HashtagCount struct {
	Tag   string
	Count int
}

type RAGSearchResult struct {
	Item              MediaItem
	Score             float64
	Notes             string
	TranscriptExcerpt string
	Document          string
}
