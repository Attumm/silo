---
title: "Stream Movies & Shows to Smart TVs (DLNA / UPnP)"
linkTitle: "Smart TVs & Home Theater"
description: "Auto-discover your movie folder on LG, Samsung, Sony, Roku, and Apple TV with external subtitles and instant seeking."
weight: 1
badge: "Living Room TV"
---

Turn any folder of `.mp4`, `.mkv`, `.webm`, `.mp3`, and `.jpg` files into a zero-config **DLNA / UPnP MediaServer** that appears automatically on Smart TVs and living-room players — with no Plex/Jellyfin account or database setup.

## Recommended Command

```bash
silo \
  -base "$HOME/Movies" \
  -host 0.0.0.0:8000 \
  -readonly=true \
  -dlna=true \
  -dlna-name="Living Room Movies" \
  -probe=true
```

### What Each Flag Does Here

- **`-dlna=true`**: Starts the UPnP MediaServer (`/dlna/device.xml`) and broadcasts SSDP discovery (`239.255.255.250:1900`) on your LAN.
- **`-dlna-name="Living Room Movies"`**: Sets the friendly server title shown on your TV screen.
- **`-probe=true`** *(optional, uses `ffprobe` if installed)*: Extracts exact video durations (`01:54:12`), resolutions (`1920x1080`), and `DLNA.ORG_PN` codec profiles once into tiny `.meta.json` sidecar files so picky older Sony, Samsung, and LG TVs display runtimes and enable timeline scrubbing.

## Compatible TVs & Living-Room Apps

- **LG webOS TVs**: Open the built-in *Media Player* input → select **Living Room Movies**.
- **Samsung Tizen TVs**: Automatically receives external `.srt` subtitles paired in the same folder via Samsung's `CaptionInfo.sec` / `CaptionInfoEx` headers.
- **Sony Bravia / Android TV / Google TV**: Works with built-in Media Player, **VLC for Android TV**, and **Kodi**.
- **Apple TV**: Connect **Infuse** or **VLC** via UPnP/DLNA (or WebDAV with `-webdav=true` for library poster indexing).

## Running in Docker vs Native macOS for Physical TVs

Smart TV discovery uses LAN UDP multicast (`239.255.255.250:1900`), which standard Docker `-p 8000:8000` bridge NAT drops:

- **On a Linux Server / NAS (Docker)**: Run with host networking (`--network host` or `docker-compose.dlna.yml`):
  ```bash
  docker run -d --name silo \
    --network host \
    -v /mnt/media:/files \
    ghcr.io/attumm/silo:ffmpeg \
    -base=/files -readonly=true -dlna=true -dlna-name="Home Cinema" -probe=true
  ```
- **On a Mac**: Because Docker Desktop on macOS runs inside a Linux VM isolated from Wi-Fi multicast, run the **native macOS `silo` binary** directly when streaming to a physical TV in your living room. If your machine has multiple network interfaces (VPNs/bridges), add `-external-url http://192.168.1.50:8000` so TVs always receive your Wi-Fi IP.
