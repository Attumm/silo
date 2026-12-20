# Silo Design System: Granary Amber (LOCKED)

> **Status: LOCKED (approved 2026-12-20).** This is the approved visual direction for the Silo desktop app, web UI and icon.
> Do not change the palette, layout or icon without explicit owner approval.

- **Main theme:** Light (white). **Second theme:** Dark (matching).
- **Layout:** V2 + File Explorer, with three panes: control sidebar, file explorer and preview.
- **Icon:** an amber folder fanning out to three teal device nodes.

| Light (main) | Dark (second) |
|---|---|
| ![Light](mockups/v2-explorer-light.jpg) | ![Dark](mockups/v2-explorer-dark.jpg) |

---

## 1. Color tokens

### Light theme (main)

| Token | Hex | Contrast | Use |
|---|---|---|---|
| `bg` | `#FBF8F3` | — | Window background (warm white) |
| `surface` | `#FFFFFF` | — | Panels, lists |
| `surface-elevated` | `#F5F0E8` | — | QR card, popovers, row hover |
| `text` | `#1C1917` | 16.5:1 on bg | Body and headings |
| `text-muted` | `#57534E` | 7.2:1 | Labels, path, captions |
| `border` / `border-strong` | `#E7E0D4` / `#8A837B` | — / 3.5:1 | Dividers / inputs, toggle OFF track |
| `primary` (amber) | `#B45309` (hover `#92400E`) | 4.7:1 | **Choose Folder…**, links |
| `on-primary` | `#FFFFFF` | 5.0:1 | Label on amber |
| `secondary` (teal) | `#0F766E` | 5.2:1 | Toggle ON, shared/connected |
| `success` / `warning` / `error` | `#15803D` / `#C2410C` / `#B91C1C` | ≥4.7:1 | Running / Starting / Stopped |
| `focus-ring` | `#0F766E` | 5.2:1 | 2px keyboard focus ring |
| Selected row | `#FEF3C7` | text 15.5:1 | List selection |

### Dark theme (second)

| Token | Hex | Contrast | Use |
|---|---|---|---|
| `bg` | `#0E0D0B` | — | Window background |
| `surface` | `#1A1815` | — | Panels, lists |
| `surface-elevated` | `#24211C` | — | QR card, popovers |
| `surface-hover` / `pressed` | `#2A2620` / `#332E27` | — | Row states |
| `text` | `#F5F0E8` | 17.1:1 | Body and headings |
| `text-muted` | `#A8A29E` | 7.7:1 | Labels, path |
| `text-subtle` | `#857D74` | 4.8:1 | Placeholder/disabled only |
| `border` / `border-strong` | `#2E2A24` / `#78716C` | — / 4.0:1 | Dividers / inputs, toggle OFF |
| `primary` (amber) | `#FBBF24` (hover `#FCD34D`, pressed `#F59E0B`) | 11.6:1 | **Choose Folder…**, links |
| `on-primary` | `#1C1917` | 10.5:1 | Label on amber |
| `secondary` (teal) | `#2DD4BF` (hover `#5EEAD4`) | 10.4:1 | Toggle ON (**must be `#2DD4BF`**) |
| `on-secondary` | `#0E0D0B` | 10.4:1 | Knob/label on teal |
| `success` / `warning` / `error` / `info` | `#4ADE80` / `#FB923C` / `#F87171` / `#60A5FA` | ≥7:1 | Status |
| `focus-ring` | `#5EEAD4` | 13.1:1 | 2px ring **with a 2px `bg` gap** |
| Selected row | `#2A2416` + 2px `#FBBF24` left edge | — | List selection |

### File-type icon colors

| Type | Light | Dark |
|---|---|---|
| Folder | `#D97706` | `#FBBF24` |
| Video | `#7C3AED` | `#A78BFA` |
| Music | `#E11D48` | `#FB7185` |
| Photo | `#2563EB` | `#60A5FA` |
| Book / doc | `#57534E` | `#A8A29E` |

**Rules**
- Amber is used for **one** primary action per view: **Choose Folder…**. It is the only filled button.
- Teal means "on / shared / connected".
- Status and file-type colors always come with a text label. Color is never the only cue.
- All text meets WCAG 2.2 AA in both themes.

---

## 2. Layout: V2 + File Explorer

| Region | Width | Contents |
|---|---|---|
| **Control sidebar** | 300px fixed, 24px padding | **Choose Folder…** (full-width amber button, opens the native folder picker: NSOpenPanel / IFileDialog / GTK portal). Below it, the selected path (monospace, middle-truncated, full path in a tooltip), the **Running** status pill and the *Sharing* toggles (Web UI, DLNA / Smart TV, WebDAV, Podcast RSS, OPDS e-books, S3 API). Pinned to the bottom: the **"Connect a phone" card** (see below). |
| **File explorer (main)** | flexible, about 75%, at least 480px | Clickable breadcrumb, **Search files** (⌘F), grid/list switch. Columns: Name, Kind, Size, Modified (sortable). One type icon per row. Double-click opens a folder; Enter/Space opens the preview. |
| **Preview pane** | 280px, collapsible (⌘⌥I) | Thumbnail or player, name, kind, size, metadata. Actions: **Play** and **Reveal in Finder**. |

**States**
- **Empty** (no folder chosen): a dashed drop zone saying "Choose a folder to share" with a second **Choose Folder…** button. Toggles are disabled. Dropping a folder onto the window also sets it.
- **Status pill:** Running = `success`, Starting… = `warning`, Stopped = `error`.
- **Toggles:** ON = `secondary` track; OFF = `border-strong` track. The row label is the click target.
- **"Connect a phone" card (QR gets room):**
  - Card: 252px wide, 16px padding, pinned to the bottom of the sidebar with at least 24px of space above it.
  - **QR code: 220×220px, including the full 4-module quiet zone** (version 3, 6px per module).
  - Always dark modules on light: `#1C1917` on white (light theme) or on `#F5F0E8` (dark theme), contrast above 15:1.
  - Under it: the "Scan on Wi-Fi" caption and URL, then **Open in Browser** and **Mount in Finder** as two equal-width 32px buttons.
  - Windows shorter than 760px: the QR shrinks, but never below 160px. Below that it moves into a "Show QR" popover.
- **Window:** default 1280×960, minimum 1024×760.
- **Narrow window** (below 900px): the preview collapses first, then the sidebar becomes an icon rail. The amber folder button always stays visible.

> [!NOTE]
> Mockups are generated images and show the intended direction. Where a mockup and these tokens differ, the **tokens win**.

---

## 3. App icon

| 1024px | 32px | 16px (hand-pixeled) | Tray template |
|---|---|---|---|
| ![1024](icon/icon-1024.png) | ![32](icon/icon-32.png) | ![16](icon/icon-16.png) | ![tray](icon/tray-22.png) |

- **Concept:** an amber folder (`#FBBF24`, tab `#F59E0B`) fanning out to three teal nodes (`#2DD4BF`), on a warm charcoal squircle (`#1A1815`) with a rim.
- **16px:** drawn by hand rather than downscaled. Straight 2px stems aligned to whole pixels, 4×4 dots with a 1px gap before each stem, and a 12×5 folder. The tile has a `#3A352E` rim so it stays visible on dark taskbars.
- **Tray:** black + alpha macOS template images (16/22/32). Use a white variant for the Windows tray. The folder-flap gap is dropped at 16px.

**Files**

| File | Use |
|---|---|
| `icon/icon-1024.png` | Master (transparent squircle), source for `.icns` / `.ico` |
| `icon/icon-1024-on-dark.jpg` | Presentation |
| `icon/icon-32.png`, `icon/icon-16.png` | Favicon, Windows small sizes |
| `icon/tray-16.png`, `tray-22.png`, `tray-32.png`, `tray-master.jpg` | Menu bar / system tray |

**Before shipping:** vectorize the glyph to SVG (folder + 3 nodes) for crisp exports at every size.
