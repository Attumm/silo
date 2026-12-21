---
title: "60-Second Quickstart"
linkTitle: "2. 60-Second Quickstart"
description: "Serve your ~/Downloads folder across Web UI, Finder, VLC, Smart TVs, and mobile apps right now."
weight: 2
badge: "Start Here"
---

## 1. Point `silo` at Any Folder

Run this command to serve your `~/Downloads` folder in safe **read-only** mode with Smart TV (DLNA), Music (OpenSubsonic), Finder Drive (WebDAV), S3, and browser `.mkv` remuxing all turned on:

```bash
silo \
  -base "$HOME/Downloads" \
  -host 0.0.0.0:8000 \
  -readonly=true \
  -dlna=true \
  -subsonic=true \
  -webdav=true \
  -s3-api=true \
  -remux=true
```

> **Tip:** `-readonly=true` guarantees nothing in `~/Downloads` can be deleted or overwritten over HTTP while you test. Drop `-readonly=true` whenever you want browser/API uploads and deletes enabled.

## 2. Try It Immediately

### On the Same Computer (`127.0.0.1:8000`)

- **Browser Media Workspace (`/modern/`)**: Open `http://127.0.0.1:8000/modern/` for grid/table browsing, ShadowMeta tags, WebVTT subtitles, and feed links
- **Responsive Phone, Tablet & Desktop Web UI (`/`)**: Open `http://127.0.0.1:8000/` (also opened when scanning the Desktop App's Wi-Fi QR code)
- **Mount in macOS Finder**: Press `⌘K` (*Go → Connect to Server*) → enter `http://127.0.0.1:8000/webdav/` → click **Guest**
- **Stream All Videos in VLC**: Open VLC → *File → Open Network* (`⌘N`) → `http://127.0.0.1:8000/list/xspf/?type=video`

### From Your Phone, Tablet, or Smart TV on Wi-Fi

Find your computer's local Wi-Fi IP (e.g. `192.168.1.50` — run `ipconfig getifaddr en0` on macOS or `hostname -I` on Linux):

- **Smart TVs**: Open your TV's built-in **Media Player** app — **`Silo (<hostname>)`** appears automatically on the network.
- **Music Apps** (*Symfonium, Amperfy, Supersonic*): Enter Server URL `http://192.168.1.50:8000` (any username & password works when `-apikey` is not set).
- **Podcast Apps** (*Apple Podcasts, AntennaPod, Pocket Casts*): Add feed by URL `http://192.168.1.50:8000/list/rss/?type=audio`.
- **E-Book / Comic Readers** (*KOReader, Panels, Chunky*): Add OPDS catalog `http://192.168.1.50:8000/list/opds/`.
