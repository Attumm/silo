---
title: "VLC / mpv Playlists, Auto-Subtitles & Browser .mkv Playback"
linkTitle: "VLC, Subtitles & .mkv Remux"
description: "Open collapsible folder trees in VLC with auto-paired .srt subtitles, or play .mkv and extensionless media right in your browser."
weight: 6
badge: "Video & Subtitles"
---

Browsers normally refuse to play `.mkv`/`.avi` containers and reject `.srt` subtitle files. `silo` solves both in the browser **and** gives desktop/mobile players (`VLC`, `mpv`, `IINA`) rich dynamic playlists.

## Start `silo` With Browser Remuxing

```bash
silo \
  -base "$HOME/Videos" \
  -host 0.0.0.0:8000 \
  -readonly=true \
  -remux=true
```

## 1. Open Nested Folder Trees in VLC (`/list/xspf/`)

`silo` generates VLC's native **XSPF** playlist format with `<vlc:node>` folders and **automatic remote subtitle pairing**:

```bash
# Open your entire video library in VLC with collapsible folders & subtitles:
vlc "http://127.0.0.1:8000/list/xspf/?type=video"

# Or open a single show folder in episode order:
vlc "http://127.0.0.1:8000/list/xspf/?dirs=Shows&dirs=Season1&orderby=name"
```

Prefer **`mpv`**, **`IINA`**, or **foobar2000**? Use the `#EXTM3U` endpoint (`/list/m3u/`):

```bash
mpv "http://127.0.0.1:8000/list/m3u/?dirs=Shows&orderby=name"
```

## 2. Automatic `.srt` → `WebVTT` Subtitles in Browser

Drop `Movie.srt` next to `Movie.mp4` (or `Movie.webm`). On the next sync cycle, `silo` pairs them automatically (`CC` badge in `/modern/`) and converts `.srt` timestamps to `WEBVTT` on the fly at `/vtt/<key>` so Chrome, Safari, and Firefox render crisp closed captions.

## 3. Play `.mkv` & `.avi` Directly in Chrome / Safari (`-remux=true`)

Most "unplayable" `.mkv` files already contain browser-friendly H.264 video wrapped in a Matroska container. With `-remux=true` (and `ffmpeg` installed), clicking the **Remux MP4** tab inside `/modern/` streams `/remux/<key>` — repackaging the container into fragmented MP4 on the fly (`-c:v copy -c:a aac`) at near-zero CPU cost without touching your original file.

## 4. Play Extensionless or Misnamed Blobs (`?as=`)

Have raw camera captures, cache dumps, or extensionless files (`capture_001`)? Add `?as=video` (or `audio`, `image`, `text`, `pdf`, `vtt`, `audio/flac`) — or click the **Viewer Mode** tabs (`Video`, `Image`, `Audio`, `Text`) inside `/modern/`:

```bash
curl -I "http://127.0.0.1:8000/content/%2Fraw%2Fcapture_001?as=video"
```
