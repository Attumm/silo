#!/usr/bin/env bash
# Opens the built docs (run scripts/build_docs.sh first) in the default browser.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

INDEX="docs/build/html/index.html"
if [[ ! -f "$INDEX" ]]; then
  echo "$INDEX not found. Run scripts/build_docs.sh first." >&2
  exit 1
fi

if command -v open >/dev/null 2>&1; then
  open "$INDEX"
else
  xdg-open "$INDEX"
fi
