#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:${PATH}"

if ! command -v hugo >/dev/null 2>&1; then
  echo "FAIL: 'hugo' binary not found on PATH (brew install hugo / https://gohugo.io)" >&2
  exit 1
fi

RAW_VER="${DOCS_VERSION:-$(tr -d '[:space:]' < VERSION)}"
export HUGO_SILO_VERSION="${RAW_VER#v}"

OUT_DIR="$ROOT/docs/build/html"
rm -rf "$OUT_DIR"

hugo \
  --source "$ROOT/docs" \
  --destination "$OUT_DIR" \
  --cleanDestinationDir \
  --minify \
  --panicOnWarning

touch "$OUT_DIR/.nojekyll"
echo "Hugo documentation built cleanly (v${HUGO_SILO_VERSION}) -> ${OUT_DIR}/index.html"
