#!/bin/sh
# POSIX installer for Attumm/silo prebuilt static binaries (macOS & Linux).
# Verifies SHA-256 against the official GitHub Release SHA256SUMS before installing.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/Attumm/silo/master/scripts/install.sh | sh
#   SILO_VERSION=v1.0.0 INSTALL_DIR="$HOME/.local/bin" sh scripts/install.sh

set -eu

REPO="Attumm/silo"
INSTALL_DIR="${INSTALL_DIR:-}"

OS_RAW="$(uname -s)"
ARCH_RAW="$(uname -m)"

case "$OS_RAW" in
  Darwin) GOOS="darwin" ;;
  Linux)  GOOS="linux" ;;
  *)
    echo "Unsupported OS: ${OS_RAW}. Download Windows .zip archives from https://github.com/${REPO}/releases" >&2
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
TARBALL="silo_${VER}_${GOOS}_${ARCH_LABEL}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

echo "Downloading ${TARBALL} (${TAG})..."
curl -fsSL "${BASE_URL}/${TARBALL}" -o "${TMP_DIR}/${TARBALL}"
curl -fsSL "${BASE_URL}/SHA256SUMS" -o "${TMP_DIR}/SHA256SUMS"

EXPECTED_SHA="$(awk -v f="$TARBALL" '$2 == f || $2 == "*"f {print $1}' "${TMP_DIR}/SHA256SUMS")"
if [ -z "$EXPECTED_SHA" ]; then
  echo "ERROR: ${TARBALL} not found in SHA256SUMS" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL_SHA="$(sha256sum "${TMP_DIR}/${TARBALL}" | awk '{print $1}')"
else
  ACTUAL_SHA="$(shasum -a 256 "${TMP_DIR}/${TARBALL}" | awk '{print $1}')"
fi

if [ "$EXPECTED_SHA" != "$ACTUAL_SHA" ]; then
  echo "ERROR: SHA-256 mismatch for ${TARBALL}!" >&2
  echo "  expected: ${EXPECTED_SHA}" >&2
  echo "  actual:   ${ACTUAL_SHA}" >&2
  exit 1
fi
echo "SHA-256 verified (${ACTUAL_SHA})."

tar -xzf "${TMP_DIR}/${TARBALL}" -C "$TMP_DIR"

if [ -z "$INSTALL_DIR" ]; then
  if [ -w "/usr/local/bin" ]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
    mkdir -p "$INSTALL_DIR"
  fi
fi

install -m 0755 "${TMP_DIR}/silo" "${INSTALL_DIR}/silo"
echo "Installed: $("${INSTALL_DIR}/silo" -version) -> ${INSTALL_DIR}/silo"
