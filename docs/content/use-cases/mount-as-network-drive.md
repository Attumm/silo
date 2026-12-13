---
title: "Mount Any Folder or S3 Bucket as a Network Drive (WebDAV)"
linkTitle: "Finder & Explorer Drive"
description: "Mount silo in macOS Finder (Cmd+K), Windows Explorer, iOS Files, Cyberduck, Infuse, or Kodi with instant zero-disk folder browsing."
weight: 5
badge: "Finder & Explorer"
---

Enabling `-webdav=true` exposes your archive at `/webdav/` as a **read-only virtual network drive**. Because directory listings (`PROPFIND`) come straight out of `silo`'s in-memory cache, browsing deep folders — even over an S3 bucket — feels instant.

## Start `silo` With WebDAV

```bash
silo \
  -base "$HOME/Downloads" \
  -host 0.0.0.0:8000 \
  -readonly=true \
  -webdav=true
```

## How to Mount on Each Platform

### macOS Finder (Built-In)
1. In Finder, press **`⌘K`** (*Go → Connect to Server…*).
2. Enter:
   ```text
   http://127.0.0.1:8000/webdav/
   ```
3. Choose **Guest** and click **Connect** — your archive mounts as a Finder volume on your desktop.

### Windows File Explorer
1. Open **This PC** → **Map network drive**.
2. Paste `http://<server-ip>:8000/webdav/` as the folder address.

### Mobile & Media Center Apps
- **Infuse** (Apple TV / iOS / macOS) & **Kodi**: Add a **WebDAV** share pointing to `<server-ip>:8000` with path `/webdav/`.
- **Cyberduck / Mountain Duck / Transmit / Documents by Readdle / Owlfiles**: Connect via WebDAV HTTP (or HTTPS when `-tls-cert`/`-tls-key` are configured).
- **`rclone` CLI**:
  ```bash
  rclone ls --webdav-url "http://127.0.0.1:8000/webdav/" :webdav:
  ```
