#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [[ ! -f .env ]]; then
  echo "Missing .env in $ROOT_DIR" >&2
  exit 1
fi

if ! command -v ngrok >/dev/null 2>&1; then
  echo "ngrok is not installed or not in PATH" >&2
  exit 1
fi

if ! command -v go >/dev/null 2>&1; then
  echo "go is not installed or not in PATH" >&2
  exit 1
fi

cleanup() {
  if [[ -n "${SERVER_PID:-}" ]] && kill -0 "$SERVER_PID" >/dev/null 2>&1; then
    kill "$SERVER_PID" >/dev/null 2>&1 || true
  fi
  if [[ -n "${NGROK_PID:-}" ]] && kill -0 "$NGROK_PID" >/dev/null 2>&1; then
    kill "$NGROK_PID" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT INT TERM

echo "Starting ReelVault server on :8080..."
go run ./cmd/server &
SERVER_PID=$!

for _ in {1..30}; do
  if curl -fsS http://localhost:8080/healthz >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "$SERVER_PID" >/dev/null 2>&1; then
    echo "Go server exited before becoming healthy" >&2
    wait "$SERVER_PID"
  fi
  sleep 1
done

if ! curl -fsS http://localhost:8080/healthz >/dev/null 2>&1; then
  echo "Go server did not become healthy on http://localhost:8080/healthz" >&2
  exit 1
fi

echo "Starting ngrok for localhost:8080..."
ngrok http 8080 --log=stdout > /tmp/reelvault-ngrok.log 2>&1 &
NGROK_PID=$!

public_url=""
for _ in {1..30}; do
  public_url="$(curl -fsS http://localhost:4040/api/tunnels 2>/dev/null \
    | sed -n 's/.*"public_url":"\([^"]*https[^"]*\)".*/\1/p' \
    | head -n 1 || true)"
  if [[ -n "$public_url" ]]; then
    break
  fi
  if ! kill -0 "$NGROK_PID" >/dev/null 2>&1; then
    echo "ngrok exited before exposing a tunnel" >&2
    cat /tmp/reelvault-ngrok.log >&2 || true
    exit 1
  fi
  sleep 1
done

if [[ -z "$public_url" ]]; then
  echo "Could not detect ngrok public URL" >&2
  cat /tmp/reelvault-ngrok.log >&2 || true
  exit 1
fi

scripts/set_telegram_webhook.sh "$public_url"

echo
echo "ReelVault is running."
echo "Public URL: $public_url"
echo "Health: $public_url/healthz"
echo "Press Ctrl+C to stop server and ngrok."

wait "$SERVER_PID"
