# Silo Roadmap & Architecture

`silo` is a lightweight, zero-dependency storage and retrieval server built around a **security-first object key abstraction** and a **read-only in-memory `Cache`** updated exclusively by a background sync loop.

## Core Design Principles
1. **Opaque Key Abstraction (Not Raw Filesystem Paths)**: Clients address items via flat encoded `Cache` keys (`/detail/<key>`, `/content/<key>`, `/delete/<key>`) while hierarchy lives in `Directories []string`. This prevents path traversal by construction and maps 1-to-1 across Local Filesystems, S3 buckets, databases, and federated peers.
2. **Read-Only `Cache` for Requests**: HTTP handlers never mutate `Cache` or trigger backend scans. Only the background sync loop updates `Cache` and advances `Cycle` (`/cycle/` and `Last-Update`).
3. **One Query Pipeline, Many Standard Views**: Every collection endpoint (`/list/`, `/list/group/`, `/list/m3u/`, `/list/xspf/`, `/list/rss/`, `/list/opds/`, `/items`) shares the same query parameters (`filter`, `exclude`, `typeahead`, `dirs`, `orderby`, `limit`, `page`, `pagesize`).

## Feature Milestones

### Phase 0: Baseline Spec Alignment
- [x] Flat `<action>/<encoded-key>` URLs (`url.PathEscape`) with single-pass `EscapedPath()` decoding (Go 1.24 + `%` filename safe)
- [x] Strict read-only `Cache` invariant on HTTP handlers
- [x] `ListFileToGrouped` key-separator fix & pre-slice `Total-Items` pagination header

### Phase 1: Multi-Standard Media & Protocol Views over `Cache`
- [x] **First-Class VLC Support**:
  - `GET /list/xspf/` — VLC XSPF playlist with nested `<vlc:node>` folder trees from `ListFileGrouped`
  - `GET /list/m3u/` — Dynamic `#EXTM3U` playlists for VLC, MPV, IINA, foobar2000
  - Automatic remote subtitle pairing via `#EXTVLCOPT:sub-file=` and `<vlc:option>sub-file=...</vlc:option>`
  - `GET /vlc/<key>` — Single-item `.xspf` launcher + `vlc://` deep-link support
- [x] **Podcast & Media RSS 2.0 (`GET /list/rss/`)** — `<enclosure>` feeds for podcast/audiobook apps
- [x] **OPDS Catalog (`GET /list/opds/`)** — Atom acquisition feeds for KOReader, Panels, Chunky
- [x] **Autoindex HTML (`GET /items`)** — Semantic HTML listings for `rclone`, `wget`, `curl`, Kodi
- [x] **WebDAV Virtual Mount (`/webdav/`)** — `OPTIONS`, `PROPFIND` (from `Cache`), `GET`/`HEAD` for Infuse, Kodi, VLC, Finder, Explorer

### Phase 2: Browser Playback, Subtitles & Zero-npm Web UI
- [x] **Auto-Paired Subtitles & `.srt` → `WebVTT` (`GET /vtt/<key>`)**
- [x] **Opt-in Container Remuxing (`GET /remux/<key>`)** when `ffmpeg` is enabled
- [x] **Fast Zero-npm Web UI** with collapsible directory tree (`PR #2`), shareable deep-links (`PR #3`), event delegation, manual media-type override, and one-click VLC / M3U / RSS / OPDS / WebDAV links

### Phase 3: Pluggable Storage, Bidirectional S3 + Cache Layers, Metadata, Inbox & TLS
- [x] **`Storage` Interface** (`LocalStorage` + `S3Storage`) with Windows path normalization & `r.Context()` cancellation
- [x] **S3 Inbound + Cache Layers**: Sync upstream S3 buckets (`ListObjectsV2`) into Layer 1 (In-Memory `Cache`) + Layer 2 (Optional Read-Through Disk Cache)
- [x] **S3-Compatible Outbound API (`/s3/`)**: `ListObjectsV2` over `Cache` + `HEAD`/`GET`/`PUT`/`DELETE` for `rclone`, AWS CLI, and tiered `silo`-to-`silo` caching
- [x] **Shadow Metadata Sidecars** (`<filename>.meta.json`) ingested during sync
- [x] **Users / Inbox Isolation (`POST /inbox/`)** write-only dropbox workflow
- [x] **Native TLS** (`-tls-cert` / `-tls-key`)

### Phase 4: LAN Discovery, Specialized Audio & Multi-Node Redundancy
- [x] **DLNA / UPnP MediaServer** (`SSDP` + `ContentDirectory` & `ConnectionManager` SOAP/DIDL-Lite over `Cache` for Smart TVs)
- [x] **OpenSubsonic API** (`/rest/*` XML & JSON over `Cache` for dedicated music clients: `Symfonium`, `Supersonic`, `Feishin`)
- [ ] **Multi-Peer Federation & Data Redundancy** (configurable replication factor & checksum verification across peers)

## Next Steps (100% Stdlib, Zero DB)

All items below stay 100% Go standard library, require zero database, and preserve `silo`'s strictly read-only `Cache` model:

- [ ] **Streaming On-the-Fly `.zip` Downloads (`GET /list/zip/`)**: Stream a `.zip` archive directly over `handleParameters()` using stdlib `archive/zip` (`zip.Store` — zero compression CPU, zero temp disk) so any folder or filtered search (`/list/zip/?dirs=photos&q=trip`) becomes a single-click download across both Local FS and S3.
- [ ] **Bounded Layer-2 S3 Cache Eviction (`-s3-cache-total-mb`)**: Add a total disk-budget cap on `-s3-cache-dir` enforced inside the background `syncFiles` loop (pruning oldest/orphaned cached blobs by mtime so HTTP reads stay lock-free and side-effect-free).
- [ ] **Stateless HMAC Expiring Share URLs (`?exp=<unix>&sig=<hmac>`) + Optional `-readkey`**: Optional `-readkey` (supporting HTTP Basic Auth + `X-API-Key` so Finder WebDAV, KOReader OPDS, and Podcast clients can authenticate on private instances), paired with stateless HMAC-SHA256 signed URLs derived from `-apikey` for 1-click temporary file/playlist sharing without a database.
- [ ] **`ETag` / `304 Not Modified` on `/list/*` Feeds**: Emit `ETag: W/"<lastCycle>"` on `/list/`, `/list/rss/`, `/list/opds/`, `/list/xspf/`, and `/list/m3u/` and short-circuit `If-None-Match` with `304 Not Modified` so polling podcast/RSS clients and browsers consume near-zero bandwidth.
- [ ] **Constant-Memory Streaming S3 Uploads & Cold-Cache Singleflight**: Use `UNSIGNED-PAYLOAD` (or temp-file spooling above 16 MB) in `S3Storage.Put` instead of buffering large uploads in RAM, and coalesce simultaneous cold Layer-2 S3 reads on the same key with a small mutex map.
- [ ] **Automatic Let's Encrypt ACME (`-autocert-domain`) & Multi-Peer Federated Redundancy**: Covered by the phases above.
