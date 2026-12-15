---
title: "JSON API, Uploads & Metadata"
linkTitle: "JSON API & Metadata"
description: "Query the in-memory index as JSON, stream byte ranges, upload and delete files, and attach metadata with sidecar files."
weight: 3
badge: "Reference"
---

## Read-Only Cache & Sync Cycle Telemetry (`/cycle/`, `/health`)
Clients can poll `/cycle/` (or read the `Last-Update` HTTP response header on any request) to detect whether the background sync loop has published a new `Cache` snapshot before re-fetching `/list/`. `/health` exposes server capabilities and item counts.

**Example:**
```bash
# Check the lightweight cache cycle timestamp
curl -s http://127.0.0.1:8000/cycle/

# Inspect server health, active backend, item count, and capabilities
curl -s http://127.0.0.1:8000/health
# {"backend":"local","inbox":false,"items":142,"lastCycle":1733491200,"readonly":false,"remux":false,"status":"ok"}
```

## Unified Collection Query Engine (`/list/` & `/list/group/`)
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

## Opaque Key Item Detail & Byte-Range Streaming (`/detail/`, `/content/`)
Every `ListFile` returned by `/list/` includes ready-to-use hypermedia URLs (`DetailURL`, `ContentURL`, `VideoURL`, `ViewURL`, `VlcURL`, `SubtitleURL`). `/content/<encoded-key>` supports `HEAD` and HTTP `Range` (`206 Partial Content`) for instant video/audio seeking.

**Example:**
```bash
# Fetch metadata for a single item using its DetailURL
curl -s "http://127.0.0.1:8000/detail/%2Fmovies%2Fclip.mp4"

# Request a specific byte range (used by VLC, browsers, and downloaders for seeking)
curl -i -H "Range: bytes=0-1048575" "http://127.0.0.1:8000/content/%2Fmovies%2Fclip.mp4" -o /dev/null
```

## Uploads, Deletions, Read-Only Mode & API Key Protection (`/upload/`, `/delete/`)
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

## Shadow Metadata Sidecars (`<filename>.meta.json`) & Opt-In `ffprobe` Enricher (`-probe`, `-enrich`)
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

## On-the-Fly Type & Format Override (`?as=`)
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
