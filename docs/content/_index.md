---
title: "silo Use Cases & Guides"
---

## Which App Connects Where?

Because `silo` indexes your folder (or S3 bucket) once into memory on a background timer (`-sync`, default every 10 minutes), **all** of these protocols run off the same single process without touching your disk on browse or search:

| What You Want to Do | Best Apps to Use | Flag Needed | URL / Connection |
| :--- | :--- | :--- | :--- |
| **Browse, preview & share in browser** | Chrome, Safari, Firefox (desktop, phone & tablet) | *(always on)* | `http://<host>:8000/modern/` (responsive phone & tablet UI at `/`) |
| **Watch movies on a Smart TV** | LG webOS, Samsung Tizen, Sony/Google TV, VLC | `-dlna=true` | Auto-discovered on Wi-Fi/LAN (`Silo (...)`) |
| **Stream your music library** | Supersonic, Feishin, Symfonium, Amperfy | `-subsonic=true` | Server URL: `http://<host>:8000` |
| **Listen to audiobooks as a podcast** | Apple Podcasts, Pocket Casts, AntennaPod | *(always on)* | `http://<host>:8000/list/rss/?dirs=Audiobooks` |
| **Read e-books, PDFs & comics** | KOReader, Panels, Chunky, Thorium | *(always on)* | `http://<host>:8000/list/opds/` |
| **Mount as a local folder / drive** | macOS Finder (`⌘K`), Windows Explorer, Infuse | `-webdav=true` | `http://<host>:8000/webdav/` |
| **Play multi-folder queues + subtitles** | VLC, mpv, IINA | *(always on)* | `http://<host>:8000/list/xspf/` or `/list/m3u/` |
| **Play `.mkv` / `.avi` directly in browser** | Safari, Chrome, Edge | `-remux=true` | Click **Remux MP4** in `/modern/` (`/remux/<key>`) |
| **Collect files safely into a drop-box** | Browser UI or `curl` | `-inbox=true` | `/modern/` Upload → Inbox, or `POST /inbox/?user=name` |
| **Sync / backup with cloud tools** | `rclone`, `aws s3`, `wget` | `-s3-api=true` | `http://<host>:8000/s3` or `/items` |
