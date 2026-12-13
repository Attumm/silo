#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:${PATH}"

RAW_VERSION="${1:-$(tr -d '[:space:]' < VERSION)}"
VERSION="${RAW_VERSION#v}"
if [[ -z "$VERSION" ]]; then
  echo "FAIL: Empty release version" >&2
  exit 1
fi

OUT_DIR="${OUT_DIR:-$ROOT/dist}"
STAGING_ROOT="$(mktemp -d -t silo-release.XXXXXX)"
trap 'rm -rf "$STAGING_ROOT"' EXIT

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"

TARGETS=(
  "darwin:arm64::darwin_arm64:tar.gz"
  "darwin:amd64::darwin_amd64:tar.gz"
  "linux:amd64::linux_amd64:tar.gz"
  "linux:arm64::linux_arm64:tar.gz"
  "linux:arm:7:linux_armv7:tar.gz"
  "windows:amd64::windows_amd64:zip"
  "windows:arm64::windows_arm64:zip"
)

IS_GNU_TAR=0
if tar --version 2>/dev/null | grep -q 'GNU tar'; then
  IS_GNU_TAR=1
fi
SOURCE_EPOCH="$(git log -1 --format=%ct 2>/dev/null || date +%s)"

HOST_GOOS="$(go env GOOS)"
HOST_GOARCH="$(go env GOARCH)"

echo "=================================================================="
echo "Building silo v${VERSION} static distributions -> ${OUT_DIR}"
echo "=================================================================="

for spec in "${TARGETS[@]}"; do
  IFS=':' read -r goos goarch goarm label ext <<< "$spec"
  bin_name="silo"
  if [[ "$goos" == "windows" ]]; then
    bin_name="silo.exe"
  fi

  pkg_name="silo_${VERSION}_${label}"
  stage_dir="${STAGING_ROOT}/${pkg_name}"
  mkdir -p "$stage_dir"

  echo "  -> Compiling ${goos}/${goarch}${goarm:+v${goarm}} (${pkg_name}.${ext})"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
    go build -trimpath \
    -ldflags="-s -w -buildid= -X main.version=${VERSION}" \
    -o "${stage_dir}/${bin_name}" .

  cp LICENSE README.md "$stage_dir/"

  # Smoke-test native host target binary right after compilation
  if [[ "$goos" == "$HOST_GOOS" && "$goarch" == "$HOST_GOARCH" && -z "$goarm" ]]; then
    got_banner="$("${stage_dir}/${bin_name}" -version)"
    echo "     [smoke-test] ${got_banner}"
    if [[ "$got_banner" != *"silo v${VERSION}"* ]]; then
      echo "FAIL: Expected banner to contain 'silo v${VERSION}', got '${got_banner}'" >&2
      exit 1
    fi
  fi

  archive_path="${OUT_DIR}/${pkg_name}.${ext}"
  if [[ "$ext" == "tar.gz" ]]; then
    if [[ "$IS_GNU_TAR" -eq 1 ]]; then
      tar --sort=name --mtime="@${SOURCE_EPOCH}" --owner=0 --group=0 --numeric-owner \
        -C "$stage_dir" -czf "$archive_path" "$bin_name" LICENSE README.md
    else
      COPYFILE_DISABLE=1 tar -C "$stage_dir" -czf "$archive_path" "$bin_name" LICENSE README.md
    fi
  else
    python3 - "$stage_dir" "$archive_path" "$bin_name" <<'PY'
import os, sys, zipfile
stage_dir, archive_path, bin_name = sys.argv[1], sys.argv[2], sys.argv[3]
with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for fname in (bin_name, "LICENSE", "README.md"):
        full = os.path.join(stage_dir, fname)
        info = zipfile.ZipInfo(fname, date_time=(2026, 1, 1, 0, 0, 0))
        info.compress_type = zipfile.ZIP_DEFLATED
        info.external_attr = (0o755 if fname.endswith(".exe") else 0o644) << 16
        with open(full, "rb") as f:
            zf.writestr(info, f.read())
PY
  fi
done

echo "  -> Packaging cross-OS Silo Desktop GUI bundles (macOS .app, Windows GUI .exe, Linux Desktop)"
python3 scripts/package_desktop.py "$VERSION" "$OUT_DIR" "$STAGING_ROOT/desktop"

echo "  -> Generating and verifying SHA256SUMS"
(
  cd "$OUT_DIR"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum silo_* Silo-Desktop_* > SHA256SUMS
    sha256sum -c SHA256SUMS
  else
    shasum -a 256 silo_* Silo-Desktop_* > SHA256SUMS
    shasum -a 256 -c SHA256SUMS
  fi
)

echo "  -> Rendering Homebrew & Scoop package-manager manifests"
python3 scripts/render_store_manifests.py "$VERSION" "$OUT_DIR/SHA256SUMS" "$STAGING_ROOT/stores"
mkdir -p "$OUT_DIR/stores"
cp -R "$STAGING_ROOT/stores/"* "$OUT_DIR/stores/"

echo "=================================================================="
echo "Built $(ls -1 "$OUT_DIR"/silo_* "$OUT_DIR"/Silo-Desktop_* | wc -l | tr -d ' ') release archives + SHA256SUMS + store manifests"
echo "=================================================================="
