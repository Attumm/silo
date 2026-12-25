#!/bin/sh
# POSIX installer for Attumm/silo on macOS & Linux:
#   1) CLI static binary (`silo`) — default
#   2) Native macOS Desktop App (`Silo.app` into /Applications, quarantine-free) — `--desktop`
# Verifies SHA-256 against the official GitHub Release SHA256SUMS before installing.
#
# Usage:
#   # Install CLI binary (`silo`):
#   curl -fsSL https://attumm.github.io/silo/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/Attumm/silo/main/scripts/install.sh | sh
#
#   # Install macOS Desktop App (`Silo.app` -> /Applications/Silo.app, ready to open on macOS 11–15+):
#   curl -fsSL https://attumm.github.io/silo/install.sh | sh -s -- --desktop
#
#   # Pin a version or custom directory:
#   SILO_VERSION=v1.2.1 INSTALL_DIR="$HOME/.local/bin" sh scripts/install.sh

set -eu

REPO="Attumm/silo"
INSTALL_DIR="${INSTALL_DIR:-}"
INSTALL_APP_DIR="${INSTALL_APP_DIR:-}"
DESKTOP_MODE="${SILO_DESKTOP:-0}"
OPEN_AFTER_INSTALL=0

while [ "$#" -gt 0 ]; do
  case "$1" in
    --desktop|--app|--cask)
      DESKTOP_MODE=1
      ;;
    --open)
      DESKTOP_MODE=1
      OPEN_AFTER_INSTALL=1
      ;;
    --help|-h)
      cat <<'EOF'
Usage: install.sh [--desktop] [--open]

Options:
  (default)   Install the static `silo` CLI binary (macOS & Linux)
  --desktop   Install native `Silo.app` into /Applications on macOS (SHA-256 + codesign verified, quarantine-free)
  --open      Install `Silo.app` on macOS and launch it immediately
EOF
      exit 0
      ;;
    *)
      echo "Unknown option: $1 (use --help)" >&2
      exit 1
      ;;
  esac
  shift
done

OS_RAW="$(uname -s)"
ARCH_RAW="$(uname -m)"

case "$OS_RAW" in
  Darwin) GOOS="darwin" ;;
  Linux)  GOOS="linux" ;;
  *)
    echo "Unsupported OS: ${OS_RAW}. Download Windows installers from https://github.com/${REPO}/releases" >&2
    exit 1
    ;;
esac

case "$ARCH_RAW" in
  x86_64|amd64)   ARCH_LABEL="amd64" ;;
  arm64|aarch64)  ARCH_LABEL="arm64" ;;
  armv7l|armv7)   ARCH_LABEL="armv7" ;;
  *)
    echo "Unsupported CPU architecture: ${ARCH_RAW}" >&2
    exit 1
    ;;
esac

verify_sha256() {
  target_file="$1"
  asset_name="$2"
  sums_file="$3"

  expected_sha="$(awk -v f="$asset_name" '$2 == f || $2 == "*"f {print $1}' "$sums_file")"
  if [ -z "$expected_sha" ]; then
    echo "ERROR: ${asset_name} not found in SHA256SUMS" >&2
    exit 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual_sha="$(sha256sum "$target_file" | awk '{print $1}')"
  else
    actual_sha="$(shasum -a 256 "$target_file" | awk '{print $1}')"
  fi

  if [ "$expected_sha" != "$actual_sha" ]; then
    echo "ERROR: SHA-256 mismatch for ${asset_name}!" >&2
    echo "  expected: ${expected_sha}" >&2
    echo "  actual:   ${actual_sha}" >&2
    exit 1
  fi
  echo "SHA-256 verified (${actual_sha})."
}

if [ -n "${SILO_LOCAL_RELEASE_DIR:-}" ]; then
  VER="${SILO_VERSION:-local}"
  VER="${VER#v}"
  TAG="v${VER}"
else
  if [ -n "${SILO_VERSION:-}" ]; then
    TAG="v${SILO_VERSION#v}"
  else
    TAG="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
      | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  fi
  if [ -z "$TAG" ]; then
    echo "Failed to resolve latest release tag from https://github.com/${REPO}/releases" >&2
    exit 1
  fi
  VER="${TAG#v}"
fi

BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
TMP_DIR="$(mktemp -d)"
MNT_DIR=""
cleanup() {
  if [ -n "$MNT_DIR" ] && [ -d "$MNT_DIR" ]; then
    hdiutil detach "$MNT_DIR" -force -quiet >/dev/null 2>&1 || true
    rmdir "$MNT_DIR" >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR"
}
trap 'cleanup' EXIT INT TERM

fetch_asset() {
  fname="$1"
  dest="$2"
  if [ -n "${SILO_LOCAL_RELEASE_DIR:-}" ]; then
    cp "${SILO_LOCAL_RELEASE_DIR}/${fname}" "$dest"
  else
    curl -fsSL "${BASE_URL}/${fname}" -o "$dest"
  fi
}

if [ "$DESKTOP_MODE" = "1" ]; then
  if [ "$GOOS" != "darwin" ]; then
    echo "ERROR: --desktop installs Silo.app on macOS. On Linux, download the .AppImage or .deb from https://attumm.github.io/silo/downloads/" >&2
    exit 1
  fi

  DMG_NAME="Silo-${VER}-macOS-${ARCH_LABEL}.dmg"
  echo "Downloading ${DMG_NAME} (${TAG})..."
  fetch_asset "$DMG_NAME" "${TMP_DIR}/${DMG_NAME}"
  fetch_asset "SHA256SUMS" "${TMP_DIR}/SHA256SUMS"
  verify_sha256 "${TMP_DIR}/${DMG_NAME}" "$DMG_NAME" "${TMP_DIR}/SHA256SUMS"

  if command -v xattr >/dev/null 2>&1; then
    xattr -dr com.apple.quarantine "${TMP_DIR}/${DMG_NAME}" 2>/dev/null || true
  fi

  MNT_DIR="$(mktemp -d)"
  hdiutil attach "${TMP_DIR}/${DMG_NAME}" -readonly -nobrowse -mountpoint "$MNT_DIR" >/dev/null
  if [ ! -d "${MNT_DIR}/Silo.app" ]; then
    echo "ERROR: Mounted ${DMG_NAME} does not contain Silo.app" >&2
    exit 1
  fi

  if command -v codesign >/dev/null 2>&1; then
    codesign --verify --deep --strict "${MNT_DIR}/Silo.app"
  fi

  if [ -z "$INSTALL_APP_DIR" ]; then
    if [ -w "/Applications" ]; then
      INSTALL_APP_DIR="/Applications"
    else
      INSTALL_APP_DIR="${HOME}/Applications"
      mkdir -p "$INSTALL_APP_DIR"
    fi
  else
    mkdir -p "$INSTALL_APP_DIR"
  fi

  APP_DEST="${INSTALL_APP_DIR}/Silo.app"
  rm -rf "$APP_DEST"
  ditto "${MNT_DIR}/Silo.app" "$APP_DEST"
  if command -v xattr >/dev/null 2>&1; then
    xattr -dr com.apple.quarantine "$APP_DEST" 2>/dev/null || true
  fi
  if command -v codesign >/dev/null 2>&1; then
    codesign --verify --deep --strict "$APP_DEST"
  fi

  echo "Installed macOS Desktop App: ${APP_DEST} (v${VER})"
  if [ "$OPEN_AFTER_INSTALL" = "1" ]; then
    open "$APP_DEST"
  fi
  exit 0
fi

TARBALL="silo_${VER}_${GOOS}_${ARCH_LABEL}.tar.gz"
echo "Downloading ${TARBALL} (${TAG})..."
fetch_asset "$TARBALL" "${TMP_DIR}/${TARBALL}"
fetch_asset "SHA256SUMS" "${TMP_DIR}/SHA256SUMS"
verify_sha256 "${TMP_DIR}/${TARBALL}" "$TARBALL" "${TMP_DIR}/SHA256SUMS"

tar -xzf "${TMP_DIR}/${TARBALL}" -C "$TMP_DIR"

if [ -z "$INSTALL_DIR" ]; then
  if [ "$GOOS" = "darwin" ] && [ -d "/opt/homebrew/bin" ] && [ -w "/opt/homebrew/bin" ] && case ":${PATH}:" in *":/opt/homebrew/bin:"*) true ;; *) false ;; esac; then
    INSTALL_DIR="/opt/homebrew/bin"
  elif [ -w "/usr/local/bin" ]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
    mkdir -p "$INSTALL_DIR"
  fi
else
  mkdir -p "$INSTALL_DIR"
fi

install -m 0755 "${TMP_DIR}/silo" "${INSTALL_DIR}/silo"
if [ "$GOOS" = "darwin" ] && command -v xattr >/dev/null 2>&1; then
  xattr -d com.apple.quarantine "${INSTALL_DIR}/silo" 2>/dev/null || true
fi

echo "Installed CLI: $("${INSTALL_DIR}/silo" -version) -> ${INSTALL_DIR}/silo"
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "NOTE: ${INSTALL_DIR} is not in your current PATH. Add it with:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
