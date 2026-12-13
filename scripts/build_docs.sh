#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

export PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:${PATH}"

VENV_DIR="$ROOT/.venv_docs"
OUT_DIR="$ROOT/docs/build/html"
DOCTREE_DIR="$ROOT/docs/build/doctrees"

rm -rf "$OUT_DIR" "$DOCTREE_DIR"

if command -v uv >/dev/null 2>&1 && [[ "${USE_UV:-true}" != "false" ]]; then
  if [[ ! -d "$VENV_DIR" ]]; then
    uv venv "$VENV_DIR"
  fi
  uv pip install --python "$VENV_DIR/bin/python" -r docs/requirements.txt
else
  if [[ ! -d "$VENV_DIR" ]]; then
    python3 -m venv "$VENV_DIR"
  fi
  "$VENV_DIR/bin/pip" install --quiet -r docs/requirements.txt
fi

"$VENV_DIR/bin/sphinx-build" -W -b html -d "$DOCTREE_DIR" docs "$OUT_DIR"
touch "$OUT_DIR/.nojekyll"
echo "Documentation built cleanly -> ${OUT_DIR}/index.html"
