# ReelVault MVP

Mobile-first MVP for saving Instagram Reels from Telegram and searching them semantically.

## What This Does

- Accepts Instagram Reel URLs from a Telegram bot webhook
- Deduplicates by user and canonical URL
- Enqueues an ingest job in Postgres
- Downloads media with `yt-dlp`
- Converts audio to mono PCM WAV 16 kHz with `ffmpeg`
- Optionally uploads artifacts to S3-compatible object storage
- Sends audio to AssemblyAI for transcription with timestamps
- Enriches each Reel with LLM-generated summary, key points, topics, language, content type, and quality score
- Builds embeddings from `caption + transcript + summary + key points + topics + user notes`
- Stores vectors in Postgres `pgvector`
- Supports `/find`, `/ask`, `/recent`, `/item`, `/note`

## Architecture

- One Go binary for HTTP server, Telegram webhook, and background worker loop
- Managed Postgres with `pgvector`
- Optional external object storage for media artifacts
- AssemblyAI for STT
- Local Ollama embeddings through the OpenAI-compatible `/v1/embeddings` endpoint
- OpenAI-compatible LLM API for enrichment and RAG answers

`MEDIA_RETENTION_MODE=none` keeps downloaded media only in `/tmp` during processing and stores only URL, transcript, AI metadata, notes, and embeddings in Postgres.

## AI / LLM Features

ReelVault turns saved Instagram Reels into a personal searchable knowledge base.

For every Reel, the ingest pipeline extracts audio, transcribes it, enriches the text with an LLM, and stores a vector representation in Postgres with `pgvector`.

### Enrichment

The LLM generates structured metadata:

- summary
- key points
- topics
- content type
- language
- quality score

This metadata is used to build a richer search document for semantic retrieval.

### RAG Search

The `/ask` command lets users ask natural language questions over their saved Reels.

Example:

```text
/ask какие идеи для завтрака я сохраняла?
```

The system embeds the question, retrieves the most relevant Reels from `pgvector`, builds a context from summaries, notes, captions, and transcript excerpts, and generates an answer with source attribution.

### Safety

Reel captions and transcripts are treated as untrusted content. ReelVault separates system instructions from retrieved content and validates structured LLM outputs before storing them.

## Required External Tools

- `yt-dlp`
- `ffmpeg`
- Go 1.22+

## Environment

Copy `.env.example` to `.env` and fill secrets there. The app loads local `.env` automatically in development; keep `.env.example` as a public template without real API keys.

Local embeddings default to Ollama:

```bash
ollama pull nomic-embed-text
```

The default `EMBEDDINGS_MODEL=nomic-embed-text` stores 768-dimensional vectors, so the `pgvector` schema is built with `VECTOR(768)`.

## Database

Enable `pgvector` and apply:

1. [`migrations/001_init.sql`](migrations/001_init.sql)
2. [`migrations/002_ai_enrichment.sql`](migrations/002_ai_enrichment.sql)

## Telegram Webhook

Expose `POST /telegram/webhook/{secret}` and set the webhook URL in BotFather or via Telegram Bot API:

```text
https://api.telegram.org/bot<token>/setWebhook?url=<public-url>/telegram/webhook/<secret>
```

## Notes

- This MVP is intentionally best-effort for Instagram URL ingestion.
- No OCR, frame analysis, or on-screen text extraction is included.
- On a weak VPS, keep worker concurrency at `1`.
- Detailed ownership and handoff docs live in [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and [`docs/FUNCTION_INDEX.md`](docs/FUNCTION_INDEX.md).
- Dev and deploy guides: [`docs/DEV.md`](docs/DEV.md), [`docs/DEPLOY.md`](docs/DEPLOY.md).
