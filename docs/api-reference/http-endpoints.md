# HTTP API & Unified Query Engine

## Unified Collection Query Parameters

Every collection endpoint (`/list/`, `/list/group/`, `/list/xspf/`, `/list/m3u/`, `/list/rss/`, `/list/opds/`, `/items`) shares one in-memory query engine over `Snapshot`:

| Parameter | Example | Behavior |
| :--- | :--- | :--- |
| `q` | `?q=solaris` | Case-insensitive substring search on item names |
| `filter` | `?filter=2026&filter=clip` | Require all terms in item name |
| `exclude` | `?exclude=.tmp` | Exclude items matching any term |
| `typeahead` | `?typeahead=Sol` | Prefix match sorted alphabetically |
| `dirs` | `?dirs=Movies&dirs=SciFi` | Filter to virtual folder prefix `["Movies", "SciFi"]` |
| `type` | `?type=video` | Filter by media category (`video`, `audio`, `image`, `book`, `text`) |
| `orderby` | `?orderby=-size` | Sort by `name`, `-name`, `date`, `-date`, `size`, `-size` |
| `page` & `pagesize` | `?page=1&pagesize=50` | 1-based pagination (`Total-Items`, `Page`, `Page-Size` headers) |
| `limit` | `?limit=25` | Cap returned slice length |

Every response carries `Last-Update: <cycle-unix-seconds>`, matching `GET /cycle/`.

## Per-Item & System Endpoints

| Method & Route | Description |
| :--- | :--- |
| `GET /health` | Server status, `version`, `backend`, `items`, `lastCycle`, and active protocol flags |
| `GET /cycle/` | Current `Snapshot` cycle timestamp (10 bytes from RAM; only changes when storage changes) |
| `GET /detail/<encoded-key>` | Single-item `ListFile` JSON projection (including `SubtitleURL` and `Meta`) |
| `GET\|HEAD /content/<encoded-key>` | Byte-range media/file stream (`HEAD` resolves in RAM with zero `os.Open` syscalls) |
| `GET /content/<encoded-key>?as=<type>` | On-the-fly `Content-Type` / format override (`video`, `audio`, `image`, `text`, `vtt`, `pdf`, `application/json`, or passive `mime/subtype`) |
| `GET /vtt/<encoded-key>` | Converts `.srt` to `WebVTT` (`text/vtt; charset=utf-8`) on the fly |
| `GET /remux/<encoded-key>` | Opt-in (`-remux=true`) fragmented MP4 container remux via `ffmpeg` |
| `GET /vlc/<encoded-key>` | Single-track XSPF launcher for VLC |
| `POST /upload/` | Multipart upload (`uploadfile` + `dirs[]`); atomic temp-file rename; gated by `-readonly` & `-apikey` |
| `POST\|PUT /inbox/<subpath>` | Opt-in (`-inbox=true`) create-only dropbox (`409 Conflict` if file exists; never overwrites) |
| `DELETE /delete/<encoded-key>` | Deletes item (and sidecars); gated by `-readonly` & `-apikey` |
