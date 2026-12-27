# Silo

[![Release](https://img.shields.io/github/v/release/Attumm/silo)](https://github.com/Attumm/silo/releases)
[![Quality Gate](https://github.com/Attumm/silo/actions/workflows/ci.yml/badge.svg)](https://github.com/Attumm/silo/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Attumm/silo/actions/workflows/release.yml/badge.svg)](https://github.com/Attumm/silo/actions/workflows/release.yml)
[![Documentation](https://img.shields.io/badge/docs-hugo-00ADD8.svg)](https://attumm.github.io/silo/)
[![Zero Go Dependencies](https://img.shields.io/badge/go.mod-0%20dependencies-00ADD8.svg)](./go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](./LICENSE)

**Turn any directory into a shareable media station that works across your browser, TV, media players, music apps and e-readers. Built for online traffic.**

Point Silo at a folder (or an S3 bucket) and it is instantly available as a web app, on your Smart TV, in VLC, in your music and podcast apps, on your e-reader, and as a drive in Finder or Explorer — all from one small binary with no database and no dependencies.

Silo indexes your files into memory in the background, so browsing, searching and feeds never touch the disk. That is what makes it safe to put on the internet: one process can serve millions of requests per hour, and a traffic spike costs you RAM lookups, not disk I/O.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/static/screenshot-modern-dark.png">
    <img src="docs/static/screenshot-modern.png" alt="Silo web UI showing a media library with music, video, photos and books, ShadowMeta tags, and feed and mount links for VLC, DLNA, Subsonic, OPDS, WebDAV and S3" width="900">
  </picture>
</p>

[Quick start](#quick-start) | [Use it with…](#use-it-with) | [Sharing online](#sharing-it-online) | [How it compares](#how-silo-compares) | [Configuration](#configuration) | [How it works](#how-it-works) | [Docs](https://attumm.github.io/silo/)

---

## Features

* **One folder, every screen**: responsive phone & tablet web app (`/`), full desktop browser workspace (`/modern/`), Smart TV (DLNA), VLC / MPV, music apps (OpenSubsonic), podcast apps (RSS), e-readers (OPDS), Finder / Explorer (WebDAV) and S3 tools.
* **Built for online traffic**: requests are served from an in-memory index, never from disk scans. Instant search and listings, even for huge libraries.
* **Safe to share**: read-only mode, API-key protected writes, a write-only upload inbox for guests, and built-in HTTPS.
* **Plays in the browser**: seekable video, automatic subtitles (`.srt` converted on the fly), and optional `.mkv` remuxing.
* **Local folders or S3**: serve from disk, or put a fast cached front on AWS S3, Cloudflare R2, MinIO or Garage.
* **No database**: titles, tags and album art come from your files (or small sidecar files next to them).
* **One static binary (or compact native desktop app)**: native macOS (`.dmg`), Windows (`.exe`), and Linux (`.AppImage` / `.deb`) desktop app (`~4–10 MB`) with built-in file explorer, preview pane, Wi-Fi QR card, and menu-bar/tray icon, plus ~3.6 MB static CLI binaries and Docker. Zero Go dependencies, zero npm, zero Electron.

## Quick start

**Desktop App**

Download the native desktop app from [attumm.github.io/silo/downloads/](https://attumm.github.io/silo/downloads/) or [Releases (`v1.2.3`)](https://github.com/Attumm/silo/releases/tag/v1.2.3) (macOS `.dmg`, Windows `.exe`, Linux `.AppImage` / `.deb`). Pick a folder, flip on the protocols you want, and scan the QR code from your phone.

On **macOS**, you can also install **`Silo.app`** directly via **[Attumm/homebrew-tap](https://github.com/Attumm/homebrew-tap)** (or our SHA-256 verified installer) to open immediately on macOS 15+ without a Gatekeeper prompt:
```bash
brew tap attumm/tap && brew trust attumm/tap
brew install --cask attumm/tap/silo
# or without Homebrew:
curl -fsSL https://attumm.github.io/silo/install.sh | sh -s -- --desktop
```
*(If opening a browser-downloaded `.dmg` directly on macOS 15 Sequoia, allow first launch in **System Settings → Privacy & Security → Open Anyway**, or run `xattr -dr com.apple.quarantine /Applications/Silo.app`. On **Windows**, because the `.exe` is unsigned, SmartScreen may prompt once — click **More info → Run anyway**.)*

**Docker**
```bash
docker run -d --name silo -p 8000:8000 \
  -v "$HOME/Videos:/files:ro" \
  ghcr.io/attumm/silo:latest -readonly=true
```

**macOS & Linux CLI** ([Attumm/homebrew-tap](https://github.com/Attumm/homebrew-tap))
```bash
# Homebrew (macOS & Linux)
brew install attumm/tap/silo

# Or one-line SHA-256 verified installer
curl -fsSL https://attumm.github.io/silo/install.sh | sh
silo -base ~/Videos -readonly=true
```

**Windows CLI** ([Attumm/scoop-bucket](https://github.com/Attumm/scoop-bucket))
```powershell
scoop bucket add attumm https://github.com/Attumm/scoop-bucket
scoop install silo
```

Then open **http://localhost:8000/modern/** — your folder, browsable, searchable and playable.

> Direct `.tar.gz`/`.zip` archives, ARM, Go toolchain and the `ffmpeg` image: see [Installation](https://attumm.github.io/silo/getting-started/installation/), or grab a binary from [Releases](https://github.com/Attumm/silo/releases).

---

## Use it with…

Every feature below runs from the same process. Turn on what you need with a flag, then paste a URL into the app. In the examples, replace `192.168.1.50` with your server's address.

### 📺 Your Smart TV
```bash
silo -base /srv/media -dlna=true
```
Open your TV's media player — **Silo** shows up automatically. Works with LG, Samsung, Sony / Google TV, Roku, Kodi, Infuse and VLC, including seeking and subtitles.
→ [Smart TV guide](https://attumm.github.io/silo/use-cases/smart-tv-home-theater/)

### 🎬 VLC, MPV and the browser
```bash
vlc "http://192.168.1.50:8000/list/xspf/?type=video"     # whole library, with folders & subtitles
mpv "http://192.168.1.50:8000/list/m3u/?dirs=music"      # any folder as a playlist
```
In the browser, videos stream with seeking and subtitles. Add `-remux=true` (with `ffmpeg` installed) to play `.mkv` files in Chrome and Safari.
→ [Video guide](https://attumm.github.io/silo/use-cases/vlc-mpv-and-browser-video/)

### 🎵 Music apps
```bash
silo -base /srv/music -subsonic=true -probe=true
```
Add `http://192.168.1.50:8000` as a server in Symfonium, Feishin, Supersonic, Amperfy or DSub. Artists, albums and cover art come from your tags — no import step.
→ [Music guide](https://attumm.github.io/silo/use-cases/personal-music-streaming/)

### 🎧 Podcast apps & audiobooks
Subscribe to any folder as a podcast in Apple Podcasts, Pocket Casts, Overcast or AntennaPod:
```
http://192.168.1.50:8000/list/rss/?dirs=audiobooks&orderby=date
```
→ [Podcasts guide](https://attumm.github.io/silo/use-cases/podcasts-and-audiobooks/)

### 📚 E-readers & comics
Add an OPDS catalog in KOReader (Kindle, Kobo, Boox), Panels, Chunky or Thorium:
```
http://192.168.1.50:8000/list/opds/?dirs=books
```
→ [E-books guide](https://attumm.github.io/silo/use-cases/ebooks-and-comics/)

### 🗂️ Finder, Explorer and the Files app
```bash
silo -base /srv/files -webdav=true
```
In Finder press `⌘K` and connect to `http://192.168.1.50:8000/webdav/`. Also works in Windows Explorer, iOS / Android Files, Infuse and Kodi.
→ [Network drive guide](https://attumm.github.io/silo/use-cases/mount-as-network-drive/)

### ☁️ S3 buckets
Serve an S3 / R2 / MinIO bucket with a local disk cache, or expose your folder *as* an S3 endpoint for `aws` CLI and `rclone`:
```bash
silo -backend s3 -s3-endpoint https://s3.amazonaws.com -s3-bucket my-media \
     -s3-access-key "$AWS_ACCESS_KEY_ID" -s3-secret-key "$AWS_SECRET_ACCESS_KEY" \
     -s3-cache-dir /var/cache/silo
```
→ [S3 guide](https://attumm.github.io/silo/use-cases/s3-gateway-and-edge-cache/)

### 📥 A drop-box for others
Share your archive read-only and let people upload into their own inbox, without being able to change or delete anything:
```bash
silo -base /srv/archive -readonly=true -inbox=true
```
→ [Inbox guide](https://attumm.github.io/silo/use-cases/safe-dropbox-inbox/)

### 🔧 Scripts and your own apps
Everything is a JSON API with filtering, search, sorting and pagination — the same filters work on every feed above.
```bash
curl "http://192.168.1.50:8000/list/?q=holiday&type=image&orderby=-date&pagesize=25"
```
→ [JSON API reference](https://attumm.github.io/silo/reference/json-api/) · [Filters & feeds](https://attumm.github.io/silo/reference/url-filters-and-feeds/)

---

## Sharing it online

Silo is designed to sit on the public internet, not just your LAN:

* **Traffic never reaches your disk.** Listings, search, feeds, WebDAV browsing, DLNA and Subsonic are answered from an in-memory snapshot. Disk (or S3) is only read by a background sync on a timer you choose (`-sync`, default 10 minutes), and when a file is actually downloaded.
* **Read-only by default when you want it.** `-readonly=true` disables uploads and deletes over HTTP.
* **Protected writes.** `-apikey` requires a key for uploads and deletes.
* **HTTPS built in.** `-tls-cert` / `-tls-key`, or run behind your reverse proxy of choice.
* **No path tricks.** Clients never see or send real file paths, so path traversal is impossible by design.

```bash
silo -base /srv/public -host 0.0.0.0:443 -readonly=true \
     -tls-cert /etc/ssl/fullchain.pem -tls-key /etc/ssl/privkey.pem
```

---

## How Silo compares

Silo is for when you want your files available everywhere, quickly, without running a media platform.

* **Jellyfin / Plex** give you a full media center with user accounts, watch history and live transcoding. Choose them if you need those. Silo has no library import, no database and nothing to maintain: your folder *is* the library.
* **Navidrome** is a dedicated music server. Silo speaks the same OpenSubsonic protocol and also serves your video, books and documents.
* **copyparty / dufs / `python -m http.server`** are great file servers. Silo adds TV, music, podcast and e-reader protocols, and is built to stay fast under public traffic.
* **`rclone serve`** exposes one protocol per process. Silo serves them all from one index.

---

## Configuration

Every option can be set as a flag or an environment variable (`readonly=true silo -base /srv`).

<details>
<summary><b>All flags</b></summary>

| Flag / Env Var | Default | Description |
| :--- | :--- | :--- |
| `-base` | `/files` | Directory to serve when `-backend=local` |
| `-host` | `0.0.0.0:8000` | Listen address (`host:port`) |
| `-sync` | `600` | Seconds between background index refreshes |
| `-readonly` | `false` | Block uploads and deletes |
| `-inbox` | `false` | Allow write-only `/inbox/` uploads, even when read-only |
| `-apikey` | `not-set` | Require `X-API-Key` or `Authorization: Bearer` for writes |
| `-cors` | `not-set` | `Access-Control-Allow-Origin` header value |
| `-remux` | `false` | Play `.mkv` / `.avi` in browsers via `ffmpeg` |
| `-dlna` | `false` | Smart TV discovery (DLNA / UPnP) |
| `-dlna-name` | `Silo (<host>)` | Name shown on TVs |
| `-subsonic` | `false` | OpenSubsonic music server API |
| `-webdav` | `false` | Read-only WebDAV drive at `/webdav/` |
| `-s3-api` | `false` | Expose an S3-compatible endpoint at `/s3/` |
| `-probe` | `false` | Read tags, durations and cover art with `ffprobe` during sync |
| `-enrich` | `false` | Run the `-probe` pass once and exit |
| `-external-url` | `not-set` | Public base URL used in feeds and DLNA links |
| `-tls-cert` / `-tls-key` | `not-set` | Serve HTTPS directly |
| `-backend` | `local` | `local` or `s3` |
| `-s3-endpoint` / `-s3-bucket` / `-s3-region` / `-s3-prefix` | | Upstream S3 location (`-s3-region` defaults to `us-east-1`) |
| `-s3-access-key` / `-s3-secret-key` | `not-set` | S3 credentials (omit for public buckets) |
| `-s3-cache-dir` / `-s3-cache-max-mb` | `not-set` / `256` | Local disk cache for S3 files |

</details>

→ [Full flag reference](https://attumm.github.io/silo/reference/flags-and-env/)

---

## How it works

```
 folder / S3 ──(background sync, every -sync seconds)──▶ in-memory snapshot
                                                              │
     browser · TV · VLC · music · podcasts · e-readers · WebDAV · S3 · JSON
```

1. **A background loop indexes your storage** into a read-only snapshot. It is the only thing that walks the disk or lists the bucket.
2. **Every request is answered from that snapshot.** No request ever triggers a scan, so the cost of traffic is bounded by your config, not by your visitors. This is enforced by an architecture test that deletes the files from disk after sync and verifies every catalog endpoint still answers.
3. **One query engine, many formats.** JSON, VLC playlists, M3U, RSS, OPDS, WebDAV, DLNA and Subsonic are all views of the same index with the same filters.
4. **Files are addressed by opaque keys**, never by filesystem paths, which rules out path traversal and maps cleanly onto S3.

Every change goes through a quality gate: race tests with ≥80% coverage, fuzzing, benchmarks, and real third-party clients (DLNA, Subsonic, WebDAV, S3, ffmpeg and headless Chromium) running against Silo in Docker.

→ [Architecture & quality gate](https://attumm.github.io/silo/reference/architecture/)

---

## Contributing

Contributions are welcome — see [CONTRIBUTING.md](./CONTRIBUTING.md), [ROADMAP.md](./ROADMAP.md), [RELEASING.md](./RELEASING.md) and [SECURITY.md](./SECURITY.md).

## License

[MIT](./LICENSE)
