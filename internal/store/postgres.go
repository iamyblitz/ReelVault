package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"reelvault/internal/ai"
	"reelvault/internal/domain"
)

const schemaSQL = `
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    telegram_user_id BIGINT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS media_items (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform TEXT NOT NULL,
    source_url TEXT NOT NULL,
    canonical_url TEXT NOT NULL,
    creator_handle TEXT,
    published_at TIMESTAMPTZ,
    platform_caption TEXT,
    download_status TEXT NOT NULL DEFAULT 'queued',
    transcript_status TEXT NOT NULL DEFAULT 'pending',
    index_status TEXT NOT NULL DEFAULT 'pending',
    text_quality TEXT NOT NULL DEFAULT 'unknown',
    summary TEXT,
    key_points JSONB NOT NULL DEFAULT '[]'::jsonb,
    topics TEXT[] NOT NULL DEFAULT '{}',
    content_type TEXT,
    language TEXT,
    quality_score DOUBLE PRECISION,
    ai_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    enriched_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, canonical_url)
);

ALTER TABLE media_items ADD COLUMN IF NOT EXISTS summary TEXT;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS key_points JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS topics TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS hashtags TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS content_type TEXT;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS language TEXT;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS quality_score DOUBLE PRECISION;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS ai_metadata JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS enriched_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS media_assets (
    media_item_id TEXT PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    video_object_key TEXT,
    audio_object_key TEXT,
    download_error TEXT,
    file_size_bytes BIGINT NOT NULL DEFAULT 0,
    thumbnail_data BYTEA
);

CREATE TABLE IF NOT EXISTS transcripts (
    media_item_id TEXT PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    provider_job_id TEXT,
    full_text TEXT,
    segments_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    language_code TEXT
);

CREATE TABLE IF NOT EXISTS user_notes (
    id TEXT PRIMARY KEY,
    media_item_id TEXT NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    text TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS embedding_docs (
    media_item_id TEXT PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    doc_text TEXT NOT NULL,
    embedding VECTOR(1024)
);

CREATE TABLE IF NOT EXISTS jobs (
    id TEXT PRIMARY KEY,
    media_item_id TEXT NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 5,
    last_error TEXT,
    run_after TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_media_items_topics ON media_items USING GIN (topics);
CREATE INDEX IF NOT EXISTS idx_media_items_hashtags ON media_items USING GIN (hashtags);
CREATE INDEX IF NOT EXISTS idx_media_items_content_type ON media_items (content_type);`

const mediaItemColumns = `id, user_id, platform, source_url, canonical_url, creator_handle, published_at,
		       platform_caption, download_status, transcript_status, index_status, text_quality,
		       summary, key_points::text, array_to_json(topics)::text, array_to_json(hashtags)::text, content_type, language, quality_score,
		       ai_metadata::text, enriched_at, created_at, updated_at`

const mediaItemColumnsM = `m.id, m.user_id, m.platform, m.source_url, m.canonical_url, m.creator_handle, m.published_at,
		       m.platform_caption, m.download_status, m.transcript_status, m.index_status, m.text_quality,
		       m.summary, m.key_points::text, array_to_json(m.topics)::text, array_to_json(m.hashtags)::text, m.content_type, m.language, m.quality_score,
		       m.ai_metadata::text, m.enriched_at, m.created_at, m.updated_at`

type PostgresStore struct {
	db *sql.DB
}

func NewPostgresStore(dsn string) (*PostgresStore, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	return &PostgresStore{db: db}, nil
}

func (s *PostgresStore) Close() error {
	return s.db.Close()
}

func (s *PostgresStore) EnsureSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, schemaSQL)
	return err
}

func (s *PostgresStore) EnsureUser(ctx context.Context, telegramUserID int64) (domain.User, error) {
	id := newID("usr")
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, telegram_user_id)
		VALUES ($1, $2)
		ON CONFLICT (telegram_user_id) DO NOTHING
	`, id, telegramUserID)
	if err != nil {
		return domain.User{}, fmt.Errorf("upsert user: %w", err)
	}

	row := s.db.QueryRowContext(ctx, `
		SELECT id, telegram_user_id, created_at
		FROM users
		WHERE telegram_user_id = $1
	`, telegramUserID)

	var user domain.User
	if err := row.Scan(&user.ID, &user.TelegramUserID, &user.CreatedAt); err != nil {
		return domain.User{}, fmt.Errorf("select user: %w", err)
	}
	return user, nil
}

func (s *PostgresStore) GetTelegramUserID(ctx context.Context, userID string) (int64, error) {
	var telegramUserID int64
	err := s.db.QueryRowContext(ctx, `
		SELECT telegram_user_id FROM users WHERE id = $1
	`, userID).Scan(&telegramUserID)
	return telegramUserID, err
}

func (s *PostgresStore) CreateMediaItemIfNotExists(ctx context.Context, userID, sourceURL, canonicalURL, platform string) (domain.MediaItem, bool, error) {
	existing, err := s.GetMediaItemByCanonicalURL(ctx, userID, canonicalURL)
	if err == nil {
		return existing, true, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return domain.MediaItem{}, false, err
	}

	id := newID("med")
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO media_items (
			id, user_id, platform, source_url, canonical_url,
			download_status, transcript_status, index_status, text_quality
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, id, userID, platform, sourceURL, canonicalURL, domain.DownloadStatusQueued, domain.TranscriptStatusPending, domain.IndexStatusPending, domain.TextQualityUnknown)
	if err != nil {
		return domain.MediaItem{}, false, fmt.Errorf("insert media item: %w", err)
	}
	item, err := s.GetMediaItem(ctx, id)
	return item, false, err
}

func (s *PostgresStore) GetMediaItemByCanonicalURL(ctx context.Context, userID, canonicalURL string) (domain.MediaItem, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+mediaItemColumns+`
		FROM media_items
		WHERE user_id = $1 AND canonical_url = $2
	`, userID, canonicalURL)
	return scanMediaItem(row)
}

func (s *PostgresStore) GetMediaItem(ctx context.Context, mediaItemID string) (domain.MediaItem, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+mediaItemColumns+`
		FROM media_items
		WHERE id = $1
	`, mediaItemID)
	return scanMediaItem(row)
}

func (s *PostgresStore) EnqueueJob(ctx context.Context, mediaItemID, kind string) error {
	var existingID string
	err := s.db.QueryRowContext(ctx, `
		SELECT id
		FROM jobs
		WHERE media_item_id = $1 AND kind = $2 AND status IN ($3, $4)
		LIMIT 1
	`, mediaItemID, kind, domain.JobStatusPending, domain.JobStatusProcessing).Scan(&existingID)
	if err == nil {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("check existing job: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO jobs (id, media_item_id, kind, status, run_after)
		VALUES ($1, $2, $3, $4, NOW())
	`, newID("job"), mediaItemID, kind, domain.JobStatusPending)
	if err != nil {
		return fmt.Errorf("insert job: %w", err)
	}
	return nil
}

func (s *PostgresStore) AcquirePendingJob(ctx context.Context) (*domain.Job, error) {
	row := s.db.QueryRowContext(ctx, `
		WITH candidate AS (
			SELECT id
			FROM jobs
			WHERE status = $1 AND run_after <= NOW()
			ORDER BY created_at
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE jobs AS j
		SET status = $2,
		    attempts = attempts + 1,
		    locked_at = NOW(),
		    updated_at = NOW()
		FROM candidate
		WHERE j.id = candidate.id
		RETURNING j.id, j.media_item_id, j.kind, j.status, j.attempts, j.max_attempts,
		          COALESCE(j.last_error, ''), j.run_after, j.locked_at, j.created_at, j.updated_at
	`, domain.JobStatusPending, domain.JobStatusProcessing)

	var job domain.Job
	var lockedAt sql.NullTime
	if err := row.Scan(&job.ID, &job.MediaItemID, &job.Kind, &job.Status, &job.Attempts, &job.MaxAttempts, &job.LastError, &job.RunAfter, &lockedAt, &job.CreatedAt, &job.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("acquire pending job: %w", err)
	}
	if lockedAt.Valid {
		job.LockedAt = &lockedAt.Time
	}
	return &job, nil
}

func (s *PostgresStore) CompleteJob(ctx context.Context, jobID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE jobs
		SET status = $2, updated_at = NOW()
		WHERE id = $1
	`, jobID, domain.JobStatusCompleted)
	return err
}

func (s *PostgresStore) RescheduleJob(ctx context.Context, job domain.Job, lastErr error, backoff time.Duration) error {
	status := domain.JobStatusPending
	runAfter := time.Now().UTC().Add(backoff)
	if job.Attempts >= job.MaxAttempts {
		status = domain.JobStatusFailed
		runAfter = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE jobs
		SET status = $2,
		    last_error = $3,
		    run_after = $4,
		    updated_at = NOW()
		WHERE id = $1
	`, job.ID, status, truncate(lastErr.Error(), 2000), runAfter)
	return err
}

func (s *PostgresStore) RetryJob(ctx context.Context, jobID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE jobs
		SET status = $2, run_after = NOW(), last_error = NULL, updated_at = NOW()
		WHERE id = $1
	`, jobID, domain.JobStatusPending)
	return err
}

func (s *PostgresStore) ResetForRetry(ctx context.Context, mediaItemID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE media_items
		SET download_status = $2,
		    transcript_status = $3,
		    index_status = $4,
		    text_quality = $5,
		    updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, domain.DownloadStatusQueued, domain.TranscriptStatusPending, domain.IndexStatusPending, domain.TextQualityUnknown)
	return err
}

func (s *PostgresStore) UpdateMediaMetadata(ctx context.Context, mediaItemID, creatorHandle, platformCaption string, publishedAt *time.Time, hashtags []string) error {
	hashtagsJSON, err := json.Marshal(hashtags)
	if err != nil {
		return fmt.Errorf("marshal hashtags: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE media_items
		SET creator_handle = COALESCE(NULLIF($2, ''), creator_handle),
		    platform_caption = COALESCE(NULLIF($3, ''), platform_caption),
		    published_at = COALESCE($4, published_at),
		    hashtags = CASE WHEN jsonb_array_length($5::jsonb) > 0
		                    THEN (SELECT array_agg(value) FROM jsonb_array_elements_text($5::jsonb) AS tag(value))
		                    ELSE hashtags END,
		    updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, creatorHandle, platformCaption, publishedAt, string(hashtagsJSON))
	return err
}

func (s *PostgresStore) MarkDownloadSuccess(ctx context.Context, mediaItemID, videoObjectKey string, fileSize int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE media_items
		SET download_status = $2, updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, domain.DownloadStatusDownloaded)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO media_assets (media_item_id, video_object_key, file_size_bytes)
		VALUES ($1, $2, $3)
		ON CONFLICT (media_item_id) DO UPDATE SET
		    video_object_key = EXCLUDED.video_object_key,
		    file_size_bytes = EXCLUDED.file_size_bytes,
		    download_error = NULL
	`, mediaItemID, videoObjectKey, fileSize)
	return err
}

func (s *PostgresStore) MarkDownloadFailed(ctx context.Context, mediaItemID string, errText string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE media_items
		SET download_status = $2,
		    transcript_status = $3,
		    updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, domain.DownloadStatusBookmarkOnly, domain.TranscriptStatusSkipped)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO media_assets (media_item_id, download_error)
		VALUES ($1, $2)
		ON CONFLICT (media_item_id) DO UPDATE SET
		    download_error = EXCLUDED.download_error
	`, mediaItemID, truncate(errText, 2000))
	return err
}

func (s *PostgresStore) GetThumbnailData(ctx context.Context, mediaItemID string) ([]byte, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT thumbnail_data FROM media_assets WHERE media_item_id = $1
	`, mediaItemID).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return data, err
}

func (s *PostgresStore) SaveThumbnailData(ctx context.Context, mediaItemID string, data []byte) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO media_assets (media_item_id, thumbnail_data)
		VALUES ($1, $2)
		ON CONFLICT (media_item_id) DO UPDATE SET thumbnail_data = EXCLUDED.thumbnail_data
	`, mediaItemID, data)
	return err
}

func (s *PostgresStore) SaveAudioObjectKey(ctx context.Context, mediaItemID, audioObjectKey string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO media_assets (media_item_id, audio_object_key)
		VALUES ($1, $2)
		ON CONFLICT (media_item_id) DO UPDATE SET
		    audio_object_key = EXCLUDED.audio_object_key
	`, mediaItemID, audioObjectKey)
	return err
}

func (s *PostgresStore) SaveTranscript(ctx context.Context, mediaItemID string, transcript domain.Transcript) error {
	segmentsJSON, err := json.Marshal(transcript.Segments)
	if err != nil {
		return fmt.Errorf("marshal transcript segments: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO transcripts (
		    media_item_id, provider, provider_job_id, full_text, segments_json, language_code
		)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6)
		ON CONFLICT (media_item_id) DO UPDATE SET
		    provider = EXCLUDED.provider,
		    provider_job_id = EXCLUDED.provider_job_id,
		    full_text = EXCLUDED.full_text,
		    segments_json = EXCLUDED.segments_json,
		    language_code = EXCLUDED.language_code
	`, mediaItemID, transcript.Provider, transcript.ProviderJobID, transcript.FullText, string(segmentsJSON), transcript.LanguageCode)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE media_items
		SET transcript_status = $2, updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, domain.TranscriptStatusCompleted)
	return err
}

func (s *PostgresStore) MarkTranscriptFailed(ctx context.Context, mediaItemID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE media_items
		SET transcript_status = $2, updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, domain.TranscriptStatusFailed)
	return err
}

func (s *PostgresStore) UpdateIndexStatus(ctx context.Context, mediaItemID, status, textQuality string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE media_items
		SET index_status = $2,
		    text_quality = $3,
		    updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, status, textQuality)
	return err
}

func (s *PostgresStore) SaveEnrichment(ctx context.Context, mediaItemID string, enrichment ai.ReelEnrichment, metadata map[string]any) error {
	keyPointsJSON, err := json.Marshal(enrichment.KeyPoints)
	if err != nil {
		return fmt.Errorf("marshal key points: %w", err)
	}
	topicsJSON, err := json.Marshal(enrichment.Topics)
	if err != nil {
		return fmt.Errorf("marshal topics: %w", err)
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal ai metadata: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE media_items
		SET summary = $2,
		    key_points = $3::jsonb,
		    topics = COALESCE((SELECT array_agg(value) FROM jsonb_array_elements_text($4::jsonb) AS topic(value)), '{}'::text[]),
		    content_type = $5,
		    language = $6,
		    quality_score = $7,
		    ai_metadata = $8::jsonb,
		    enriched_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1
	`, mediaItemID, enrichment.Summary, string(keyPointsJSON), string(topicsJSON), enrichment.ContentType, enrichment.Language, enrichment.QualityScore, string(metadataJSON))
	return err
}

func (s *PostgresStore) SaveEmbedding(ctx context.Context, mediaItemID, document string, embedding []float32) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO embedding_docs (media_item_id, doc_text, embedding)
		VALUES ($1, $2, $3::vector)
		ON CONFLICT (media_item_id) DO UPDATE SET
		    doc_text = EXCLUDED.doc_text,
		    embedding = EXCLUDED.embedding
	`, mediaItemID, document, vectorLiteral(embedding))
	return err
}

func (s *PostgresStore) BuildEmbeddingDocument(ctx context.Context, mediaItemID string) (string, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT m.id, m.canonical_url, COALESCE(m.platform_caption, ''), COALESCE(m.summary, ''),
		       m.key_points::text, array_to_json(m.topics)::text, COALESCE(n.notes, ''), COALESCE(t.full_text, '')
		FROM media_items AS m
		LEFT JOIN transcripts AS t ON t.media_item_id = m.id
		LEFT JOIN (
			SELECT media_item_id, STRING_AGG(text, E'\n' ORDER BY created_at) AS notes
			FROM user_notes
			GROUP BY media_item_id
		) AS n ON n.media_item_id = m.id
		WHERE m.id = $1
	`, mediaItemID)
	var input ai.SearchDocumentInput
	var keyPointsJSON, topicsJSON string
	if err := row.Scan(&input.ID, &input.CanonicalURL, &input.Caption, &input.Summary, &keyPointsJSON, &topicsJSON, &input.Notes, &input.Transcript); err != nil {
		return "", err
	}
	input.KeyPoints = decodeStringSlice(keyPointsJSON)
	input.Topics = decodeStringSlice(topicsJSON)
	return ai.BuildSearchDocument(input), nil
}

func (s *PostgresStore) SearchSimilar(ctx context.Context, userID string, embedding []float32, limit int) ([]domain.SearchResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+mediaItemColumnsM+`,
		       LEFT(COALESCE(t.full_text, m.platform_caption, e.doc_text), 220),
		       1 - (e.embedding <=> $2::vector) AS score,
		       a.thumbnail_data
		FROM embedding_docs AS e
		JOIN media_items AS m ON m.id = e.media_item_id
		LEFT JOIN transcripts AS t ON t.media_item_id = m.id
		LEFT JOIN media_assets AS a ON a.media_item_id = m.id
		WHERE m.user_id = $1
		ORDER BY e.embedding <=> $2::vector
		LIMIT $3
	`, userID, vectorLiteral(embedding), limit)
	if err != nil {
		return nil, fmt.Errorf("search similar: %w", err)
	}
	defer rows.Close()

	var results []domain.SearchResult
	for rows.Next() {
		var item domain.MediaItem
		var snippet sql.NullString
		var score float64
		var thumbnail []byte
		scan := newMediaItemScan(&item)
		dest := scan.dest()
		dest = append(dest, &snippet, &score, &thumbnail)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		scan.finish()
		results = append(results, domain.SearchResult{
			Item:          item,
			Snippet:       snippet.String,
			Score:         score,
			ThumbnailData: thumbnail,
		})
	}
	return results, rows.Err()
}

func (s *PostgresStore) SearchRAGContext(ctx context.Context, userID string, embedding []float32, limit int) ([]domain.RAGSearchResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+mediaItemColumnsM+`,
		       1 - (e.embedding <=> $2::vector) AS score,
		       COALESCE(n.notes, ''),
		       LEFT(COALESCE(t.full_text, ''), 1200),
		       e.doc_text
		FROM embedding_docs AS e
		JOIN media_items AS m ON m.id = e.media_item_id
		LEFT JOIN transcripts AS t ON t.media_item_id = m.id
		LEFT JOIN (
			SELECT media_item_id, STRING_AGG(text, E'\n' ORDER BY created_at) AS notes
			FROM user_notes
			GROUP BY media_item_id
		) AS n ON n.media_item_id = m.id
		WHERE m.user_id = $1
		ORDER BY e.embedding <=> $2::vector
		LIMIT $3
	`, userID, vectorLiteral(embedding), limit)
	if err != nil {
		return nil, fmt.Errorf("search rag context: %w", err)
	}
	defer rows.Close()

	var results []domain.RAGSearchResult
	for rows.Next() {
		var result domain.RAGSearchResult
		scan := newMediaItemScan(&result.Item)
		dest := scan.dest()
		dest = append(dest, &result.Score, &result.Notes, &result.TranscriptExcerpt, &result.Document)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		scan.finish()
		results = append(results, result)
	}
	return results, rows.Err()
}

func (s *PostgresStore) ListRecent(ctx context.Context, userID string, limit int) ([]domain.RecentResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+mediaItemColumnsM+`, a.thumbnail_data
		FROM media_items AS m
		LEFT JOIN media_assets AS a ON a.media_item_id = m.id
		WHERE m.user_id = $1
		ORDER BY m.created_at DESC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []domain.RecentResult
	for rows.Next() {
		var item domain.MediaItem
		var thumbnail []byte
		scan := newMediaItemScan(&item)
		dest := append(scan.dest(), &thumbnail)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		scan.finish()
		results = append(results, domain.RecentResult{Item: item, ThumbnailData: thumbnail})
	}
	return results, rows.Err()
}

func (s *PostgresStore) ListHashtags(ctx context.Context, userID string, limit int) ([]domain.HashtagCount, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT tag, COUNT(*) AS cnt
		FROM media_items, UNNEST(hashtags) AS tag
		WHERE user_id = $1
		GROUP BY tag
		ORDER BY cnt DESC, tag ASC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []domain.HashtagCount
	for rows.Next() {
		var hc domain.HashtagCount
		if err := rows.Scan(&hc.Tag, &hc.Count); err != nil {
			return nil, err
		}
		results = append(results, hc)
	}
	return results, rows.Err()
}

func (s *PostgresStore) SearchByHashtag(ctx context.Context, userID, hashtag string, limit int) ([]domain.RecentResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+mediaItemColumnsM+`, a.thumbnail_data
		FROM media_items AS m
		LEFT JOIN media_assets AS a ON a.media_item_id = m.id
		WHERE m.user_id = $1 AND $2 = ANY(m.hashtags)
		ORDER BY m.created_at DESC
		LIMIT $3
	`, userID, hashtag, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []domain.RecentResult
	for rows.Next() {
		var item domain.MediaItem
		var thumbnail []byte
		scan := newMediaItemScan(&item)
		dest := append(scan.dest(), &thumbnail)
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		scan.finish()
		results = append(results, domain.RecentResult{Item: item, ThumbnailData: thumbnail})
	}
	return results, rows.Err()
}

func (s *PostgresStore) SaveUserNote(ctx context.Context, userID, mediaItemID, text string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO user_notes (id, media_item_id, user_id, text)
		VALUES ($1, $2, $3, $4)
	`, newID("note"), mediaItemID, userID, text)
	return err
}

func (s *PostgresStore) GetNotesText(ctx context.Context, mediaItemID string) (string, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(STRING_AGG(text, E'\n' ORDER BY created_at), '')
		FROM user_notes
		WHERE media_item_id = $1
	`, mediaItemID)
	var notes string
	if err := row.Scan(&notes); err != nil {
		return "", err
	}
	return notes, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanMediaItem(s scanner) (domain.MediaItem, error) {
	var item domain.MediaItem
	scan := newMediaItemScan(&item)
	if err := s.Scan(scan.dest()...); err != nil {
		return domain.MediaItem{}, err
	}
	scan.finish()
	return item, nil
}

type mediaItemScan struct {
	item          *domain.MediaItem
	creatorHandle sql.NullString
	publishedAt   sql.NullTime
	caption       sql.NullString
	summary       sql.NullString
	keyPointsJSON sql.NullString
	topicsJSON    sql.NullString
	hashtagsJSON  sql.NullString
	contentType   sql.NullString
	language      sql.NullString
	qualityScore  sql.NullFloat64
	metadataJSON  sql.NullString
	enrichedAt    sql.NullTime
}

func newMediaItemScan(item *domain.MediaItem) *mediaItemScan {
	return &mediaItemScan{item: item}
}

func (m *mediaItemScan) dest() []any {
	return []any{
		&m.item.ID, &m.item.UserID, &m.item.Platform, &m.item.SourceURL, &m.item.CanonicalURL,
		&m.creatorHandle, &m.publishedAt, &m.caption, &m.item.DownloadStatus,
		&m.item.TranscriptStatus, &m.item.IndexStatus, &m.item.TextQuality,
		&m.summary, &m.keyPointsJSON, &m.topicsJSON, &m.hashtagsJSON, &m.contentType, &m.language, &m.qualityScore,
		&m.metadataJSON, &m.enrichedAt, &m.item.CreatedAt, &m.item.UpdatedAt,
	}
}

func (m *mediaItemScan) finish() {
	if m.publishedAt.Valid {
		m.item.PublishedAt = &m.publishedAt.Time
	}
	m.item.CreatorHandle = m.creatorHandle.String
	m.item.PlatformCaption = m.caption.String
	m.item.Summary = m.summary.String
	m.item.KeyPoints = decodeStringSlice(m.keyPointsJSON.String)
	m.item.Topics = decodeStringSlice(m.topicsJSON.String)
	m.item.Hashtags = decodeStringSlice(m.hashtagsJSON.String)
	m.item.ContentType = m.contentType.String
	m.item.Language = m.language.String
	if m.qualityScore.Valid {
		m.item.QualityScore = &m.qualityScore.Float64
	}
	if m.metadataJSON.Valid && strings.TrimSpace(m.metadataJSON.String) != "" {
		_ = json.Unmarshal([]byte(m.metadataJSON.String), &m.item.AIMetadata)
	}
	if m.item.AIMetadata == nil {
		m.item.AIMetadata = map[string]any{}
	}
	if m.enrichedAt.Valid {
		m.item.EnrichedAt = &m.enrichedAt.Time
	}
}

func decodeStringSlice(payload string) []string {
	payload = strings.TrimSpace(payload)
	if payload == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(payload), &values); err != nil {
		return nil
	}
	return values
}

func newID(prefix string) string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return prefix + "_" + hex.EncodeToString(buf)
}

func vectorLiteral(values []float32) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprintf("%f", value))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
