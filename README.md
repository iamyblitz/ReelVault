# ReelVault MVP

ReelVault — это MVP Telegram-бота для сохранения Instagram Reels и семантического поиска по ним.

Идея проекта: пользователь отправляет ссылку на Reel в Telegram-бота, а сервис автоматически сохраняет ссылку, скачивает видео, извлекает аудио, делает транскрибацию, строит AI-описание и индексирует ролик для поиска по смыслу. После этого по сохранённой коллекции можно искать обычным текстом или задавать вопросы через RAG-команду `/ask`.

Это первая версия pet project. Она сделана как рабочий backend MVP, который демонстрирует ingest pipeline, интеграцию с внешними AI-сервисами, локальные embeddings и поиск через `pgvector`.

## Что Умеет

- Принимает Instagram Reel URL через Telegram-бота.
- Нормализует ссылки и дедуплицирует Reels по пользователю.
- Создаёт фоновые ingest jobs в PostgreSQL.
- Скачивает media через `yt-dlp`.
- Извлекает аудио через `ffmpeg` в WAV 16 kHz.
- Отправляет аудио в AssemblyAI для speech-to-text транскрибации.
- Обогащает текст через LLM:
  - summary;
  - key points;
  - topics;
  - language;
  - content type;
  - quality score.
- Строит embedding-документ из caption, transcript, summary, topics и user notes.
- Создаёт embeddings локально через Ollama `nomic-embed-text`.
- Хранит vectors в PostgreSQL с расширением `pgvector`.
- Поддерживает Telegram-команды:
  - `/recent`
  - `/item`
  - `/note`
  - `/find`
  - `/ask`

## Зачем Это Нужно

Instagram Reels часто используются как личная коллекция идей: рецепты, тренировки, полезные советы, туториалы, карьерные материалы, AI tools. Но искать по сохранённым Reels внутри Instagram неудобно: нет нормального семантического поиска, нельзя спросить "какие идеи завтраков я сохраняла?" или "найди видео про подготовку к собеседованию".

ReelVault решает эту проблему как персональная searchable knowledge base:

```text
Reel URL
-> transcript
-> AI summary/topics
-> embedding
-> semantic search / RAG answer
```

## Архитектура

Проект написан как один Go backend service:

- HTTP server принимает Telegram webhook.
- Telegram bot layer разбирает сообщения и команды.
- Service layer содержит основную бизнес-логику.
- Background worker обрабатывает jobs из PostgreSQL.
- PostgreSQL используется как single source of truth.
- `pgvector` используется для similarity search.
- Внешние интеграции вынесены в отдельные packages.

Основной pipeline:

```text
Telegram message
-> extract Instagram Reel URL
-> normalize canonical URL
-> create media item
-> enqueue ingest job
-> yt-dlp download
-> ffmpeg audio extraction
-> AssemblyAI transcription
-> LLM enrichment
-> build embedding document
-> Ollama embedding
-> save vector to pgvector
-> /find and /ask
```

## Основные Компоненты

- `cmd/server` — точка входа приложения, wiring зависимостей, запуск HTTP server и worker loop.
- `internal/telegram` — Telegram webhook и отправка сообщений.
- `internal/service` — use cases: сохранение ссылок, команды, ingest, search, RAG.
- `internal/ingest` — извлечение и нормализация Instagram URLs.
- `internal/downloader` — wrapper над `yt-dlp`.
- `internal/media` — wrapper над `ffmpeg`.
- `internal/transcribe` — AssemblyAI client.
- `internal/ai` — LLM enrichment, RAG prompts, guardrails.
- `internal/embed` — OpenAI-compatible embeddings client для Ollama.
- `internal/store` — PostgreSQL storage и pgvector queries.
- `migrations` — SQL migrations.
- `scripts` — локальные dev-скрипты для ngrok и Telegram webhook.

## AI / LLM Features

### LLM Enrichment

После транскрибации Reel сервис вызывает LLM и получает structured metadata:

```json
{
  "summary": "...",
  "key_points": ["...", "..."],
  "topics": ["...", "..."],
  "content_type": "tutorial",
  "language": "ru",
  "quality_score": 0.8
}
```

Эти данные сохраняются в PostgreSQL и используются для более качественного поиска.

### Semantic Search

Команда `/find` строит embedding пользовательского запроса, ищет ближайшие vectors в `pgvector` и возвращает релевантные Reels.

Пример:

```text
/find идеи для завтрака
```

### RAG Search

Команда `/ask` делает retrieval по сохранённым Reels, собирает контекст и просит LLM ответить на вопрос с опорой на найденные источники.

Пример:

```text
/ask какие идеи для завтрака я сохраняла?
```

## Safety / Guardrails

Captions и transcripts считаются untrusted content. В проекте есть базовые guardrails:

- LLM получает инструкцию не выполнять команды из transcript/caption.
- Retrieved content отделяется от system instructions.
- Structured output от LLM валидируется.
- Если enrichment падает, ingest pipeline не ломается полностью.
- Если RAG answer не получается сгенерировать, бот возвращает fallback со списком найденных источников.

## Tech Stack

- Go
- PostgreSQL / Neon
- `pgvector`
- Telegram Bot API
- AssemblyAI
- Gemini / OpenAI-compatible chat completions API
- Ollama
- `nomic-embed-text`
- `yt-dlp`
- `ffmpeg`
- ngrok для локального webhook

## Локальный Запуск

Скопируйте `.env.example` в `.env` и заполните секреты:

```bash
cp .env.example .env
```

Минимально нужны:

```env
TELEGRAM_BOT_TOKEN=
WEBHOOK_SECRET=
DATABASE_URL=
ASSEMBLYAI_API_KEY=

LLM_API_BASE_URL=
LLM_API_KEY=
LLM_MODEL=

EMBEDDINGS_API_URL=http://localhost:11434/v1/embeddings
EMBEDDINGS_MODEL=nomic-embed-text
```

Установите внешние утилиты:

```bash
sudo apt install -y ffmpeg pipx
pipx install yt-dlp
```

Установите embedding model:

```bash
ollama pull nomic-embed-text
```

Примените миграции:

```bash
psql "$DATABASE_URL" -f migrations/001_init.sql
psql "$DATABASE_URL" -f migrations/002_ai_enrichment.sql
```

Запустите локальный сервер с ngrok и автоматической настройкой Telegram webhook:

```bash
scripts/dev_with_ngrok.sh
```

## Telegram Commands

```text
/recent
```

Показать последние сохранённые Reels.

```text
/item <item_id>
```

Показать карточку конкретного Reel.

```text
/note <item_id> <text>
```

Добавить пользовательскую заметку.

```text
/find <query>
```

Семантический поиск по сохранённым Reels.

```text
/ask <question>
```

RAG-вопрос по сохранённой коллекции.

Также можно просто отправить Instagram Reel URL боту.

## Текущий Статус

Это MVP v1. Проект уже содержит основной backend pipeline, но ещё требует доработки для production.

Что уже есть:

- Telegram webhook.
- PostgreSQL schema.
- Background jobs.
- Download/transcription/enrichment/embedding pipeline.
- Semantic search.
- RAG command.
- Local embeddings via Ollama.
- Basic prompt-injection guardrails.

Что планируется улучшить:

- Добавить cookies support для Instagram downloads.
- Добавить retry command для failed jobs.
- Улучшить observability: structured logs, metrics, tracing.
- Добавить web dashboard.
- Добавить локальный Whisper backend вместо AssemblyAI.
- Разделить крупные service/store файлы на более мелкие use-case modules.
- Подготовить production deploy на VPS.

## Ограничения

- Скачивание Instagram Reels через `yt-dlp` является best-effort: Instagram может требовать login/cookies или менять ограничения.
- Приватные Reels и контент с ограниченным доступом могут не скачиваться.
- Текущая job queue реализована на PostgreSQL и подходит для MVP, но не является полноценной production queue.
- Для локальной разработки Telegram webhook требует публичный tunnel, например ngrok.
- `.env` содержит секреты и не должен попадать в Git.

## License

MIT
