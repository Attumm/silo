---
title: "URL Filters, Feeds & Web UI Styles"
linkTitle: "URL Filters, Feeds & UIs"
description: "Use the same query filters across JSON, Podcast RSS, KOReader OPDS, VLC XSPF, M3U8, Autoindex HTML, and deep-linked Web UIs."
weight: 2
badge: "Reference"
---

## One Filter Language Across Every Feed Format

Every collection URL in `silo` accepts the **exact same query parameters** — so once you filter a folder or search term, you can consume it in any app just by swapping the URL path:

| Endpoint | Format | Best For |
| :--- | :--- | :--- |
| `/list/?...` | Flat JSON array | Scripts, custom apps, search APIs |
| `/list/group/?...` | Nested JSON folder tree | Tree browsers & hierarchical clients |
| `/list/rss/?...` | Podcast / Media RSS 2.0 | Apple Podcasts, Pocket Casts, Overcast, AntennaPod |
| `/list/opds/?...` | OPDS 1.2 Atom XML | KOReader, Panels, Chunky, Thorium Reader |
| `/list/xspf/?...` | VLC XSPF XML (folder tree + subtitles) | VLC desktop & mobile |
| `/list/m3u/?...` | Extended `#EXTM3U` playlist | `mpv`, `IINA`, `foobar2000`, IPTV apps |
| `/items?...` | Plain Autoindex HTML links | `wget -r`, `rclone :http:`, Kodi HTTP sources |

### Query Filter Cheat-Sheet

| Query Param | Example | What It Returns |
| :--- | :--- | :--- |
| `dirs` *(repeatable)* | `?dirs=Movies&dirs=SciFi` | Everything inside `Movies/SciFi` (including subfolders) |
| `q` | `?q=dune` | Case-insensitive filename search |
| `filter` *(repeatable)* | `?filter=1080p&filter=2026` | Items containing **all** given substrings |
| `exclude` *(repeatable)* | `?exclude=sample` | Hide items matching any given substring |
| `typeahead` | `?typeahead=Ep0` | Filename prefix match (sorted A→Z) |
| `type` | `?type=video` | Filter by media kind (`video`, `audio`, `image`, `document`) |
| `orderby` | `?orderby=date` | `name`, `-name`, `date` (newest), `-date` (oldest), `size`, `-size` |
| `page` & `pagesize` | `?page=1&pagesize=50` | Paginate results (`Total-Items` returned in HTTP header) |
| `limit` | `?limit=20` | Cap maximum items returned |

## On-the-Fly File Type Override (`?as=`)

Append `?as=<type>` to any `/content/<encoded-key>` URL to override how browsers or players interpret raw/extensionless files:

- `?as=video` → `video/mp4`
- `?as=audio` → `audio/mpeg` (or explicit `?as=audio/flac`)
- `?as=image` → `image/jpeg`
- `?as=text` → `text/plain; charset=utf-8`
- `?as=pdf` → `application/pdf`
- `?as=vtt` → Converts `.srt` subtitles to `text/vtt; charset=utf-8` on the fly

## Bundled Zero-npm Web UIs

All 5 Web UIs are compiled directly into the `silo` binary:

- **`/`** — Style chooser landing page
- **`/modern/`** — Full workspace (directory tree, shareable deep-links, Connect/Feeds hub, VLC launcher, WebVTT `CC` subtitles, Remux MP4 player tab, Shadow Metadata chips, Archive + Inbox uploads)
- **`/themeforest/`** — Clean cloud-drive dashboard
- **`/codrops/`** — Editorial kinetic index & gallery view
- **`/classic/`** — Minimal fast grid/list browser
- **`/legacy/`** — Original single-file Vue directory-tree UI
