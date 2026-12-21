#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# SILO QUALITY GATE & NON-NEGOTIABLE ARCHITECTURAL CONTRACT
# ==============================================================================
#
# INVARIANT (NEVER WEAKEN OR CHANGE):
#   Cache (immutable atomic.Pointer[Snapshot]) is the centerpiece of silo's
#   architecture. Its purpose is to DECOUPLE inbound web/API traffic from host
#   OS syscalls and upstream storage calls so a single silo container scales to
#   millions of API calls per hour.
#
# TECHNICAL REASONING:
#   In containerized architectures (Docker, Kubernetes, Podman), filesystem
#   metadata syscalls (openat, getdents64, newfstatat) are the primary scaling
#   bottleneck: every syscall pays user->kernel transition overhead (KPTI /
#   Spectre mitigations), seccomp-bpf & LSM filtering, OverlayFS/union-mount
#   layer lookups or virtiofs/FUSE/CSI volume bridge hops, and kernel VFS
#   dcache/inode lock contention (or paid/rate-limited S3 LIST/HEAD calls).
#
#   By restricting storage walks strictly to the background sync loop
#   (configured via -sync / SYNC) and advancing Cycle only when synced entries
#   actually change:
#     1. Host metadata syscalls are O(1) bounded by config (-sync), NEVER by
#        incoming web traffic (0 metadata syscalls across millions of calls/hr).
#     2. Every catalog, search, feed, HEAD, WebDAV PROPFIND, S3 List/HeadObject,
#        DLNA Browse/Search, and OpenSubsonic browse/search request resolves
#        100% in user-space RAM with lock-free Snapshot reads.
#     3. Path-traversal and 404 floods terminate in nanoseconds in Go memory
#        without probing the host kernel or filesystem.
#
#   Enforced mechanically in internal/server/arch_gate_test.go (Gate 1B + 1D):
#     - Static AST ban on /resync routes, HTTP-triggered Walk/SyncOnce, HTTP
#       Cache mutations, and os.* metadata syscalls in Snapshot view modules.
#     - Runtime zero-syscall proof: deletes the entire backing directory from
#       disk + arms a fail-on-touch Storage trap after SyncOnce, then exercises
#       43 HTTP/protocol endpoints from Snapshot alone.
#     - Parallel throughput/allocation benchmarks + CPU/memory pprof gate
#       proving 0-alloc Snapshot reads, >10,000,000 calls/hr HTTP capacity, and
#       zero os.Stat/ReadDir/Open calls in hot-path profiles.
# ==============================================================================

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Ensure Homebrew / local ffmpeg & go binaries are on PATH when run locally on macOS/Linux
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:${PATH}"

MIN_COVERAGE="${MIN_COVERAGE:-80.0}"
FUZZ_SECONDS="${FUZZ_SECONDS:-3s}"
BENCH_TIME="${BENCH_TIME:-200ms}"

echo "=================================================================="
echo "[GATE 1A] Go Formatting, Zero-Dependency Invariant & Cross-OS Vet"
echo "=================================================================="
UNFORMATTED="$(gofmt -l cmd internal web)"
if [[ -n "$UNFORMATTED" ]]; then
  echo "FAIL: Unformatted Go files detected:"
  echo "$UNFORMATTED"
  exit 1
fi

if compgen -G "*.go" >/dev/null || compgen -G "*.m" >/dev/null || compgen -G "*.c" >/dev/null; then
  echo "FAIL: Root-level .go/.m/.c source files detected (all Go/C/ObjC sources must live under cmd/, internal/, or web/)!"
  ls -la *.go *.m *.c 2>/dev/null || true
  exit 1
fi

if ! cmp -s VERSION internal/config/VERSION; then
  echo "FAIL: VERSION and internal/config/VERSION are out of sync!"
  exit 1
fi

if grep -Eq '^[[:space:]]*require' go.mod; then
  echo "FAIL: External dependency found in go.mod (silo must remain 100% Go stdlib)!"
  cat go.mod
  exit 1
fi

CATALOG_IMPORTS="$(go list -f '{{join .Imports "\n"}}' ./internal/catalog)"
if echo "$CATALOG_IMPORTS" | grep -Eq '^(os|os/exec|github\.com/Attumm/silo/internal/storage)$'; then
  echo "FAIL: internal/catalog imported forbidden OS/storage package:"
  echo "$CATALOG_IMPORTS"
  exit 1
fi

go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 go build -o /tmp/silo-gate-bin ./cmd/silo
rm -f /tmp/silo-gate-bin
echo "  [OK] gofmt clean, VERSION synced, 0 external deps, catalog pure-RAM imports, cross-OS go vet & CGO_ENABLED=0 build passed"

echo ""
echo "=================================================================="
echo "[GATE 1B] Go Race Detector, Cache Syscall-Decoupling Invariants & Coverage (>= ${MIN_COVERAGE}%)"
echo "=================================================================="
COV_FILE="$(mktemp -t silo-cov.XXXXXX)"
CPU_PROF="$(mktemp -t silo-cpu.XXXXXX)"
MEM_PROF="$(mktemp -t silo-mem.XXXXXX)"
BENCH_OUT="$(mktemp -t silo-bench.XXXXXX)"
TEST_BIN="$(mktemp -t silo-testbin.XXXXXX)"
cleanup_temps() {
  rm -f "$COV_FILE" "$CPU_PROF" "$MEM_PROF" "$BENCH_OUT" "$TEST_BIN"
}
trap 'cleanup_temps' EXIT

COVER_PKGS="./internal/config,./internal/pathutil,./internal/catalog,./internal/storage,./internal/syncer,./internal/protocol/...,./internal/server,./internal/desktop"
go test -race -shuffle=on -covermode=atomic -coverpkg="$COVER_PKGS" -coverprofile="$COV_FILE" ./...
TOTAL_COV="$(go tool cover -func="$COV_FILE" | awk '/^total:/ {gsub(/%/, "", $3); print $3}')"
echo "  [OK] Cache AST + destroyed-disk zero-syscall trap tests passed under -race"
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
for spec in \
  "./internal/pathutil:FuzzSafeJoinBaseAndCleanFilename" \
  "./internal/protocol/s3api:FuzzAWSChunkedReaderNoGoroutineLeak" \
  "./internal/protocol/dlna:FuzzDLNASOAPAndSSDPParsers" \
  "./internal/server:FuzzConvertSRTToVTTAndPropfind"
do
  pkg="${spec%%:*}"
  target="${spec##*:}"
  echo "  -> go test -fuzz=^${target}$ -fuzztime=${FUZZ_SECONDS} ${pkg}"
  go test -run="^$" -fuzz="^${target}$" -fuzztime="${FUZZ_SECONDS}" "$pkg"
done

echo ""
echo "=================================================================="
echo "[GATE 1D] Cache Syscall-Decoupling Benchmarks (>= 10M calls/hr) & CPU/Heap Profiling"
echo "=================================================================="
go test -run="^$" -bench="^BenchmarkCacheDecoupled_" -benchmem -benchtime="${BENCH_TIME}" \
  -o "$TEST_BIN" -cpuprofile="$CPU_PROF" -memprofile="$MEM_PROF" ./internal/server | tee "$BENCH_OUT"

# 1. SnapshotGetParallel must remain 0 B/op and 0 allocs/op (pure lock-free RAM lookup).
awk '
  /^BenchmarkCacheDecoupled_SnapshotGetParallel/ {
    found = 1
    for (i = 1; i <= NF; i++) {
      if ($i == "ns/op") ns = $(i-1) + 0.0
      if ($i == "B/op") bytes = $(i-1) + 0
      if ($i == "allocs/op") allocs = $(i-1) + 0
    }
    if (bytes != 0 || allocs != 0) {
      printf "FAIL: SnapshotGetParallel allocated memory (%d B/op, %d allocs/op); must be 0 B/op, 0 allocs/op!\n", bytes, allocs
      exit 1
    }
    if (ns > 250.0) {
      printf "FAIL: SnapshotGetParallel latency %.2f ns/op regressed above 250 ns/op ceiling!\n", ns
      exit 1
    }
  }
  END {
    if (!found) {
      print "FAIL: BenchmarkCacheDecoupled_SnapshotGetParallel did not run!"
      exit 1
    }
  }
' "$BENCH_OUT"

# 2. HTTP metadata handlers (Cycle + S3 HeadObject) must easily exceed 10,000,000 calls/hr (< 360,000 ns/op).
awk '
  /^BenchmarkCacheDecoupled_(CycleHTTPParallel|HeadObjectHTTPParallel)/ {
    count++
    for (i = 1; i <= NF; i++) {
      if ($i == "ns/op") ns = $(i-1) + 0.0
    }
    calls_per_hr = (3600.0 * 1e9) / ns
    if (ns > 360000.0) {
      printf "FAIL: %s latency %.0f ns/op (%.1fM calls/hr) fell below 10M calls/hr floor!\n", $1, ns, calls_per_hr / 1e6
      exit 1
    }
    printf "  [OK] %s: %.0f ns/op (~%.0fM calls/hour, 0 syscalls)\n", $1, ns, calls_per_hr / 1e6
  }
  END {
    if (count < 2) {
      print "FAIL: HTTP metadata benchmarks did not complete!"
      exit 1
    }
  }
' "$BENCH_OUT"

# 3. Validate CPU & memory pprof artifacts and confirm zero filesystem metadata syscalls in hot profile.
CPU_TOP="$(go tool pprof -top -nodecount=25 "$CPU_PROF")"
MEM_TOP="$(go tool pprof -alloc_space -top -nodecount=15 "$MEM_PROF")"
if echo "$CPU_TOP" | grep -Eq 'os\.(Stat|Lstat|ReadDir|ReadFile|Open)|LocalStorage\)\.(Open|Walk)|LocalStorage\.(Open|Walk)'; then
  echo "FAIL: Host filesystem syscall detected in Cache hot-path CPU profile!"
  echo "$CPU_TOP"
  exit 1
fi
if [[ -z "$MEM_TOP" ]]; then
  echo "FAIL: Empty heap profile output from go tool pprof!"
  exit 1
fi
echo "  [OK] CPU & heap pprof profiles verified (0 host filesystem syscalls on hot path)"

echo ""
echo "=================================================================="
echo "[GATE 1E] Granary Amber Desktop UI, Responsive Web UI & Multi-Size Icon Contract Gates"
echo "=================================================================="
python3 scripts/granary_amber_contract.py

echo ""
echo "=================================================================="
echo "[GATE 1F] Granary Amber Phase 2: /modern/ Browser Web UI, 2x Screenshots & Hugo Website Contract Gates"
echo "=================================================================="
python3 scripts/granary_amber_web_docs_contract.py

if [[ "${SKIP_DOCKER:-0}" == "1" ]]; then
  echo "SKIP_DOCKER=1 set; skipping Docker multi-container + Playwright gates."
  exit 0
fi

echo ""
echo "=================================================================="
echo "[GATE 2 & 3] Independent Docker Conformance + SeaweedFS S3 + litmus + go-subsonic + Playwright E2E"
echo "=================================================================="
cleanup_docker() {
  docker compose -f docker-compose.test.yml down -v --remove-orphans >/dev/null 2>&1 || true
}
trap 'cleanup_temps; cleanup_docker' EXIT

cleanup_docker
docker compose -f docker-compose.test.yml build
docker compose -f docker-compose.test.yml run --rm tester
cleanup_docker

echo ""
echo "=================================================================="
echo "QUALITY GATE PASSED (Static + Race + Zero-Syscall Cache + ${TOTAL_COV}% Cov + Fuzz + Bench/Pprof + Docker + UI)"
echo "=================================================================="
