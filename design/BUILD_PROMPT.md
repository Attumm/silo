# Build Prompt: Silo "Granary Amber" Redesign (Desktop + Phone + Tablet)

> Copy everything below the line into a fresh build agent.

---

## Role
You are a **Senior Go + Desktop UI Engineer**. Build the approved, **LOCKED** Granary Amber design for the Silo desktop app and for the phone and tablet web UI. Use exactly what the spec says. Don't add features, don't add pages, and don't make design decisions of your own.

## Repository
- Local: `/Users/mbijman/Development/silo` (GitHub: `Attumm/silo`, default branch `main`).
- Start from branch `design/granary-amber`, which holds the locked design. Create your work branch from it: `feat/desktop-granary-amber`.
- Always run `export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"` first.

## Source of truth (read first; do not change)
1. `design/DESIGN.md`: color tokens (light main, dark second), layout, states, QR card, icon spec. **Where a mockup and the tokens differ, the tokens win.**
2. `design/mockups/v2-explorer-light.jpg` (main) and `design/mockups/v2-explorer-dark.jpg` (second). For phone and tablet: `design/mockups/phone-light.jpg`, `phone-dark.jpg`, `tablet-light.jpg` and `tablet-dark.jpg` (DESIGN.md §4).
3. `design/icon/*`: final icon assets. `icon-1024.png` is the master, `icon-16.png` is hand-pixeled (use it as-is, don't downscale), and `tray-16/22/32.png` are the tray templates.

## Mockups (build to match these; the tokens in DESIGN.md win if they differ)

### Desktop app: V2 + file explorer + 220px QR card
| Light (main) | Dark (second) |
|---|---|
| ![Desktop light](mockups/v2-explorer-light.jpg) | ![Desktop dark](mockups/v2-explorer-dark.jpg) |

### Phone (390×844): Browse · Player · Open in…
| Light (main) | Dark (second) |
|---|---|
| ![Phone light](mockups/phone-light.jpg) | ![Phone dark](mockups/phone-dark.jpg) |

### Tablet (1180×820, landscape)
| Light (main) | Dark (second) |
|---|---|
| ![Tablet light](mockups/tablet-light.jpg) | ![Tablet dark](mockups/tablet-dark.jpg) |

### App icon
| 1024px | 32px | 16px (hand-pixeled) | Tray |
|---|---|---|---|
| ![Icon 1024](icon/icon-1024.png) | ![Icon 32](icon/icon-32.png) | ![Icon 16](icon/icon-16.png) | ![Tray 22](icon/tray-22.png) |

## What to build

### A. Desktop window UI (`web/desktop/index.html`, `styles.css`, `app.js`)
1. **Theme.** Implement every token from DESIGN.md §1 as CSS custom properties.
   - Light is the default. Dark applies via `prefers-color-scheme: dark`, with a manual override saved in the existing desktop config.
   - Dark ON toggles must be `#2DD4BF`.
2. **Three-pane layout** (DESIGN.md §2):
   - **Control sidebar (300px fixed, 24px padding):**
     - **Choose Folder…** is a full-width amber button and the only filled button in the window. It must keep using the existing native picker flow (`/api/desktop/pick-dir` → NSOpenPanel / IFileDialog / GTK portal).
     - Below it: the selected path (monospace, middle-truncated, full path in a tooltip), the Running/Starting/Stopped status pill, and the Sharing toggles (Web UI, DLNA / Smart TV, WebDAV, Podcast RSS, OPDS e-books, S3 API), all wired to the existing config and apply endpoints.
     - **"Connect a phone" card**, pinned to the bottom:
       - Card 252px wide, 16px padding, at least 24px of space above it.
       - QR code **220×220px** including the 4-module quiet zone. Always dark modules on light: `#1C1917` on white, or on `#F5F0E8` in dark mode.
       - Under the QR: the "Scan on Wi-Fi" caption and URL, then **Open in Browser** and **Mount in Finder** (labelled "Map in Explorer" on Windows) as two equal-width 32px buttons.
       - In windows shorter than 760px the QR shrinks, but never below 160px. Below that it moves into a "Show QR" popover.
       - Reuse `/api/desktop/qr.svg`.
   - **File explorer (main area, flexible, at least 480px):**
     - Clickable breadcrumb, **Search files** (⌘F / Ctrl+F, filters the current folder), and a grid/list switch.
     - Columns Name / Kind / Size / Modified, sortable. One type icon per row, in the DESIGN.md type colors.
     - Double-click opens a folder. Enter/Space opens the preview.
   - **Preview pane (280px, collapsible with ⌘⌥I):** thumbnail or player, name, kind, size, metadata, and the actions **Play** and **Reveal in Finder**.
3. **States:**
   - Empty state: a dashed drop zone saying "Choose a folder to share" with a second Choose Folder… button. Toggles are disabled. Drag-and-drop of a folder also sets it.
   - Selected, hover and keyboard-focus rows. The teal focus ring has a 2px gap in the background color.
   - Narrow window (below 900px): the preview collapses first, then the sidebar becomes an icon rail. The amber button always stays visible.
   - Window default 1280×960, minimum 1024×760. Set this in the native window code for all three OSes.

### B. File explorer data: CRITICAL ARCHITECTURE RULE
- The explorer **must read from Silo's existing in-memory `Snapshot` cache** through the existing HTTP API (`/api/files`, `/list/`, `/detail/`, `/content/`).
- **No new handler may call `os.ReadDir`, `os.Stat`, `filepath.Walk` or any backend or filesystem scan per request.**
  - The `Snapshot` cache is the syscall shield that decouples web traffic from disk and container I/O. It is the center of the architecture and must not be changed or bypassed.
  - If a desktop-only endpoint is truly needed, it must read from the Snapshot only, and you must justify it in the PR.
- Respect `-readonly` and `-apikey`, and the existing desktop session cookie and auth.

### C. New icon everywhere
- `scripts/package_desktop.py`: replace the generated placeholder icon (`make_silo_svg`, `make_silo_png_256`, `make_macos_icns`) with the assets in `design/icon/`.
  - Produce a real multi-size `.icns` (16, 32, 64, 128, 256, 512, 1024; 16px = `icon-16.png`).
  - Produce a multi-size Windows `.ico`.
  - Install the Linux hicolor PNGs (and an SVG if you vectorize).
  - Keep stdlib only: no Pillow, no new dependencies. If you need resizing, do it with build-time tools already in CI (`sips`/`iconutil` on macOS), or commit pre-rendered PNG sizes.
- Tray and menu-bar icon:
  - macOS: template image from `tray-16/22/32` in `native_darwin.m`, `setTemplate:YES`.
  - Windows: white variant in `native_windows.go`.
  - Linux: the icon name or pixbuf in `native_linux.c`.
  - Embed the assets with `go:embed`.
- Window and app icon on Windows (`createSiloWinIcon`) and the Linux `.desktop` `Icon=`.
- Docs favicon (`docs/`) and the README screenshot: optional, and only once the app is built. Don't change site content otherwise.

### D. Phone & tablet web UI (DESIGN.md §4)
This is the web UI the QR code URL opens. Restyle Silo's default web UI (the page served at `/`) to be responsive in the same tokens. Keep the other bundled web UIs working and unchanged.
- **Breakpoints:**
  - Phone below 600px
  - Tablet 600–1199px
  - Desktop 1200px and up
- **Phone:**
  - 56px top bar with the teal "Connected" status
  - breadcrumb with the middle segments collapsed
  - 44px search field
  - filter chips All / Video / Music / Photos / Books, using a `text` fill and never amber
  - 64px list rows; long-press opens "Open in…"
  - 56px bottom tab bar (Browse / Recent / Search) plus the safe area
  - full-screen player
  - **Play** is a full-width 52px amber button. **Download** and **Share** are 48px outline buttons.
  - "Open in…" bottom sheet with 56px rows: VLC (.xspf), Music app (Subsonic), Podcast (RSS), E-reader (OPDS), Files (WebDAV), Copy link. The best app comes first based on file type. 52px Cancel button.
- **Tablet:**
  - 200px category rail (72px icon rail below 900px or in portrait), using a tinted selection and never solid amber
  - list at about 45% with 72px rows, preview at about 55%
  - Play, Download, and Open in… as a popover
- Every tap target at least 44×44px with 8px spacing. Respect `prefers-reduced-motion` and `prefers-color-scheme`. Focus is trapped in the sheet while it is open.
- **No desktop sidebar or QR card on phone or tablet.**
- The data comes only from the existing Snapshot-backed API (same rule as B). The "Open in…" links use the existing `/list/xspf/`, `/list/rss/`, `/list/opds/`, `/rest`, `/webdav` endpoints.

## Hard constraints
- `go.mod` keeps **0 external dependencies**. No npm, no frameworks, no Electron. Plain HTML/CSS/JS only.
- **Never modify, weaken, skip or delete existing tests** (`*_test.go`, `docker-test/*`, `scripts/*cuj*.py`, `scripts/e2e_artifacts.py` checks, CI gates).
  - If a test fails, fix the implementation.
  - If a spec conflict is real, STOP and report which test and why.
- Don't touch the Snapshot/`syncFiles` cycle design.
- Keep the macOS deployment target at 11.0 (`-mmacosx-version-min=11.0`, `-Werror=unguarded-availability`).
- Don't change the release, version, tag or publish workflows. **Do not tag or release.**

## Quality gates you must ADD (new tests only)
1. **Go unit tests** for any new or changed desktop handler, including:
   - auth required
   - readonly respected
   - path traversal rejected
   - **a test proving the explorer data path performs no filesystem syscalls per request** (it serves from the Snapshot after the backing dir changes, until the next cycle)
2. **Desktop UI contract test** (Python stdlib, in the style of the existing CUJ scripts). Start `silo-desktop` headless/background with `SILO_DESKTOP_BACKGROUND=1` and assert the served HTML/CSS/JS contains:
   - every DESIGN.md token hex value
   - sidebar width 300px
   - QR card 252px, with the QR rendered at at least 220px
   - **exactly one** filled primary button (Choose Folder…)
   - explorer columns Name/Kind/Size/Modified
   - the preview pane
   - the empty state
   - dark-mode rules with toggle ON `#2DD4BF`
3. **Icon test:**
   - the `.icns` contains all sizes and the 16px entry is byte-identical to `design/icon/icon-16.png`
   - the `.ico` has at least 16/32/48/256 entries
   - the tray template is embedded
4. **Visual check:** take screenshots of the running desktop UI (light and dark, 1280×960 and 1024×760), plus the web UI at phone (390×844) and tablet (1180×820) sizes in light and dark: browse, player and the "Open in…" sheet. Save them to `design/screenshots/` for the verifiers.
5. **Responsive UI contract test:** check that the web UI has the 600px and 1200px breakpoints, the tab bar, the chips, 64/72px rows, at least 44px targets, the sheet, and that no amber fill is used except Play.
6. Wire the new tests into `scripts/quality-gate.sh` and the existing CI `ci.yml` jobs. Add tests only; don't remove anything.

## Local verification (must be green before you push)
```bash
cd /Users/mbijman/Development/silo
SKIP_DOCKER=1 FUZZ_SECONDS=1s ./scripts/quality-gate.sh
go vet ./... && go test ./... -race
python3 scripts/package_desktop.py   # build packages locally
python3 scripts/e2e_artifacts.py --verify-desktop-dir dist/desktop
```
Afterwards, remove any `internal/server/testdata`, `internal/syncer/testdata`, `testdata` or `scripts/__pycache__` the hooks create.

## Landing
1. Push `feat/desktop-granary-amber` and open a PR to `main` titled "Granary Amber redesign: desktop + file explorer + phone/tablet + new icon". The description must cover:
   - before and after screenshots (light and dark)
   - the token checklist
   - the new tests added
   - confirmation that no existing tests were changed
2. Wait for **all** CI checks to be green on macOS, Linux and Windows, including the `artifact-gate-macos-15-install` and `test-install-*` jobs. Use the `schedule` tool to wait, not `sleep`. Fix failures in the implementation.
3. **Do not merge until both verifiers below say PASS.** Then squash-merge. **Do not tag.**

## Independent verification (two separate agents, neither of them the builder)

### Verifier 1: Technical & Quality-Gate Auditor
Read the diff and CI logs and run the gates. Check, with evidence:
- 0 deps
- no existing tests modified (`git diff main --stat -- '*_test.go' docker-test scripts/*cuj*`)
- explorer reads from the Snapshot only (grep for new `os.ReadDir`/`os.Stat`/`Walk` in request paths)
- auth and readonly respected
- `minos` is 11.0
- icons are in all packages
- all CI jobs green

Verdict: PASS or FAIL with file:line evidence.

### Verifier 2: Design Fidelity & Intent Auditor (a designer, looking at screenshots, not code)
Compare `design/screenshots/*` against `design/DESIGN.md` and the mockups. Check:
- light is the default and dark matches
- amber is the only filled button
- **Choose Folder… opens the native file explorer**
- the file explorer takes the main space
- the QR card is about 220px with room around it
- toggles are teal, and the dark ON toggle is `#2DD4BF`
- the new icon is in the dock, taskbar and tray at 16/32px
- phone and tablet match the §4 mockups: tab bar, chips, sheet, two-pane tablet, at least 44px targets
- WCAG AA contrast is met

Verdict: PASS or FAIL with screenshot evidence.

**Loop until both verifiers say PASS.** Then report to the user in at most 5 short lines:
- PR link
- CI status
- both verdicts
- where the screenshots are
