# Enforced Quality Gate & Benchmarks

Every pull request, pre-release branch, and release tag is gated by `scripts/quality-gate.sh` (`make quality-gate`):

## Gate 1 — Go Static, Race, Zero-Syscall `Cache` Invariants, Fuzzing & `pprof`

1. **Gate 1A (Static & Zero-Dependency Check)**: `gofmt -l *.go`, `0` external `require` entries in `go.mod`, cross-OS `go vet` (`darwin`, `linux`, `windows`), and `CGO_ENABLED=0` static compilation.
2. **Gate 1B (Race Detector, Zero-Syscall `Cache` Proofs & ≥80% Coverage)**:
   - **AST Static Proof (`arch_gate_test.go`)**: Parses all production `.go` files to ban `/resync` routes, HTTP-triggered storage walks, HTTP `Cache` mutations, and `os.*` metadata syscalls in `Snapshot` view modules.
   - **Destroyed-Disk Runtime Trap**: Runs `syncOnce` once, deletes the backing directory with `os.RemoveAll`, swaps `ActiveStorage` for a fail-on-touch trap, and verifies all **39 HTTP/protocol/search/HEAD/404 endpoints** succeed purely from `Snapshot` RAM.
3. **Gate 1C (Native Fuzzing)**: Fuzzes path canonicalization (`FuzzSafeJoinBaseAndCleanFilename`), AWS SigV4 chunked streaming (`FuzzAWSChunkedReaderNoGoroutineLeak`), DLNA SOAP/SSDP parsers (`FuzzDLNASOAPAndSSDPParsers`), and SRT/WebDAV XML parsers (`FuzzConvertSRTToVTTAndPropfind`).
4. **Gate 1D (Throughput Benchmarks & CPU/Heap `pprof`)**:
   - Enforces **`0 B/op, 0 allocs/op`** on parallel `Cache.Get` (`< 1 ns/op` on Apple Silicon).
   - Enforces **`> 10,000,000` HTTP calls/hour** on `/cycle/` and S3 `HeadObject` (`~1.8B–2.8B` calls/hour measured) and verifies `go tool pprof` hot-path profiles contain **zero** `os.Stat`/`ReadDir`/`Open` syscalls.

## Gate 2 — Multi-Container Protocol Conformance (`docker-compose.test.yml`)

Runs unmodified real-world client stacks in an isolated container network against `silo`:

- **DLNA / UPnP**: `gssdp-discover` multicast + `async-upnp-client` + `ffmpeg` Range seek decode.
- **OpenSubsonic**: Upstream `supersonic-app/go-subsonic` client + `xmllint --schema` across 31 XML endpoints.
- **WebDAV**: `libneon` `litmus` + `cadaver` + `rclone copy` mirror on `%`/`+`/Unicode filenames.
- **S3**: `silo-s3` (`-backend=s3`) against real SeaweedFS SigV4 + `boto3` SigV4 against `/s3/`.

## Gate 3 — Headless Chromium Playwright E2E (`docker-test/ui_e2e.py`)

Tests all 6 bundled UIs (`/`, `/modern/`, `/themeforest/`, `/codrops/`, `/classic/`, `/legacy/`) in headless Chromium with zero console/page errors, zero sidecar leaks, and verified `1280x720` `<video>` frame decoding.
