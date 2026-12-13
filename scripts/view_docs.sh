#!/usr/bin/env bash
# Serves the Hugo documentation locally with live reload and opens it in your browser.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

export PATH="/opt/homebrew/bin:/usr/local/bin:${PATH}"
export HUGO_SILO_VERSION="$(tr -d '[:space:]' < VERSION)"

URL="http://127.0.0.1:1313/silo/"
if command -v open >/dev/null 2>&1; then
  (sleep 0.6 && open "$URL") &
elif command -v xdg-open >/dev/null 2>&1; then
  (sleep 0.6 && xdg-open "$URL") &
fi

echo "Serving silo docs at ${URL} (Ctrl+C to stop)..."
exec hugo server --source "$ROOT/docs" --bind 127.0.0.1 --port 1313
