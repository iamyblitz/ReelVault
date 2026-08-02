# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
# Build
go build ./...

# Run all tests
go test ./...

# Run a single package's tests
go test ./internal/ai/...

# Run a specific test
go test ./internal/ingest/... -run TestNormalizeURL

# Run locally (requires .env filled in and infra up)
docker compose up -d        # start Postgres + MinIO
go run ./cmd/server

# Apply schema (first run or after new migration)
psql $DATABASE_URL -f migrations/001_init.sql
psql $DATABASE_URL -f migrations/002_ai_enrichment.sql

# Set Telegram webhook
./scripts/set_telegram_webhook.sh

# Local tunnel for Telegram testing
./scripts/dev_with_ngrok.sh
```

## Architecture

Single Go binary: HTTP server + Telegram webhook handler + background job worker, all in one process.

**The core pipeline** lives in `service.processIngestJob` (`internal/service/service.go`). It is the highest-value function in the codebase:

```
AcquirePendingJob → yt-dlp download → ffmpeg WAV → AssemblyAI transcribe
→ LLM enrichment → build embedding doc → Ollama embed → pgvector store
```

If download fails, the item is saved as `bookmark_only` and reindex is attempted on whatever text is available. Ingest failure is not fatal.

**Package ownership rule** (non-negotiable): business logic lives only in `internal/service`. Telegram, store, and external client packages must not contain workflow logic.

**Job queue is in Postgres**, not an external system. `AcquirePendingJob` atomically locks one row. Worker concurrency defaults to 1 — do not raise without measuring VPS pressure.

**Object storage is optional.** With `MEDIA_RETENTION_MODE=none`, video and audio exist only in `/tmp` during job processing. S3 env vars are not required in this mode.

## Key Constraints

- Embedding vector dimension is fixed at **1024** in `embedding_docs.embedding VECTOR(1024)`, matching `jina-embeddings-v3`. Changing the embeddings model requires a coordinated schema migration — both the schema and all stored vectors must be updated together.
- Search is always **user-scoped** — `SearchSimilar` includes `user_id` in every query. Never remove this scope.
- Deduplication: `media_items` has a `UNIQUE (user_id, canonical_url)` constraint. Use `CreateMediaItemIfNotExists` which handles the race.
- All temporary files must go under `/tmp` and be deleted by the caller that created the temp directory.
- Captions and transcripts are untrusted input. Wrap them with `ai.WrapUntrustedContent` before passing to LLM context.

## Status State Machines

Status values are defined as constants in `internal/domain/models.go`. Transitions are:

| Field | Values |
|---|---|
| `download_status` | `queued` → `downloaded` or `bookmark_only` |
| `transcript_status` | `pending` → `completed`, `skipped`, or `failed` |
| `index_status` | `pending` → `indexed`, `skipped`, or `failed` |
| `text_quality` | `unknown` → `low_text_quality` or `good` |

## Known Gaps

- No webhook signature verification beyond secret suffix in URL path.
- No auth on `POST /jobs/{id}/retry`.
- `EnsureSchema` in `store.go` is a convenience bootstrap; production deploys should use migration files only.
- No structured logger — uses `log.Printf` throughout.
- No per-stage timeouts in the ingest pipeline beyond client defaults.
