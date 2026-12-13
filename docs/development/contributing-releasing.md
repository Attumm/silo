# Contributing & Release Lifecycle

`silo` follows the **Pre-Release ("Branch-Level Squash")** workflow used across `Attumm` projects (such as `Attumm/redis-dict`), paired with automated GitHub Releases, GitHub Pages documentation deployment, GHCR container images, and Homebrew/Scoop package manifests on every `v*` tag.

## Branch & Release Flow

```text
origin/vX.Y.Z-pre-release ──▶ feature/fix branch (Red + Green TDD)
                          ◀── PR (base: vX.Y.Z-pre-release, Squash & merge)

vX.Y.Z-pre-release ─────────▶ PR (base: master, Squash & merge)
                            ──▶ GitHub Release (tag vX.Y.Z):
                                  1. Cross-OS Binaries + SHA256SUMS + SLSA Provenance
                                  2. GitHub Pages Documentation (attumm.github.io/silo)
                                  3. Multi-Arch GHCR Docker Images (:latest & :ffmpeg)
                                  4. Homebrew Tap & Scoop Bucket Manifests
```

## Local Verification Commands

```bash
make test-go           # Gate 1: static, -race, zero-syscall Cache, >=80% cov, fuzz, bench/pprof
make quality-gate      # Full Gate 1 + Docker Gate 2 + Playwright Gate 3
make release-dry-run   # Cross-compile all 7 OS/arch archives + SHA256SUMS + store manifests
make docs              # Build Sphinx documentation with warnings-as-errors (-W)
make view-docs         # Open built documentation in your browser
make hooks             # Install .githooks/pre-push verification hook
```

See `CONTRIBUTING.md` and `RELEASING.md` in the repository root for complete step-by-step maintainer instructions.
