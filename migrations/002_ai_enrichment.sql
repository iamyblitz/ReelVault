ALTER TABLE media_items ADD COLUMN IF NOT EXISTS summary TEXT;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS key_points JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS topics TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS content_type TEXT;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS language TEXT;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS quality_score DOUBLE PRECISION;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS ai_metadata JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE media_items ADD COLUMN IF NOT EXISTS enriched_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_media_items_topics ON media_items USING GIN (topics);
CREATE INDEX IF NOT EXISTS idx_media_items_content_type ON media_items (content_type);
