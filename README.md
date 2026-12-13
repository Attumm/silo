# silo

[![Release](https://img.shields.io/github/v/release/Attumm/silo)](https://github.com/Attumm/silo/releases)
[![Quality Gate](https://github.com/Attumm/silo/actions/workflows/ci.yml/badge.svg)](https://github.com/Attumm/silo/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Attumm/silo/actions/workflows/release.yml/badge.svg)](https://github.com/Attumm/silo/actions/workflows/release.yml)
[![Documentation](https://img.shields.io/badge/docs-hugo-00ADD8.svg)](https://attumm.github.io/silo/)
[![Zero Go Dependencies](https://img.shields.io/badge/go.mod-0%20dependencies-00ADD8.svg)](./go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](./LICENSE)

Lightweight, zero-dependency Go storage and retrieval server — **[Full Documentation](https://attumm.github.io/silo/)**.

`silo` indexes a storage backend (local filesystem or S3-compatible object storage) into a **read-only in-memory `Cache`** via a controlled background sync loop, and exposes that index across a unified JSON REST API, bundled zero-npm web UIs, and standard media/file protocols (**DLNA/UPnP Smart TVs, OpenSubsonic, VLC XSPF, M3U8, Podcast/Media RSS 2.0, OPDS 1.2, WebDAV, S3 `ListObjectsV2`, WebVTT subtitles, and Autoindex HTML**).

---

## Core Architecture & Security Model

1. **Opaque Key Abstraction (No Raw Filesystem Paths)**: Clients never address OS paths directly. Every item is resolved against `Cache` using an encoded key (`/detail/<key>`, `/content/<key>`, `/delete/<key>`), while folder hierarchy is represented as a virtual slice `Directories []string`. This prevents path traversal by construction and maps 1-to-1 onto both filesystems and S3 key prefixes.
2. **Syscall-Decoupled `Cache` (`Snapshot`) — The Architectural Centerpiece**: HTTP requests **never** mutate `Cache` or trigger disk/bucket scans. In containerized architectures (Docker/Kubernetes/OverlayFS/seccomp-bpf/virtiofs/CSI/S3), filesystem metadata syscalls (`openat`, `getdents64`, `fstatat`) are the primary scaling bottleneck. By confining storage walks strictly to the `-sync`-configured background loop (`syncFiles` → `syncOnce`) and advancing `Cycle` only when entries actually change, backend metadata I/O is `O(1)` bounded by config rather than web traffic — allowing a single `silo` binary to serve millions of catalog, search, feed, `HEAD`, WebDAV `PROPFIND`, S3 `List`/`HeadObject`, DLNA, and OpenSubsonic calls per hour purely from lock-free user-space RAM with zero host syscalls.
3. **One Query Engine, Many Standard Views**: Every collection endpoint (`/list/`, `/list/group/`, `/list/xspf/`, `/list/m3u/`, `/list/rss/`, `/list/opds/`, `/items`) accepts the exact same query parameters.
4. **Zero External Dependencies**: Compiled into a single static Go binary (`CGO_ENABLED=0`) with embedded static web assets (`//go:embed`) and zero npm/Node build steps.

---

## Installation & Quick Start

### Install Prebuilt Binary (macOS & Linux — SHA-256 Verified)
```bash
curl -fsSL https://raw.githubusercontent.com/Attumm/silo/master/scripts/install.sh | sh
```
*(Prebuilt static archives for **macOS** `arm64`/`amd64`, **Linux** `amd64`/`arm64`/`armv7`, and **Windows** `amd64`/`arm64` are available on [GitHub Releases](https://github.com/Attumm/silo/releases).)*

### Install via Go Toolchain (Go 1.24+)
```bash
CGO_ENABLED=0 go install github.com/Attumm/silo@latest
```

### Run Locally From Source
```bash
go build -o silo .
./silo -base /path/to/files -host 127.0.0.1:8000
```

### Run With Docker / GHCR (`linux/amd64`, `linux/arm64`)
```bash
docker run -d --name silo -p 8000:8000 -v "$PWD/files:/files:ro" ghcr.io/attumm/silo:latest
# Or build locally with Docker Compose:
mkdir -p files && docker compose up --build -d
```
Then open `http://127.0.0.1:8000/` (or `http://127.0.0.1:8000/modern/`). See [CONTRIBUTING.md](./CONTRIBUTING.md), [RELEASING.md](./RELEASING.md), and [SECURITY.md](./SECURITY.md) for development and release workflows.

---

## Features & Usage Examples

### 1. Environment Variable & CLI Configuration
All settings can be configured via environment variables and overridden via command-line flags.

| Flag / Env Var | Default | Description |
| :--- | :--- | :--- |
| `-base` / `base` | `/files` | Local base directory when `-backend=local` |
| `-host` / `host` | `0.0.0.0:8000` | HTTP/HTTPS listen address (`host:port`) |
| `-sync` / `sync` | `600` | Seconds between background cache sync cycles |
| `-readonly` / `readonly` | `false` | Block mutating endpoints (`upload`, `delete`) |
| `-inbox` / `inbox` | `false` | Allow write-only `/inbox/` uploads even when `-readonly=true` |
| `-apikey` / `apikey` | `not-set` | Require `X-API-Key` or `Authorization: Bearer` on writes/deletes |
| `-cors` / `cors` | `not-set` | Value for `Access-Control-Allow-Origin` response header |
| `-remux` / `remux` | `false` | Enable opt-in `/remux/` MP4 streaming when `ffmpeg` is installed |
| `-backend` / `backend` | `local` | Storage backend: `local` or `s3` |
| `-s3-endpoint` / `s3-endpoint` | `not-set` | Upstream S3 endpoint URL |
| `-s3-bucket` / `s3-bucket` | `""` | Upstream S3 bucket name |
| `-s3-region` / `s3-region` | `us-east-1` | Upstream S3 region for AWS SigV4 signing |
| `-s3-access-key` / `s3-access-key` | `not-set` | S3 access key ID (omit for unsigned/public endpoints) |
| `-s3-secret-key` / `s3-secret-key` | `not-set` | S3 secret access key |
| `-s3-prefix` / `s3-prefix` | `""` | Optional key prefix inside the S3 bucket |
| `-s3-cache-dir` / `s3-cache-dir` | `not-set` | Local directory for Layer-2 read-through S3 file caching |
| `-s3-cache-max-mb` / `s3-cache-max-mb` | `256` | Maximum file size (MB) cached in `-s3-cache-dir` |
| `-tls-cert` / `tls-cert` | `not-set` | Path to TLS certificate PEM file |
| `-tls-key` / `tls-key` | `not-set` | Path to TLS private key PEM file |
| `-dlna` / `dlna` | `false` | Opt-in: enable DLNA/UPnP MediaServer & SSDP multicast (`239.255.255.250:1900`) |
| `-dlna-name` / `dlna-name` | `Silo (<host>)` | Friendly server name displayed on Smart TVs and UPnP clients |
| `-subsonic` / `subsonic` | `false` | Opt-in: enable OpenSubsonic `/rest/*` music server API |
| `-webdav` / `webdav` | `false` | Opt-in: enable read-only `/webdav/` virtual mount |
| `-s3-api` / `s3-api` | `false` | Opt-in: enable outbound `/s3/` S3-compatible endpoint |
| `-probe` / `probe` | `false` | Opt-in: run `ffprobe`/`ffmpeg` during local sync to write `.meta.json` tags, durations, codecs & `.cover.jpg` |
| `-enrich` / `enrich` | `false` | One-shot CLI mode: enrich `-base` media sidecars via `ffprobe`/`ffmpeg` and exit |
| `-external-url` / `external-url` | `not-set` | Advertised public base URL (e.g. `http://192.168.1.50:8000`) for DLNA SSDP `LOCATION`, DIDL-Lite `<res>`, and feeds |

**Example (Environment Variables + Flag Override):**
```bash
readonly=true sync=120 ./silo -base /srv/media -host 127.0.0.1:8080
```

---

### 2. Read-Only Cache & Sync Cycle Telemetry (`/cycle/`, `/health`)
Clients can poll `/cycle/` (or read the `Last-Update` HTTP response header on any request) to detect whether the background sync loop has published a new `Cache` snapshot before re-fetching `/list/`. `/health` exposes server capabilities and item counts.

**Example:**
```bash
# Check the lightweight cache cycle timestamp
curl -s http://127.0.0.1:8000/cycle/

# Inspect server health, active backend, item count, and capabilities
curl -s http://127.0.0.1:8000/health
# {"backend":"local","inbox":false,"items":142,"lastCycle":1733491200,"readonly":false,"remux":false,"status":"ok"}
```

---

### 3. Unified Collection Query Engine (`/list/` & `/list/group/`)
`/list/` returns a flat JSON array of `ListFile` objects, while `/list/group/` folds those exact results into a nested folder hierarchy (`ListFileGrouped`). Pagination metadata is returned via HTTP headers (`Total-Items`, `Page`, `Page-Size`, `Last-Update`) so response bodies stay envelope-free.

Supported query parameters:
- `dirs` *(repeatable)*: Subtree prefix match on `Directories` (e.g. `?dirs=movies&dirs=scifi`)
- `filter` *(repeatable)*: Case-sensitive substring match on `Name` (ANDed across terms)
- `q`: Case-insensitive substring search on `Name`
- `exclude` *(repeatable)*: Exclude items whose `Name` contains any term
- `typeahead`: Prefix match on `Name` (sorted alphabetically)
- `type`: Media category filter (`image`, `video`, `audio`, `document`)
- `orderby`: `name`, `-name`, `date`, `-date`, `size`, `-size`
- `page`, `pagesize`, `limit`: Server-side pagination

**Example:**
```bash
# List the newest 25 videos under movies/scifi and inspect pagination headers
curl -i "http://127.0.0.1:8000/list/?dirs=movies&dirs=scifi&type=video&orderby=date&page=1&pagesize=25"

# Fetch the full nested directory tree
curl -s "http://127.0.0.1:8000/list/group/"
```

---

### 4. Opaque Key Item Detail & Byte-Range Streaming (`/detail/`, `/content/`)
Every `ListFile` returned by `/list/` includes ready-to-use hypermedia URLs (`DetailURL`, `ContentURL`, `VideoURL`, `ViewURL`, `VlcURL`, `SubtitleURL`). `/content/<encoded-key>` supports `HEAD` and HTTP `Range` (`206 Partial Content`) for instant video/audio seeking.

**Example:**
```bash
# Fetch metadata for a single item using its DetailURL
curl -s "http://127.0.0.1:8000/detail/%2Fmovies%2Fclip.mp4"

# Request a specific byte range (used by VLC, browsers, and downloaders for seeking)
curl -i -H "Range: bytes=0-1048575" "http://127.0.0.1:8000/content/%2Fmovies%2Fclip.mp4" -o /dev/null
```

---

### 5. Uploads, Deletions, Read-Only Mode & API Key Protection (`/upload/`, `/delete/`)
`POST /upload/` stores multipart files inside `base` (validated against path traversal) under optional `dirs[]` subdirectories. Mutating endpoints can be disabled globally with `-readonly=true` or protected with `-apikey`. Newly uploaded or deleted files are reflected in `Cache` on the next background sync cycle.

**Example:**
```bash
# Start silo with an API key protecting writes/deletes
./silo -base ./files -apikey my-secret-token

# Upload report.pdf into docs/2026/
curl -X POST "http://127.0.0.1:8000/upload/" \
  -H "X-API-Key: my-secret-token" \
  -F "uploadfile=@./report.pdf" \
  -F "dirs[]=docs" \
  -F "dirs[]=2026"

# Delete an indexed file via its ContentURL
curl -X DELETE "http://127.0.0.1:8000/content/%2Fdocs%2F2026%2Freport.pdf" \
  -H "X-API-Key: my-secret-token"
```

---

### 6. Write-Only Users / Inbox Isolation (`POST /inbox/`)
When running a public or shared read-only archive (`-readonly=true`), enabling `-inbox=true` opens a dedicated **write-only dropbox** at `POST /inbox/?user=<name>`. External users can submit files into `/inbox/<user>/` without being able to overwrite archive folders or delete anything.

**Example:**
```bash
# Run main archive read-only, with isolated inbox dropbox enabled
./silo -base ./files -readonly true -inbox true

# Drop a file into /inbox/alice/ (while /upload/ and DELETE remain 403 Forbidden)
curl -X POST "http://127.0.0.1:8000/inbox/?user=alice" \
  -F "uploadfile=@./photo.jpg"
```

---

### 7. Shadow Metadata Sidecars (`<filename>.meta.json`) & Opt-In `ffprobe` Enricher (`-probe`, `-enrich`)
Attach rich metadata (`Title`, `Description`, `Tags`, `SHA256`, `Artist`, `Album`, `Genre`, `Track`, `Disc`, `Year`, `DurationSec`, `Width`, `Height`, `BitrateKbps`, `VideoCodec`, `AudioCodec`, `DLNAProfile`, `CoverArt`) to any file without running a database by placing a `<filename>.meta.json` sidecar next to it (supported on both Local FS and S3, where S3 sidecar reads are memoized in RAM by `ETag`). Sidecar files are ingested automatically during background sync and omitted from raw file listings.

When `ffprobe` / `ffmpeg` are installed, you can generate real ID3v2/FLAC/Vorbis/MP4/MKV metadata sidecars and extract embedded `APIC`/`PICTURE` album art (`<file>.cover.jpg`) automatically — skipped whenever `(SourceSize, SourceMtime)` are unchanged:
- **One-shot CLI pass**: `./silo -base /srv/media -enrich true`
- **Background sync pass**: `./silo -base /srv/media -probe true -subsonic true -dlna true`

**Example:**
```bash
cat > ./files/movies/clip.mp4.meta.json << 'EOF'
{
  "Title": "Big Buck Bunny (1080p)",
  "Description": "Open movie short film",
  "Tags": ["animation", "1080p", "cc-by"],
  "SHA256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
}
EOF

# Once synced, /detail/ and feeds (XSPF, M3U8, RSS, OPDS) include the metadata automatically
curl -s "http://127.0.0.1:8000/detail/%2Fmovies%2Fclip.mp4"
```

---

### 8. First-Class VLC Support (`/list/xspf/`, `/vlc/<key>`, `vlc://`)
`silo` generates VLC's native **XSPF (`application/xspf+xml`)** format using `xmlns:vlc`:
- Preserves nested `Directories` as collapsible `<vlc:node>` folders inside VLC's playlist sidebar.
- Automatically pairs matching `.srt`, `.vtt`, or `.ass` subtitles in `Cache` and attaches them over HTTP via `<vlc:option>sub-file=...</vlc:option>`.
- `/vlc/<encoded-key>` generates a single-item `.xspf` launcher for one-click playback from the browser.

**Example:**
```bash
# Open the entire Silo library (with collapsible folder tree & subtitles) directly in VLC
vlc "http://127.0.0.1:8000/list/xspf/"

# Open only a specific folder sorted by name in VLC
vlc "http://127.0.0.1:8000/list/xspf/?dirs=movies&orderby=name"

# Fetch a single-item VLC XSPF launcher
curl -s "http://127.0.0.1:8000/vlc/%2Fmovies%2Fclip.mp4"
```

---

### 9. Dynamic M3U8 Playlists (`/list/m3u/`)
Any `/list/` query can be requested as an `#EXTM3U` playlist for **VLC, MPV, IINA, or foobar2000**, including `#EXTINF` titles and `#EXTVLCOPT:sub-file=` remote subtitle directives.

**Example:**
```bash
# Stream all audio files in MPV
mpv "http://127.0.0.1:8000/list/m3u/?type=audio&orderby=name"

# Inspect generated M3U8 playlist for a folder
curl -s "http://127.0.0.1:8000/list/m3u/?dirs=movies"
```

---

### 10. Podcast & Media RSS 2.0 Feeds (`/list/rss/`)
Turns any folder or filtered query into a valid **RSS 2.0** feed with `<enclosure url="..." length="..." type="..." />` and `<pubDate>`, ready to subscribe in **Apple Podcasts, Pocket Casts, Overcast, AntennaPod, or VLC**.

**Example:**
```bash
# Subscribe to an audiobooks folder in any podcast app using this URL:
curl -s "http://127.0.0.1:8000/list/rss/?dirs=audiobooks&orderby=date"
```

---

### 11. OPDS 1.2 E-Book & Comic Catalog (`/list/opds/`)
Exposes any query as an **OPDS 1.2 Atom acquisition catalog** (`http://opds-spec.org/acquisition`) so e-readers and comic apps (**KOReader, Panels, Chunky, Thorium**) can browse and download `.epub`, `.pdf`, `.cbz`, and `.cbr` files directly.

**Example:**
```bash
# Add http://127.0.0.1:8000/list/opds/?dirs=books as an OPDS catalog in KOReader:
curl -s "http://127.0.0.1:8000/list/opds/?dirs=books"
```

---

### 12. Semantic Autoindex HTML (`/items`)
Renders clean, JavaScript-free HTML `<ul><li><a href="...">` listings over `Cache` for CLI crawlers, **`rclone` (`http` remote)**, **Kodi HTTP directory sources**, `wget`, and `curl`.

**Example:**
```bash
# Mirror a filtered subset with wget
wget -r -np "http://127.0.0.1:8000/items?dirs=docs"

# List files via rclone's stateless HTTP remote
rclone lsf --http-url "http://127.0.0.1:8000/items" :http:
```

---

### 13. Read-Only WebDAV Virtual Mount (`/webdav/`, `-webdav=true`)
When enabled via `-webdav=true`, serves `OPTIONS`, `PROPFIND` (`Depth: 0` and `Depth: 1` answered 100% from in-memory `Cache` with zero disk/S3 scans), and byte-range `GET`/`HEAD` streams. Mounts natively in **Infuse, Kodi, VLC, macOS Finder, Windows Explorer, and iOS/Android `Files`**.

**Example:**
```bash
# Start silo with WebDAV enabled
./silo -base ./files -webdav true
# Test WebDAV directory listing via curl PROPFIND
curl -i -X PROPFIND -H "Depth: 1" "http://127.0.0.1:8000/webdav/"

# macOS Finder: Press Cmd+K and enter:
#   http://127.0.0.1:8000/webdav/
#
# Linux (davfs2) or rclone webdav:
rclone ls --webdav-url "http://127.0.0.1:8000/webdav/" :webdav:
```

---

### 14. Auto-Paired Subtitles & On-the-Fly `.srt` → `WebVTT` (`/vtt/<key>`)
HTML5 `<video>` requires `WebVTT` and rejects `.srt` subtitles. Whenever a video in `Cache` has a matching `.srt` or `.vtt` file in the same directory, `ListFile.SubtitleURL` is populated automatically and `/vtt/<encoded-key>` converts `.srt` timestamps (`00:00:01,250`) to `WEBVTT` (`00:00:01.250`) on the fly.

**Example:**
```bash
# Stream an indexed .srt file converted to WebVTT in real time
curl -s "http://127.0.0.1:8000/vtt/%2Fmovies%2Fclip.srt"
```

---

### 15. Opt-In Container Remuxing (`/remux/<key>`)
Browsers often fail to open `.mkv` or `.avi` containers even when the underlying video stream is standard H.264. When started with `-remux=true` (and `ffmpeg` is in `PATH`), `/remux/<encoded-key>` remuxes video streams on the fly into fragmented MP4 (`-c:v copy -c:a aac`) without modifying stored files.

**Example:**
```bash
# Start silo with opt-in remuxing enabled
./silo -base ./files -remux true

# Stream an .mkv file remuxed to fragmented MP4
curl -I "http://127.0.0.1:8000/remux/%2Fmovies%2Farchive.mkv"
```

---

### 16. S3 Inbound Storage Backend + Layer-2 Read-Through Cache (`-backend=s3`)
`silo` can index an upstream S3-compatible bucket (AWS S3, MinIO, Cloudflare R2, Garage) using pure-stdlib AWS Signature V4:
- **Layer 1 (In-Memory Metadata `Cache`)**: `syncFiles` paginates `ListObjectsV2` into `Cache`, so user `/list/`, playlists, RSS, and WebDAV `PROPFIND` trigger **zero upstream S3 `LIST` requests**.
- **Layer 2 (Read-Through Disk Cache)**: When `-s3-cache-dir` is set, objects up to `-s3-cache-max-mb` are cached atomically on local disk on first read; larger files stream via HTTP `Range` requests.

**Example:**
```bash
./silo \
  -backend s3 \
  -s3-endpoint https://s3.us-east-1.amazonaws.com \
  -s3-bucket my-media-bucket \
  -s3-region us-east-1 \
  -s3-access-key "$AWS_ACCESS_KEY_ID" \
  -s3-secret-key "$AWS_SECRET_ACCESS_KEY" \
  -s3-cache-dir /var/cache/silo \
  -s3-cache-max-mb 512
```

---

### 17. S3-Compatible Outbound API (`/s3/`, `-s3-api=true`) & Tiered `silo`-to-`silo` Caching
When enabled via `-s3-api=true`, `/s3/` exposes `silo` itself as a path-style S3 endpoint (`ListObjectsV2` served directly from in-memory `Cache`, plus `GET`, `HEAD`, `PUT`, and `DELETE` on `/s3/<bucket>/<key>`). Because `silo` both speaks S3 inbound and serves S3 outbound, a downstream edge `silo` can mount an upstream `silo` for **tiered LAN/edge caching**.

**Example (AWS CLI / `rclone`):**
```bash
# Start silo with outbound S3 API enabled
./silo -base ./files -s3-api true
# List Silo's in-memory index using AWS CLI (no credentials needed when -apikey is unset)
aws --no-sign-request --endpoint-url http://127.0.0.1:8000/s3 s3 ls s3://silo/ --recursive

# Download a file via S3 protocol
aws --no-sign-request --endpoint-url http://127.0.0.1:8000/s3 s3 cp s3://silo/movies/clip.mp4 ./clip.mp4
```

**Example (Tiered `silo`-to-`silo` Edge Cache):**
```bash
# Upstream origin node (port 8000) with outbound S3 enabled
./silo -base /mnt/nas/library -host 0.0.0.0:8000 -s3-api true

# Downstream edge cache node (port 8001) indexing upstream via /s3 and caching hot files on SSD
./silo \
  -backend s3 \
  -s3-endpoint http://origin.lan:8000/s3 \
  -s3-bucket silo \
  -s3-cache-dir /nvme/silo-edge-cache \
  -host 0.0.0.0:8001
```

---

### 18. Native TLS / HTTPS (`-tls-cert`, `-tls-key`)
Serve HTTPS directly from the `silo` binary without requiring an external reverse proxy.

**Example:**
```bash
./silo \
  -base /srv/files \
  -host 0.0.0.0:8443 \
  -tls-cert /etc/ssl/silo/fullchain.pem \
  -tls-key /etc/ssl/silo/privkey.pem
```

---

### 19. Bundled Zero-npm Web Frontends & Deep-Linking
All frontends are compiled directly into the Go binary (`//go:embed web/*`) with zero external build tools:

- **`/`** — Frontend chooser landing page
- **`/modern/`** — **Modern Silo UI (ThemeForest Pro)**: Full-featured workspace surfacing the collapsible directory tree, shareable deep-links, Connect/Feeds & Mounts hub (XSPF, M3U8, RSS, OPDS, WebDAV, S3, Autoindex), VLC launchers, `CC` WebVTT subtitles, Remux MP4 tab, Shadow Metadata chips, and dual Archive/Inbox uploads
- **`/themeforest/`** — Clean SaaS cloud-drive dashboard
- **`/codrops/`** — Editorial obsidian & bone kinetic index & gallery UI
- **`/classic/`** — Minimal lightweight grid/list browser
- **`/legacy/`** — Original 2019 single-file Vue UI (`index.html`)

**Example (Shareable Deep-Linking in `/modern/`):**
```text
# Open /modern/ directly inside movies/scifi with clip.mp4 opened in the player modal:
http://127.0.0.1:8000/modern/?dirs=movies&dirs=scifi&open=%2Fdetail%2F%252Fmovies%252Fscifi%252Fclip.mp4
```

---

### 20. DLNA / UPnP MediaServer for Smart TVs (`/dlna/`, `-dlna=true`)
When enabled via `-dlna=true`, `silo` announces itself over LAN multicast (`SSDP` `M-SEARCH` responder + periodic `NOTIFY ssdp:alive` on `239.255.255.250:1900`, explicitly joining every active IPv4 multicast interface) as a **DLNA DMS-1.50 MediaServer** and serves `ContentDirectory:1` & `ConnectionManager:1` SOAP actions directly from in-memory `Cache`:
- **Zero-config Smart TV discovery & quirk compliance**: Automatically appears on **LG webOS, Samsung Tizen, Sony Bravia / Google TV, Roku Media Player, Infuse, Kodi, and VLC ("Universal Plug'n'Play")**, with monotonic 32-bit `ui4` `<SystemUpdateID>`, UPnP SOAP Fault `701` on invalid `ObjectID`, and exact `DLNA.ORG_PN` profiles (`AVC_MP4_MP_HD_720p_AAC`, `MATROSKA`, `MP3`, `JPEG_LRG`), `<res duration="H:MM:SS.000" resolution="WxH">`, and `TimeSeekRange.dlna.org` headers when sidecar metadata is present (`-probe=true`).
- **TV Seeking & External Subtitles**: Sends `contentFeatures.dlna.org` (`DLNA.ORG_OP=01` byte-range flag) and `transferMode.dlna.org: Streaming` on `/content/`, and attaches paired `.srt` subtitles in DIDL-Lite XML via both `<sec:CaptionInfoEx>` (Samsung TVs) and `<res protocolInfo="http-get:*:text/srt:*">` (LG, Sony, VLC).
- **Physical TVs & Docker Networking**: Standard Docker `-p 8000:8000` bridge NAT drops LAN IGMP multicast (`239.255.255.250:1900`). For physical Smart TVs on **Linux** Docker hosts, use `docker-compose.dlna.yml` (`network_mode: host`):
  ```bash
  docker compose -f docker-compose.dlna.yml up --build -d
  ```
  On **macOS** (where Docker Desktop runs inside a Linux VM isolated from Wi-Fi multicast), run the native `./silo -dlna true -probe true` binary directly on the Mac, or pass `-external-url http://<lan-ip>:8000` behind custom L3/reverse-proxy setups.

**Example:**
```bash
# Run silo on LAN with a custom TV display name
./silo -base /srv/media -host 0.0.0.0:8000 -dlna true -dlna-name "Living Room Silo"

# Inspect the UPnP MediaServer root descriptor
curl -s "http://127.0.0.1:8000/dlna/device.xml"

# Query root DLNA folders via ContentDirectory SOAP Browse
curl -s -X POST "http://127.0.0.1:8000/dlna/control/contentdirectory" \
  -H 'Content-Type: text/xml; charset="utf-8"' \
  -H 'SOAPAction: "urn:schemas-upnp-org:service:ContentDirectory:1#Browse"' \
  -d '<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>0</StartingIndex><RequestedCount>50</RequestedCount></u:Browse></s:Body></s:Envelope>'
```

---

### 21. OpenSubsonic Music Server API (`/rest/*`, `-subsonic=true`)
When enabled via `-subsonic=true`, exposes `silo`'s audio library over the **Subsonic / OpenSubsonic (`1.16.1`)** protocol in both XML and JSON (`?f=json` / `?f=jsonp`), backed 100% by `Cache` + `ShadowMeta` + automatic folder cover-art detection (`cover.jpg`, `folder.jpg`, `front.jpg`). Works natively with **Symfonium, Feishin, Supersonic, Amperfy, DSub, and Play:Sub** (supporting password, `enc:` hex, token+salt `t`/`s`, or API key auth when `-apikey` is set).

**Example:**
```bash
# Start silo with OpenSubsonic enabled, then configure your music app with Server URL: http://127.0.0.1:8000
./silo -base /srv/music -subsonic true

# Verify OpenSubsonic server status in JSON
curl -s "http://127.0.0.1:8000/rest/ping.view?u=silo&v=1.16.1&c=cli&f=json"

# Browse indexed artists/folders and albums
curl -s "http://127.0.0.1:8000/rest/getIndexes.view?u=silo&v=1.16.1&c=cli&f=json"
curl -s "http://127.0.0.1:8000/rest/getAlbumList2.view?type=newest&u=silo&v=1.16.1&c=cli&f=json"
```

---

### 22. On-the-Fly Type & Format Override (`?as=`)
Files without extensions (or raw blobs stored as `application/octet-stream`) can have their served `Content-Type` (or subtitle format) overridden on the fly via `?as=<video|audio|image|text|vtt|pdf|mime/subtype>` on `/content/<encoded-key>` — also wired automatically into the **Viewer Mode** override tabs (`Video`, `Image`, `Audio`, `Text`) inside `/modern/`.

**Example:**
```bash
# Stream an extensionless raw blob as video/mp4 so Safari/Chrome HTML5 <video> plays it
curl -I "http://127.0.0.1:8000/content/%2Fraw%2Fcapture_001?as=video"

# Override with an explicit MIME type on the fly
curl -I "http://127.0.0.1:8000/content/%2Fraw%2Ftrack_01?as=audio/flac"

# Convert an .srt subtitle to WebVTT on the fly via ?as=vtt
curl -s "http://127.0.0.1:8000/content/%2Fmovies%2Fclip.srt?as=vtt"
```

---

### 23. Enforced Quality Gate (`make quality-gate`, `.github/workflows/ci.yml`, `.githooks/pre-push`)
Every commit is gated by [scripts/quality-gate.sh](./scripts/quality-gate.sh) (locally via `make quality-gate` / `make hooks` and in GitHub Actions via [.github/workflows/ci.yml](./.github/workflows/ci.yml)):

1. **Gate 1 — Go Static, Race, Syscall-Decoupled `Cache` Invariants, ≥80% Coverage, Fuzzing, Benchmarks & `pprof`**:
   - `gofmt -l *.go` clean, 0 external `require` entries in `go.mod`, cross-OS `go vet` (`linux`/`darwin`/`windows`), `CGO_ENABLED=0` static build.
   - **Permanent `Cache` Syscall-Decoupling Gate ([arch_gate_test.go](./arch_gate_test.go))**: Static AST verification banning `/resync` routes, HTTP-triggered storage walks, HTTP `Cache` mutations, and `os.*` metadata syscalls in `Snapshot` view modules; plus a runtime proof that deletes the entire backing directory from disk and arms a fail-on-touch `Storage` trap after `syncOnce`, verifying all 39 catalog/search/feed/`HEAD`/WebDAV/S3/DLNA/Subsonic endpoints serve 100% from RAM.
   - `go test -race -shuffle=on -covermode=atomic` with an enforced **≥80% statement coverage** threshold.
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

```bash
make quality-gate   # Run full Gate 1 + Gate 2 + Gate 3
make hooks          # Enable local .githooks/pre-push gate
```

---

## TODO / High-Leverage Next Steps (100% Stdlib, Zero DB)

All items below stay 100% Go standard library, require zero database, and preserve `silo`'s strictly read-only `Cache` model:

- [ ] **Streaming On-the-Fly `.zip` Downloads (`GET /list/zip/`)**: Stream a `.zip` archive directly over `handleParameters()` using stdlib `archive/zip` (`zip.Store` — zero compression CPU, zero temp disk) so any folder or filtered search (`/list/zip/?dirs=photos&q=trip`) becomes a single-click download across both Local FS and S3.
- [ ] **Bounded Layer-2 S3 Cache Eviction (`-s3-cache-total-mb`)**: Add a total disk-budget cap on `-s3-cache-dir` enforced inside the background `syncFiles` loop (pruning oldest/orphaned cached blobs by mtime so HTTP reads stay lock-free and side-effect-free).
- [ ] **Stateless HMAC Expiring Share URLs (`?exp=<unix>&sig=<hmac>`) + Optional `-readkey`**: Optional `-readkey` (supporting HTTP Basic Auth + `X-API-Key` so Finder WebDAV, KOReader OPDS, and Podcast clients can authenticate on private instances), paired with stateless HMAC-SHA256 signed URLs derived from `-apikey` for 1-click temporary file/playlist sharing without a database.
- [ ] **`ETag` / `304 Not Modified` on `/list/*` Feeds**: Emit `ETag: W/"<lastCycle>"` on `/list/`, `/list/rss/`, `/list/opds/`, `/list/xspf/`, and `/list/m3u/` and short-circuit `If-None-Match` with `304 Not Modified` so polling podcast/RSS clients and browsers consume near-zero bandwidth.
- [ ] **Constant-Memory Streaming S3 Uploads & Cold-Cache Singleflight**: Use `UNSIGNED-PAYLOAD` (or temp-file spooling above 16 MB) in `S3Storage.Put` instead of buffering large uploads in RAM, and coalesce simultaneous cold Layer-2 S3 reads on the same key with a small mutex map.
- [ ] **Automatic Let's Encrypt ACME (`-autocert-domain`) & Multi-Peer Federated Redundancy**: See [ROADMAP.md](./ROADMAP.md) for full architectural details.
