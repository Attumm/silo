# Releasing `silo`

`silo` uses the **Branch-Level Squash (`vX.Y.Z-pre-release`)** workflow paired with **fully automated GitHub Actions distribution on every `v*` tag**.

```text
master ──▶ vX.Y.Z-pre-release (bump VERSION + internal/config/VERSION)
             ◀── squash feature/fix PRs (CI + release dry-run + docs dry-run)
             ──▶ squash version PR into master
                   ──▶ Publish GitHub Release (tag vX.Y.Z)
                         ├── GitHub Release: 7 static CLI archives + 8 Desktop installers + SHA256SUMS + SLSA attestations
                         ├── GitHub Pages:   https://attumm.github.io/silo/ (stamped vX.Y.Z)
                         ├── GHCR Docker:    ghcr.io/attumm/silo (:vX.Y.Z, :latest, :ffmpeg)
                         ├── Go Proxy:       go install github.com/Attumm/silo/cmd/silo@vX.Y.Z / @latest
                         └── Optional Taps:  Homebrew (Attumm/homebrew-tap) & Scoop (Attumm/scoop-bucket)
```

---

## 1. Start the Version (`vX.Y.Z-pre-release`)

Create the pre-release branch from an up-to-date `master` and bump both `VERSION` and `internal/config/VERSION` in the very first commit (enforced byte-for-byte by `scripts/quality-gate.sh` and `internal/config/version_test.go`):

```bash
git checkout master && git pull
git checkout -b vX.Y.Z-pre-release
printf '%s\n' "X.Y.Z" | tee VERSION internal/config/VERSION
git commit -am "bumped version vX.Y.Z"
git push -u origin vX.Y.Z-pre-release
```

## 2. Collect Changes

- Squash-merge feature and bugfix PRs into `vX.Y.Z-pre-release` (retargeting any external PRs opened against `master`).
- Verify `ci.yml` (Gates 1–4), `release.yml` (CLI + Desktop dry-run), and `deploy_docs.yml` (`hugo --panicOnWarning`) remain green.

## 3. Merge Version PR Into `master`

1. Open a PR from `vX.Y.Z-pre-release` → `master` containing the curated release notes.
2. Wait for all checks to turn green, then merge via **Squash and merge** (triggers GitHub Pages update).

## 4. Publish GitHub Release (`vX.Y.Z` Tag)

1. Confirm `VERSION` and `internal/config/VERSION` on `master` match `X.Y.Z`.
2. On GitHub, open **Releases → Draft a new release**:
   - **Tag**: `vX.Y.Z` (*Create new tag on publish* — do not push tags manually from CLI).
   - **Target**: `master`.
   - **Title**: `vX.Y.Z — <Short summary>`
   - **Notes**: Copy from the version PR description, crediting contributors.
   - Click **Publish release**.
3. Creating `refs/tags/vX.Y.Z` automatically runs:
   - **`release.yml`**: Verifies `v$(cat VERSION) == vX.Y.Z`, runs Gate 1, builds all 7 OS/arch CLI archives (`./cmd/silo`) and all 8 native Desktop installers (`./cmd/silo-desktop`: macOS `.dmg`, Windows `.exe`, Linux `.deb` + `.AppImage`) + combined `SHA256SUMS`, signs SLSA build provenance attestations, uploads all 16 assets to the GitHub Release, pushes multi-arch `ghcr.io/attumm/silo` (`:latest` & `:ffmpeg`), and updates Homebrew/Scoop/Docker Hub if optional tokens are configured.
   - **`deploy_docs.yml`**: Rebuilds and deploys the Hugo use-case documentation site stamped with `vX.Y.Z` to **GitHub Pages** (`https://attumm.github.io/silo/`).
4. Leave `vX.Y.Z-pre-release` on GitHub permanently for version history.

## 5. One-Time GitHub Repository Settings

- **GitHub Pages**: Under *Settings → Pages → Build and deployment*, set **Source** to **GitHub Actions** (with both `master` and `v*` tag deployment policies allowed on the `github-pages` environment).
- **Optional Package-Store Secrets** (*Settings → Secrets and variables → Actions* — all optional; workflows succeed without them):
  - `HOMEBREW_TAP_TOKEN`: Fine-grained PAT with `contents: write` on `Attumm/homebrew-tap` (auto-commits `Formula/silo.rb`).
  - `SCOOP_BUCKET_TOKEN`: Fine-grained PAT with `contents: write` on `Attumm/scoop-bucket` (auto-commits `bucket/silo.json`).
  - `DOCKERHUB_USERNAME` & `DOCKERHUB_TOKEN`: Auto-pushes `docker.io/<user>/silo` alongside `ghcr.io/attumm/silo`.
