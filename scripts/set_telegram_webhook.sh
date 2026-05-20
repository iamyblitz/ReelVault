#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [[ ! -f .env ]]; then
  echo "Missing .env in $ROOT_DIR" >&2
  exit 1
fi

set -a
# shellcheck disable=SC1091
. ./.env
set +a

if [[ -z "${TELEGRAM_BOT_TOKEN:-}" ]]; then
  echo "TELEGRAM_BOT_TOKEN is empty in .env" >&2
  exit 1
fi

if [[ -z "${WEBHOOK_SECRET:-}" ]]; then
  echo "WEBHOOK_SECRET is empty in .env" >&2
  exit 1
fi

public_url="${1:-}"

if [[ -z "$public_url" ]]; then
  public_url="$(curl -fsS http://localhost:4040/api/tunnels \
    | sed -n 's/.*"public_url":"\([^"]*https[^"]*\)".*/\1/p' \
    | head -n 1)"
fi

if [[ -z "$public_url" ]]; then
  echo "Could not detect ngrok public URL from http://localhost:4040/api/tunnels" >&2
  echo "Pass it explicitly: scripts/set_telegram_webhook.sh https://example.ngrok-free.app" >&2
  exit 1
fi

python3 - "$public_url" <<'PY'
from pathlib import Path
import sys

path = Path(".env")
public_url = sys.argv[1].rstrip("/")
lines = path.read_text().splitlines()
updated = False
for idx, line in enumerate(lines):
    if line.startswith("PUBLIC_BASE_URL="):
        lines[idx] = f"PUBLIC_BASE_URL={public_url}"
        updated = True
        break
if not updated:
    lines.append(f"PUBLIC_BASE_URL={public_url}")
path.write_text("\n".join(lines) + "\n")
PY

webhook_url="${public_url%/}/telegram/webhook/${WEBHOOK_SECRET}"

echo "Setting Telegram webhook to ${public_url%/}/telegram/webhook/<secret>"
curl -fsS "https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}/setWebhook?url=${webhook_url}"
echo

echo "Current webhook info:"
curl -fsS "https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}/getWebhookInfo" \
  | sed "s#${WEBHOOK_SECRET}#<secret>#g"
echo
