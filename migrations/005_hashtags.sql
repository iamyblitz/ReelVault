ALTER TABLE media_items ADD COLUMN IF NOT EXISTS hashtags TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_media_items_hashtags ON media_items USING GIN (hashtags);
