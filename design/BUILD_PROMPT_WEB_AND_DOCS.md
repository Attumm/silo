# Build Prompt 2: Silo "Granary Amber" — Browser Web UI (`/modern/` & Desktop `/`), README Frontpage Screenshot & Docs/Downloads Website (`attumm.github.io/silo/`)

> Copy everything below the line into a fresh build agent.

---

## Role
You are a **Senior Go + Web Frontend & Hugo Docs Engineer**. Build Phase 2 of the approved, **LOCKED** Granary Amber design:
1. **Silo Browser Web UI Mode** (`/modern/` and desktop `/` ≥ 1200px)
2. **New README & Docs Frontpage Screenshot** (`docs/static/screenshot-modern.png` + dark counterpart)
3. **Silo Website (`docs/` → `attumm.github.io/silo/`)** — Landing, Downloads, and Docs pages (desktop + phone, light + dark)

Use **exactly** what the locked spec says. Do not invent colors, layouts, or extra pages.

## Repository
- Local: `/Users/mbijman/Development/silo` (GitHub: `Attumm/silo`, default branch `main`).
- PR #26 (`6625ca8`, native desktop app + phone/tablet `/` + new icon) is already merged into `main`.
- Start from branch `design/granary-amber-web-and-docs` (branched off `main` with the locked §5 & §6 design and mockups). Create your work branch from it: `feat/granary-amber-webui-and-website`.
- Always run `export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"` first.

## Source of truth (read first; do not change)
1. `design/DESIGN.md` — §1 tokens (light main, dark second), §3 icon, **§5 Website (`attumm.github.io/silo/`)**, and **§6 Browser Web UI Mode (`/modern/` & Desktop `/`) + README Frontpage Screenshot**. **Where a mockup and the tokens differ, the tokens win.**
2. `design/mockups/webui-desktop-light.jpg` & `webui-desktop-dark.jpg` (Browser Web UI + README screenshot).
3. `design/mockups/web-landing-light.png`, `web-landing-dark.png`, `web-downloads-light.jpg`, `web-downloads-dark.jpg`, `web-docs-light.jpg`, `web-docs-dark.jpg`, `web-phone-light.jpg`, `web-phone-dark.jpg` (Website).
4. `design/icon/*` (locked app icon assets).

## Mockups (build to match these; the tokens in DESIGN.md win if they differ)

### 1. Browser Web UI Mode (`/modern/` & Desktop `/`, 1440×900) + README Frontpage Screenshot
| Light (main — also `docs/static/screenshot-modern.png`) | Dark (second) |
|---|---|
| ![Browser Web UI light](mockups/webui-desktop-light.jpg) | ![Browser Web UI dark](mockups/webui-desktop-dark.jpg) |

### 2. Website — Landing (`attumm.github.io/silo/`, 1440)
| Light (main) | Dark (second) |
|---|---|
| ![Website Landing light](mockups/web-landing-light.png) | ![Website Landing dark](mockups/web-landing-dark.png) |

### 3. Website — Downloads (`attumm.github.io/silo/downloads/`, 1440)
| Light (main) | Dark (second) |
|---|---|
| ![Website Downloads light](mockups/web-downloads-light.jpg) | ![Website Downloads dark](mockups/web-downloads-dark.jpg) |

### 4. Website — Docs (`attumm.github.io/silo/...`, 1440)
| Light (main) | Dark (second) |
|---|---|
| ![Website Docs light](mockups/web-docs-light.jpg) | ![Website Docs dark](mockups/web-docs-dark.jpg) |

### 5. Website — Phone (390): Landing · Downloads · Docs
| Light (main) | Dark (second) |
|---|---|
| ![Website Phone light](mockups/web-phone-light.jpg) | ![Website Phone dark](mockups/web-phone-dark.jpg) |

---

## What to build

### A. Browser Web UI Mode (`/modern/` and desktop `/` ≥ 1200px) — DESIGN.md §6
1. **Restyle `/modern/` (`web/modern/index.html`, `web/modern/styles.css`, `web/modern/app.js`) to the locked Granary Amber tokens (§1 & §6):**
   - **Theme:** Light (`#FBF8F3` / `#FFFFFF`) is the default; dark (`#0E0D0B` / `#1A1815`) follows `prefers-color-scheme: dark` with a manual light/dark toggle persisted in `localStorage`. Replace the old purple/indigo `#4f46e5`/`#6366f1` palette and old layered-diamond SVG logo with the locked Granary Amber tokens and the new folder-plus-3-teal-nodes app icon.
   - **Sidebar (260px, `#F5F0E8` light / `#141210` dark):**
     - Brand header with the new app icon (32px) + "Silo".
     - **Upload / Inbox** (`primary` fill `#B45309` light / `#FBBF24` dark, 40px) — the **only** solid amber fill on screen (hidden or disabled outline when `-readonly` and `-inbox=false`, showing a "Read-only" chip in the sidebar footer instead).
     - **Media Library** filters with right-aligned counts (All Items, Videos, Audio, Images, Documents); active row uses tint (`#FEF3C7` / `#2A2416`) + `text` label + `primary` count — **never** solid amber.
     - **Folders** collapsible tree with amber folder icons.
     - **Connect** feeds & mounts: VLC (`.xspf`), Podcast RSS, E-books OPDS, Music Subsonic, WebDAV, S3 Gateway, Smart TV DLNA — teal outline icons (`#0F766E` / `#2DD4BF`) + `text` label, opening copy/open URL actions.
     - Footer: teal "Connected" dot + backend/read-only status.
   - **Top bar (64px):** breadcrumb, search (`⌘K` or `/`), Grid/Table switch, sort dropdown, light/dark toggle.
   - **Workspace:** Grid (cards ≥ 190px, 16px gap, neutral top area with thumbnail or centered 48px tinted type-icon tile in **both** light and dark, type colors per §1, `size · date`, ShadowMeta chip; selected = 2px `primary` border + tint body) and Table (`Name`, `Kind`, `Size`, `Modified`, `Meta`).
   - **Preview / Player drawer or modal (CRITICAL E2E CONTRACT):**
     - Read `docker-test/ui_e2e.py` lines 84–110 before touching `/modern/` DOM IDs!
     - Keep every existing E2E contract working without editing `docker-test/ui_e2e.py`: deep-links (`?dirs=Movies&dirs=SciFi&open=...`), `#fileContainer`, `#previewModal[open]`, `#previewShadowSection`, `#previewShadowContent` (rendering `1280×720` ShadowMeta chips), `#previewStage video` with WebVTT `<track>`, no sidecar `.cover.jpg`/`.vtt` leaks in the file list, and no `1970` epoch dates.
     - Outline actions: Download, Open in VLC, Share link, Remux MP4 (when `-remux`).
2. **Desktop `/` (≥ 1200px) alignment (`web/index.html`, `web/styles.css`, `web/app.js`):**
   - Ensure `/` at desktop widths (`≥ 1200px`) also reflects the §6 desktop-browser workspace feel (Grid/Table toggle, Connect feeds/mounts access, clean preview pane, light main / dark second) while preserving all existing phone (`< 600px`) and tablet (`600–1199px`) contracts tested by `scripts/granary_amber_contract.py` and `docker-test/ui_e2e.py`.
   - Keep `/themeforest/`, `/codrops/`, `/classic/`, and `/legacy/` working and untouched.

### B. Replace the README & Docs Frontpage Screenshot — DESIGN.md §6
1. Spin up `silo` against a clean synthetic demo media folder (open demo titles such as *Big Buck Bunny.mp4* 1280×720, audio, photo, book/PDF, folder — zero personal paths, zero real IPs) and capture real crisp **2× (2880×1800, optimized < 600 KB)** Playwright/headless screenshots of `http://localhost:8000/modern/` with a video selected and the preview/ShadowMeta/Connect UI visible:
   - Light (main): write to `docs/static/screenshot-modern.png` (replaces the old purple dark screenshot).
   - Dark (matching): write to `docs/static/screenshot-modern-dark.png`.
2. Update `README.md` hero image block to use `<picture>` with `<source media="(prefers-color-scheme: dark)" srcset="docs/static/screenshot-modern-dark.png">` and `<img src="docs/static/screenshot-modern.png" ...>` as the default light fallback.

### C. Silo Website (`docs/` → `attumm.github.io/silo/`) — DESIGN.md §5
Rebuild the Hugo layouts, styles, scripts, and Downloads page (`docs/layouts/`, `docs/static/docs.css`, `docs/static/docs.js`, `docs/content/`, `docs/hugo.toml`) to match §5:
1. **Tokens & Favicon:**
   - Full §1 light (default) & dark (`prefers-color-scheme: dark` + manual nav toggle persisted in `localStorage`) CSS tokens.
   - Add the new app icon as site favicon (`docs/static/favicon.ico`, `icon-32.png`, `icon-16.png`, `icon-192.png` / SVG) and 28px nav brand mark + 56px hero icon.
   - **Rule:** at most **one** solid amber fill per page (always the primary OS download CTA).
2. **Sticky 64px Nav Bar:**
   - Left: 28px app icon + "Silo" + version tag (`surface-elevated` neutral chip from `hugo.toml` version — never teal or amber).
   - Center: `Docs`, `Downloads`, `GitHub`. Active link = `primary` text + 2px underline.
   - Right: theme toggle + `Star on GitHub` outline button.
   - Phone (`< 600px`): hamburger button (`≥ 44×44px`) opening a full-height navigation sheet.
3. **Landing Page (`docs/layouts/index.html`):**
   - **Hero (6/6 columns on desktop, stacked on phone):**
     - Left: 56px app icon, H1 `"Serve your own files to every app & device you already own."`, muted lead copy, primary 52px amber button **`Download for {OS}`** (auto-detected via `navigator.userAgentData.getHighEntropyValues(['platform','architecture'])` with UA fallback, wired to the latest non-draft, non-prerelease GitHub Release asset from `Attumm/silo`, with a **10-minute TTL** on the `sessionStorage` cache key `silo-gh-releases-v4` so new releases never stay stale), and meta subline `"{arch} · v{version} · Other downloads"` linking to `/downloads/`. On phone viewports (`< 600px` or mobile UA), button reads `"Get it for your computer →"` linking to `/downloads/`.
     - Right: real 2× desktop V2 explorer screenshot (light/dark matching active theme), 12px radius, soft shadow.
   - **"Works with" strip:** uppercase caption `"WORKS WITH ANYTHING THAT PLAYS MEDIA"` + 8 bordered 36px pills (`Smart TVs · DLNA`, `Music apps · OpenSubsonic`, `Finder / Explorer · WebDAV`, `Podcasts · RSS`, `E-readers · OPDS`, `VLC / mpv`, `S3 clients`, `Browsers`), horizontal scroll on phone.
   - **Three "Why" cards (3 columns desktop, 1 phone):** 40px teal-tinted icon tile + H3 + 2-line copy: *One-click QR*, *Zero-syscall Snapshot cache*, *Zero dependencies & secure*.
   - **Interactive Use-Case Command Builder (5/7 split card):** left 44px-tall toggle chips (selected = `#FEF3C7` / `#2A2416` tint + 1px `primary` border + `✓`, never solid amber) + folder/port inputs; right dark code block (`#1C1917` / `#141210`, syntax: command `#FBBF24`, flags `#2DD4BF`, paths `#F5F0E8`, comments `#A8A29E`) + Copy button (`"Copied ✓"` in `success` for 2s + `aria-live="polite"`).
   - **Use-cases grid** (preserving links to all existing `docs/content/use-cases/*.md` pages so zero URLs break) + **4-column Footer** (`MIT License`, Product, Protocols, Community, `© 2026 Silo contributors`).
4. **Dedicated Downloads Page (`docs/content/downloads/_index.md` + layout):**
   - 3-column grid on desktop, 1-column on phone, in order: **macOS**, **Windows**, **Linux**, **CLI binaries**, **Docker**, **Build from source**.
   - Detected OS card gets tinted background (`#FEF3C7` / `#2A2416`), 2px `primary` border, `"Detected"` badge, moved first on phone, and its main installer button is the **single amber fill** on the page; all other download buttons are outline, wired live to the latest GitHub Release assets (with deterministic fallback URLs using `site.Params.version`).
   - Footer links: SHA256 checksums · Previous releases.
   - Keep `/getting-started/installation/` working too!
5. **Docs Pages (`docs/layouts/_default/single.html`, `list.html`, `baseof.html`):**
   - 3-column desktop layout (`≥ 1200px`): 256px left nav (12px uppercase section headers, 36px rows; active = tint + 3px `primary` left bar), up to 760px prose content (breadcrumb, H1, anchored H2s with hover link, teal Tip & orange Warning callouts, token-colored code blocks with Copy button), and 224px `"On this page"` scroll-spy TOC (hidden `< 1200px`; left nav collapses to `"Docs menu"` drawer `< 900px`).
   - `⌘K` / `Ctrl+K` search modal reading `index.json` on `surface-elevated`.
   - Rebuild `docs/build/html` via `./scripts/build_docs.sh` (verify whether `docs/build` is tracked or ignored in `git status`; only commit tracked files).

---

## Hard constraints
- `go.mod` keeps **0 external dependencies**. Zero npm, zero frameworks, zero external CDN fonts/scripts that break offline or CSP.
- **Never modify, weaken, skip or delete existing tests** (`*_test.go`, `docker-test/*`, `scripts/*cuj*.py`, `scripts/granary_amber_contract.py`, `scripts/e2e_artifacts.py`, CI workflows).
  - If an existing test fails, treat it as a regression in your implementation and fix your implementation.
  - Only if a test genuinely conflicts with the locked spec, STOP and report which test and why.
- **Zero-syscall `Snapshot` cache rule:** `/modern/` and `/` must only call Silo's existing Snapshot-backed HTTP endpoints (`/api/files`, `/list/`, `/detail/`, `/content/`, `/remux/`, `/vtt/`, etc.). Do **not** add any Go handler that touches the filesystem per request.
- Keep macOS `minos 11.0` untouched.
- Version bump, README updates and the release are part of this job. They are described in "Finishing" below, and nothing else may be released.

## Quality gates you must ADD (new tests only)
1. **Browser Web UI & Docs Website Contract Test (`scripts/granary_amber_web_docs_contract.py`, Python stdlib):**
   - Starts `silo` and builds Hugo docs (`./scripts/build_docs.sh`), then asserts:
     - `/modern/` HTML/CSS/JS uses all §1 Granary Amber hex tokens, contains zero legacy `#4f46e5` / `#6366f1` indigo accents, embeds the new folder+3-nodes icon, preserves all E2E DOM hooks (`#fileContainer`, `#previewModal`, `#previewShadowSection`, `#previewShadowContent`, `#previewStage`), hides/disables amber Upload fill under `-readonly=true -inbox=false`, and serves files with zero per-request filesystem syscalls.
     - Built Hugo site (`docs/build/html/index.html`, `downloads/index.html`, `getting-started/quickstart/index.html`, `docs.css`, `docs.js`) builds cleanly with zero broken internal links, contains all §1 tokens, enforces the single-amber-CTA structure, includes OS detection + 10-minute `sessionStorage` TTL, includes the interactive command builder + copy `aria-live`, and ships the new favicon.
     - `docs/static/screenshot-modern.png` and `docs/static/screenshot-modern-dark.png` exist, are valid PNGs at `2880×1800` (or `≥ 2400px` wide 16:10), `< 600 KB` each, and their pixel palette matches Granary Amber light (`#FBF8F3`/`#FFFFFF`) and dark (`#0E0D0B`/`#1A1815`) — proving the old purple screenshot is gone.
2. **Visual Screenshots (`design/screenshots/phase2/`):**
   - Using headless browser / Playwright, capture and save crisp screenshots of the **real built** pages in both **light and dark**:
     - `/modern/` desktop `1440×900` (grid + preview open) and read-only mode
     - Website Landing `1440×900` and `390×844`
     - Website Downloads `1440×900` and `390×844`
     - Website Docs page `1440×900` and `390×844`
3. Wire `scripts/granary_amber_web_docs_contract.py` into `scripts/quality-gate.sh` (add-only; do not remove or weaken any existing gate).

## Local verification (must be 100% green before pushing)
```bash
cd /Users/mbijman/Development/silo
./scripts/build_docs.sh
python3 scripts/granary_amber_web_docs_contract.py
SKIP_DOCKER=1 FUZZ_SECONDS=1s ./scripts/quality-gate.sh
go vet ./... && go test ./... -race
# Run the Playwright UI E2E suite (docker-test/ui_e2e.py) against a local silo instance if Playwright is available, or via Docker if Docker is running
```
Clean up any untracked `testdata` / `__pycache__` directories created by hooks before committing.

## Finishing: version, README, PR, release

### 1. Version bump to **1.1.0** (new look = minor release; current version is 1.0.1)
Change every place that holds the version, and nothing else:
- `VERSION`
- `internal/config/VERSION`
- `docs/hugo.toml` (`version = "1.1.0"`)
- `docs/content/getting-started/installation.md` (`SILO_VERSION=v1.1.0`)
- `scripts/install.sh` (usage comment)
- the `1.0.1` fallbacks in `scripts/package_desktop.py` (2 places) and `scripts/e2e_artifacts.py` (1 place)
- any version text in `web/desktop/*` or the website mockup-derived pages
Then run `grep -rIn "1\.0\.1" --exclude-dir=.git --exclude-dir=build --exclude-dir=dist . | grep -v '^./design/'`. It must return **nothing** that is still meant to be the current version.

### 2. README and docs text
- `README.md`:
  - New `<picture>` hero screenshot (light default, dark source). Check that both image files exist and render.
  - Make the badges, download links and `v1.1.0` links point to the new version.
  - Update the feature text if the new UI changes it (browser Web UI, desktop app with file explorer, phone and tablet UI, new icon). Keep it short and plain. No marketing filler and no random bullet lists.
  - Check that every link works.
- Docs pages: update `docs/content/_index.md`, `getting-started/quickstart.md` and `getting-started/installation.md` wherever they mention the old UI, old screenshots or old version. The `/modern/` paths stay valid.
- Add a short "What's new in v1.1.0" section to the GitHub Release notes (see step 6), covering the new look, the file explorer, the phone and tablet UI, the website, and the new icon.

### 3. Branch and commits
- Work on `feat/granary-amber-webui-and-website`.
- Use clear commits: UI, screenshots, website, tests, then `chore: bump version to 1.1.0` and `docs: README and docs for v1.1.0`.

### 4. Open the PR
- Open a PR to `main` titled "Granary Amber Phase 2 (v1.1.0): /modern/ browser UI, README screenshot, docs and downloads website".
- The description must include:
  - light and dark screenshots
  - the token checklist
  - the new contract test output
  - the version bump list
  - "No existing tests were modified"
- Wait for **all** CI checks to be green on macOS, Linux and Windows. That includes the Docker UI E2E and the `artifact-gate-macos-15-install` job. Use the `schedule` tool to wait, never `sleep`. Fix failures in the code, never in the tests.

### 5. Verify, then merge
- Run both independent verifiers (below). **Do not merge until both say PASS and CI is green.**
- Then squash-merge to `main`. Update your local `main`.

### 6. Tag and release **v1.1.0** (only after the merge)
- Create the annotated tag `v1.1.0` on the merge commit and push it.
- Watch the **tag workflow** (`release.yml`) until it ends. These jobs must pass:
  - `test-install-macos`, `test-install-linux` and `test-install-windows`
  - Publish GitHub Release
  - Package Stores
  - Docs deploy to Pages
  - Containers
- Do not tag if any check on `main` is red.
- Check the result:
  - `/releases/latest` is `v1.1.0`, it is not a pre-release, and the release has all its assets.
  - The macOS `.dmg` downloads and is still `minos 11.0`.
  - https://attumm.github.io/silo/ shows the new site and the Download button points to `v1.1.0`.
  - The README on GitHub shows the new screenshot.
- Put the "What's new in v1.1.0" text into the release notes (`gh release edit v1.1.0 --notes-file ...`).
- If the release workflow fails, fix the cause in a new PR and release `v1.1.1`. Never move or delete a published tag.

## Independent verification (spawn two separate subagents, neither of them the builder)

### Verifier 1: Technical, Architecture & E2E Quality-Gate Auditor
Inspect `git diff main`, run the local gates, and inspect GitHub CI logs. Verify with `file:line` evidence:
- `go.mod` has 0 external dependencies; Hugo site has 0 external runtime JS/CSS dependencies.
- Zero existing test files modified (`git diff main --stat -- '*_test.go' docker-test scripts/granary_amber_contract.py scripts/e2e_artifacts.py`).
- Zero new filesystem syscalls in request handlers (`Snapshot` cache untouched).
- `docker-test/ui_e2e.py` (`/`, `/modern/`, `/themeforest/`, `/codrops/`, `/classic/`) and `scripts/granary_amber_web_docs_contract.py` pass.
- All broken-link checks on built Hugo HTML pass and all CI jobs on GitHub are green.

Verdict: `PASS` or `FAIL` with evidence.

### Verifier 2: Design Fidelity & Visual QA Auditor (Product Designer — inspects screenshots only, NOT code)
Compare `design/screenshots/phase2/*` and `docs/static/screenshot-modern.png` against `design/DESIGN.md` (§1, §5, §6) and `design/mockups/webui-desktop-*.jpg` + `design/mockups/web-*.{png,jpg}`. Check:
- `/modern/` light (default) & dark match the §6 mockups: warm white / warm dark surfaces, new app icon, `Upload / Inbox` is the only amber fill (and absent in read-only mode), teal Connect icons, neutral card tops with tinted icon tiles, working video preview + ShadowMeta chips.
- `docs/static/screenshot-modern.png` is crisp 2× light Granary Amber (old purple screenshot completely replaced) with matching dark `screenshot-modern-dark.png`.
- Website Landing, Downloads, and Docs (1440 desktop + 390 phone, light + dark) match §5: sticky 64px nav, neutral version chip, auto-detected single-amber OS download button, real V2 hero screenshot, 8 "Works with" pills, 3 teal-tinted "Why" cards, command builder with tinted active chips + token-colored code block, highlighted "Detected" OS card on Downloads, 3-column Docs with "On this page", and WCAG 2.2 AA contrast throughout.

Verdict: `PASS` or `FAIL` with screenshot evidence.

**Loop until both verifiers say PASS.** Then report back in at most 5 short lines:
- PR link (and merge commit)
- CI status
- both verifier verdicts
- paths to the new README screenshot and phase-2 screenshots

## Final report (at most 5 short lines)
- PR link and merge commit
- CI status
- both verifier verdicts
- v1.1.0 release link, and whether the release workflow and Pages deploy are green
- paths to the new README and phase-2 screenshots
