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

cp "$ROOT/scripts/install.sh" "$ROOT/docs/static/install.sh"
chmod 0755 "$ROOT/scripts/install.sh" "$ROOT/docs/static/install.sh"

OUT_DIR="$ROOT/docs/build/html"
rm -rf "$OUT_DIR"

hugo \
  --source "$ROOT/docs" \
  --destination "$OUT_DIR" \
  --cleanDestinationDir \
  --minify \
  --panicOnWarning

touch "$OUT_DIR/.nojekyll"

# Quality Gate: verify every local <link>, <script>, <a href>, data-search-index,
# and index.json URL resolves to a real generated file under /silo/ (catching any
# doubled /silo/silo/ or broken internal link before deployment).
python3 - "$OUT_DIR" <<'PY'
import html.parser, json, pathlib, sys, urllib.parse

out_dir = pathlib.Path(sys.argv[1]).resolve()
base_prefix = "/silo/"
errors = []

class LinkChecker(html.parser.HTMLParser):
    def __init__(self, page_path: pathlib.Path):
        super().__init__()
        self.page_path = page_path

    def handle_starttag(self, tag, attrs):
        for attr, val in attrs:
            if attr in ("href", "src", "data-search-index") and val:
                check_ref(self.page_path, f"<{tag} {attr}={val!r}>", val)

def check_ref(source_file: pathlib.Path, ctx: str, ref: str):
    parsed = urllib.parse.urlsplit(ref)
    if parsed.scheme or parsed.netloc or ref.startswith("#") or ref.startswith("mailto:"):
        return
    path = parsed.path
    if "/silo/silo/" in path or path.startswith("./silo/") or "../silo/" in path:
        errors.append(f"{source_file}: doubled /silo/ subpath in {ctx}")
        return
    if path.startswith(base_prefix):
        rel = path[len(base_prefix):]
        target = (out_dir / rel).resolve()
    elif path.startswith("/"):
        errors.append(f"{source_file}: root-relative URL missing {base_prefix} prefix in {ctx}")
        return
    else:
        target = (source_file.parent / path).resolve()

    if target.is_dir():
        target = target / "index.html"
    if not target.is_file():
        errors.append(f"{source_file}: broken target {ctx} -> {target} does not exist")

html_files = list(out_dir.rglob("*.html"))
if not html_files:
    raise SystemExit("FAIL: no HTML files generated in docs/build/html")

for hf in html_files:
    parser = LinkChecker(hf)
    parser.feed(hf.read_text(encoding="utf-8"))

idx_json = out_dir / "index.json"
if not idx_json.is_file():
    errors.append(f"missing {idx_json}")
else:
    for entry in json.loads(idx_json.read_text(encoding="utf-8")):
        check_ref(idx_json, f"index.json[{entry.get('title')!r}]", entry.get("url", ""))

if errors:
    for e in errors:
        print("DOCS GATE FAIL:", e, file=sys.stderr)
    raise SystemExit(1)

print(f"  [OK] Verified all internal links, CSS/JS assets, and search URLs across {len(html_files)} HTML pages")
PY

echo "Hugo documentation built cleanly (v${HUGO_SILO_VERSION}) -> ${OUT_DIR}/index.html"
