#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Ensure Homebrew / local ffmpeg & go binaries are on PATH when run locally on macOS/Linux
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:${PATH}"

MIN_COVERAGE="${MIN_COVERAGE:-80.0}"
FUZZ_SECONDS="${FUZZ_SECONDS:-3s}"

echo "=================================================================="
echo "[GATE 1A] Go Formatting, Zero-Dependency Invariant & Cross-OS Vet"
echo "=================================================================="
UNFORMATTED="$(gofmt -l *.go)"
if [[ -n "$UNFORMATTED" ]]; then
  echo "FAIL: Unformatted Go files detected:"
  echo "$UNFORMATTED"
  exit 1
fi

if grep -Eq '^[[:space:]]*require' go.mod; then
  echo "FAIL: External dependency found in go.mod (silo must remain 100% Go stdlib)!"
  cat go.mod
  exit 1
fi

go vet ./...
GOOS=linux GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 go build -o /tmp/silo-gate-bin .
rm -f /tmp/silo-gate-bin
echo "  [OK] gofmt clean, 0 external deps in go.mod, cross-OS go vet & CGO_ENABLED=0 static build passed"

echo ""
echo "=================================================================="
echo "[GATE 1B] Go Race Detector, Shuffle & Coverage Floor (>= ${MIN_COVERAGE}%)"
echo "=================================================================="
COV_FILE="$(mktemp -t silo-cov.XXXXXX)"
trap 'rm -f "$COV_FILE"' EXIT

go test -race -shuffle=on -covermode=atomic -coverprofile="$COV_FILE" ./...
TOTAL_COV="$(go tool cover -func="$COV_FILE" | awk '/^total:/ {gsub(/%/, "", $3); print $3}')"
echo "  Total statement coverage: ${TOTAL_COV}% (required >= ${MIN_COVERAGE}%)"

awk -v got="$TOTAL_COV" -v want="$MIN_COVERAGE" 'BEGIN {
  if (got + 0.0 < want + 0.0) {
    printf "FAIL: Statement coverage %.1f%% is below minimum threshold %.1f%%\n", got, want
    exit 1
  }
}'

echo ""
echo "=================================================================="
echo "[GATE 1C] Native Go Fuzzing (${FUZZ_SECONDS} per parser target)"
echo "=================================================================="
for target in \
  FuzzSafeJoinBaseAndCleanFilename \
  FuzzAWSChunkedReaderNoGoroutineLeak \
  FuzzDLNASOAPAndSSDPParsers \
  FuzzConvertSRTToVTTAndPropfind
do
  echo "  -> go test -fuzz=^${target}$ -fuzztime=${FUZZ_SECONDS}"
  go test -run="^$" -fuzz="^${target}$" -fuzztime="${FUZZ_SECONDS}" .
done

if [[ "${SKIP_DOCKER:-0}" == "1" ]]; then
  echo "SKIP_DOCKER=1 set; skipping Docker multi-container + Playwright gates."
  exit 0
fi

echo ""
echo "=================================================================="
echo "[GATE 2 & 3] Independent Docker Conformance + MinIO + litmus + go-subsonic + Playwright E2E"
echo "=================================================================="
cleanup_docker() {
  docker compose -f docker-compose.test.yml down -v --remove-orphans >/dev/null 2>&1 || true
}
trap 'rm -f "$COV_FILE"; cleanup_docker' EXIT

cleanup_docker
docker compose -f docker-compose.test.yml build
docker compose -f docker-compose.test.yml run --rm tester
cleanup_docker

echo ""
echo "=================================================================="
echo "QUALITY GATE PASSED (Static + Race + ${TOTAL_COV}% Coverage + Fuzz + Docker Protocols + Playwright UI)"
echo "=================================================================="
