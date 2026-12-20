# Contributing to `silo`

## Architectural Guardrails (Read First)

1. **100% Go Standard Library (`0` External Dependencies)**: `go.mod` must never contain `require` directives, and bundled web UIs (`web/*`) must remain zero-npm / zero-bundler static assets.
2. **Idiomatic `cmd/` + `internal/` Package Boundaries**:
   - `cmd/silo`: Headless static CLI server (`CGO_ENABLED=0`).
   - `cmd/silo-desktop`: Native OS WebView + Menu-Bar/Tray desktop app (`WKWebView` / `WebView2` / `WebKit2GTK`).
   - Zero `.go`, `.m`, or `.c` source files at the repository root.
   - Zero package-level mutable globals (`Settings`, `CacheFiles`, `Storage`, `Syncer`, and `Server` are wired explicitly).
3. **Syscall-Decoupled `Cache` (`Snapshot`)**: HTTP handlers and protocol adapters (`internal/server`, `internal/protocol/*`) receive read-only `catalog.Reader` and must **never** trigger storage walks, expose `/resync` endpoints, mutate `Cache`, or issue host metadata syscalls (`os.Stat`, `os.ReadDir`, etc.) on catalog/search/feed/`HEAD`/protocol browse paths. Enforced at compile time (`internal/catalog` has zero `os` or `storage` imports) and mechanically by `internal/server/arch_gate_test.go`.
4. **Strict Test Immutability**: Existing quality-gate tests (`internal/**/*_test.go`, `docker-test/*`, `scripts/e2e_artifacts.py`) are an immutable contract — never weaken, skip, or delete existing assertions.

## Local Setup & Verification

Prerequisites: **Go 1.24+**, **`ffmpeg`** (for enricher/remux unit tests), **Docker** (for Gate 2, Gate 3 & Linux Desktop Xvfb E2E), and **Hugo** (optional, for building the Go static documentation site locally).

```bash
make hooks             # Enable .githooks/pre-push gate
make test-go           # Run Go static, -race, zero-syscall Cache, >=80% cov, fuzz, bench & pprof
make quality-gate      # Run full Gate 1 + Docker conformance + Playwright UI E2E
make test-artifacts    # Run Gate 4: verify all 19 release artifacts, Desktop Xvfb E2E & Security CUJs
make release-dry-run   # Verify all 7 cross-OS binary archives + SHA256SUMS + store manifests
make docs              # Build Hugo HTML docs (--panicOnWarning)
make view-docs         # Serve Hugo docs locally with live reload
```

## Branches and Pull Requests ("Branch-Level Squash")

Every upcoming version is staged on a `vX.Y.Z-pre-release` branch before landing on `master` as a single squash commit:

1. **Branch from the active `vX.Y.Z-pre-release` branch** (if none is open yet, branch from `master` and a maintainer will retarget it):
   ```bash
   git fetch origin
   git checkout -b feat/my-change origin/vX.Y.Z-pre-release
   ```
2. **Two-commit TDD discipline**: Commit failing + guard tests first, then commit the minimal implementation passing `make quality-gate`. Do **not** edit `VERSION` on feature branches.
3. **Open PR targeting `vX.Y.Z-pre-release`**: All three PR workflows — **Quality Gate** (`ci.yml`), **Build and Release Binaries** (`release.yml` dry-run), and **Build and Deploy Documentation** (`deploy_docs.yml` dry-run) — must be green before squash-merge.
