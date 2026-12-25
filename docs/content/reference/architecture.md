---
title: "Architecture & Quality Gate"
linkTitle: "Architecture & Quality Gate"
description: "Why every request is served from an in-memory snapshot, how that keeps Silo fast under online traffic, and the gates every change must pass."
weight: 4
badge: "Reference"
---

## Core Architecture & Security Model

1. **Opaque Key Abstraction (No Raw Filesystem Paths)**: Clients never address OS paths directly. Every item is resolved against `Snapshot` (`internal/catalog`) using an encoded key (`/detail/<key>`, `/content/<key>`, `/delete/<key>`), while folder hierarchy is represented as a virtual slice `Directories []string`. This prevents path traversal by construction and maps 1-to-1 onto both filesystems and S3 key prefixes.
2. **Syscall-Decoupled `Cache` (`Snapshot`) — The Architectural Centerpiece**: HTTP requests **never** mutate `Cache` or trigger disk/bucket scans. In containerized architectures (Docker/Kubernetes/OverlayFS/seccomp-bpf/virtiofs/CSI/S3), filesystem metadata syscalls (`openat`, `getdents64`, `fstatat`) are the primary scaling bottleneck. By confining storage walks strictly to the `-sync`-configured background loop (`internal/syncer`: `Syncer.Run` → `Syncer.SyncOnce`) and advancing `Cycle` only when entries actually change, backend metadata I/O is `O(1)` bounded by config rather than web traffic — allowing a single `silo` binary to serve millions of catalog, search, feed, `HEAD`, WebDAV `PROPFIND`, S3 `List`/`HeadObject`, DLNA, and OpenSubsonic calls per hour purely from lock-free user-space RAM with zero host syscalls. `internal/catalog` has zero `os` or `storage` imports, and `internal/server` + `internal/protocol/*` receive read-only `catalog.Reader` so HTTP catalog mutation is impossible at compile time.
3. **One Query Engine, Many Standard Views**: Every collection endpoint (`/list/`, `/list/group/`, `/list/xspf/`, `/list/m3u/`, `/list/rss/`, `/list/opds/`, `/items`) accepts the exact same query parameters.
4. **Idiomatic `cmd/` Entrypoints & Zero External Dependencies**: `cmd/silo` compiles into a pure-Go ~3.6 MB static CLI server (`CGO_ENABLED=0`), while `cmd/silo-desktop` compiles into a ~4–10 MB native desktop app (`WKWebView` / `WebView2` / `WebKit2GTK` + system tray) with embedded static web assets (`//go:embed`) and zero external Go dependencies (`go.mod` has 0 `require` entries) and zero npm/Node build steps.

## Enforced Quality Gate (`make quality-gate`, `.github/workflows/ci.yml`, `.githooks/pre-push`)
Every commit is gated by [scripts/quality-gate.sh](https://github.com/Attumm/silo/blob/main/scripts/quality-gate.sh) and [scripts/e2e_artifacts.py](https://github.com/Attumm/silo/blob/main/scripts/e2e_artifacts.py) (locally via `make quality-gate` / `make test-artifacts` / `make hooks` and in GitHub Actions via [.github/workflows/ci.yml](https://github.com/Attumm/silo/blob/main/.github/workflows/ci.yml)):

1. **Gate 1 — Go Static, Race, Syscall-Decoupled `Cache` Invariants, ≥80% Coverage, Fuzzing, Benchmarks & `pprof`**:
   - `gofmt -l cmd internal web` clean, zero root `.go`/`.m`/`.c` files, `VERSION` parity, 0 external `require` entries in `go.mod`, pure-RAM `internal/catalog` import check, cross-OS `go vet` (`linux`/`darwin`/`windows`), and `CGO_ENABLED=0` static build (`./cmd/silo`).
   - **Permanent `Cache` Syscall-Decoupling Gate ([internal/server/arch_gate_test.go](https://github.com/Attumm/silo/blob/main/internal/server/arch_gate_test.go))**: Recursive AST verification across `cmd/`, `internal/`, and `web/` banning `/resync` routes, HTTP-triggered storage walks, HTTP `Cache` mutations, and `os.*` metadata syscalls in `Snapshot` view modules; plus a runtime proof that deletes the entire backing directory from disk and arms a fail-on-touch `Storage` trap after `SyncOnce`, verifying all 43 catalog/search/feed/`HEAD`/WebDAV/S3/DLNA/Subsonic endpoints serve 100% from RAM.
   - `go test -race -shuffle=on -covermode=atomic` with an enforced **≥80% statement coverage** threshold across all core packages.
   - 4 native Go fuzz targets (`FuzzSafeJoinBaseAndCleanFilename`, `FuzzAWSChunkedReaderNoGoroutineLeak`, `FuzzDLNASOAPAndSSDPParsers`, `FuzzConvertSRTToVTTAndPropfind`).
   - Parallel hot-path benchmarks (`BenchmarkCacheDecoupled_*`, `make bench`) + CPU & heap `pprof` validation (`make profile`) enforcing `0 B/op, 0 allocs/op` lock-free `Snapshot` lookups, `>10,000,000` calls/hour HTTP metadata throughput, and zero host filesystem syscalls in hot profiles.
2. **Gate 2 — Independent Multi-Container Protocol Conformance (`docker-compose.test.yml`)**:
   - **DLNA / UPnP**: `gssdp-discover` live UDP multicast (`239.255.255.250:1900`), `async-upnp-client` (`GetProtocolInfo`, `GetSystemUpdateID` 32-bit `ui4`, `BrowseDirectChildren`, `BrowseMetadata`, SCPD `Search`, Faults `401`/`701`, Samsung `CaptionInfo.sec`, `TimeSeekRange.dlna.org`), and `ffmpeg` HTTP Range seek decode.
   - **OpenSubsonic**: Compiled upstream **`supersonic-app/go-subsonic`** Go client (salted MD5 `t`+`s` auth, bad-password rejection, `GetArtists` `"Daft Punk"`, `GetAlbum` track order `[2, 3, 11]`, `Search3("Daft Punk")`, 64×64 JPEG `GetCoverArt` decode, `Stream`) + `xmllint --schema` across 31 XML responses.
   - **WebDAV**: `libneon` `litmus` + `cadaver` C client + RFC 4918 `200`/`404` multi-propstat + `rclone copy` mirror on Unicode/`%`/`+` filenames.
   - **S3 (Inbound + Outbound SigV4)**: `silo-s3` (`-backend=s3`) indexing a real SeaweedFS S3 server with enforced AWS SigV4 on special-character keys (`+`, `&`, spaces, `東京`) + `boto3` SigV4 against outbound `/s3/`.
   - **Feeds & `/remux/`**: Strict XML parse of `XSPF`/`RSS`/`OPDS` (asserting 0 `.meta.json` or `.cover.jpg` leakage) + full `ffmpeg` decode of `/remux/` on both `.mkv` and non-faststart `.mp4`.
3. **Gate 3 — Headless Chromium Playwright E2E (`docker-test/ui_e2e.py`)**:
   - Exercises all 6 bundled UIs (`/`, `/modern/`, `/themeforest/`, `/codrops/`, `/classic/`, `/legacy/`) in real headless Chromium, failing on any `pageerror`, `console.error`, HTTP `>= 400`, `—` size, `1970` date, sidecar leak, or undecoded `<video>`.
4. **Gate 4 — Complete 19-Artifact, Native Desktop & Security CUJ E2E (`scripts/e2e_artifacts.py`)**:
   - Builds and verifies all 7 cross-OS static CLI archives (Mach-O, static ELF with 0 `PT_INTERP`, PE32+ `WINDOWS_CUI`), all 8 Desktop installers (macOS `.dmg` + signed `Silo.app`, Windows PE32+ `WINDOWS_GUI` `.exe`, Linux `.deb` + FUSE-free Type-2 `.AppImage` live under `Xvfb` + `WebKit2GTK` + Playwright + `zbarimg`), both production Dockerfiles, offline `go install ./cmd/silo`, Security/TLS/Inbox/API-key CUJs, and 1-to-1 `SHA256SUMS` + `docs.js` filename parity.

```bash
make quality-gate     # Run full Gate 1 + Gate 2 + Gate 3
make test-artifacts   # Run full Gate 4 across all 19 release artifacts
make hooks            # Enable local .githooks/pre-push gate
```
