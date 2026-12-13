---
title: "Personal Music Streaming Server (OpenSubsonic)"
linkTitle: "Personal Music Server"
description: "Stream your MP3, FLAC, and M4A collection with embedded album art to Symfonium, Supersonic, Feishin, and Amperfy."
weight: 2
badge: "Music Apps"
---

Point `silo` at your `~/Music` folder and connect any modern desktop or mobile **Subsonic / OpenSubsonic** music player — complete with track/disc ordering, durations, bitrates, genre browsing, instant search, and embedded album art.

## Recommended Command

```bash
# Optional one-time pass to extract ID3/FLAC tags & embedded cover art sidecars:
silo -base "$HOME/Music" -enrich=true

# Start the music server:
silo \
  -base "$HOME/Music" \
  -host 0.0.0.0:8000 \
  -readonly=true \
  -subsonic=true \
  -probe=true
```

## Best Music Apps to Connect

Enter `http://<your-server-ip>:8000` as the **Server URL**:

- **macOS / Linux / Windows Desktop**: **Supersonic** or **Feishin**
- **Android (+ Android Auto / Chromecast)**: **Symfonium**, **Tempo**, **Ultrasonic**, or **DSub**
- **iPhone / iPad (+ CarPlay)**: **Amperfy**, **play:Sub**, or **Substreamer**

## Open LAN vs Password-Protected Mode

- **Home LAN (no `-apikey`)**: Enter **any** username and password in the app's login screen — `silo` accepts it immediately.
- **Private / Internet-Facing (`-apikey`)**: Set `-apikey="my-strong-secret"`. Your music app can log in using that secret as the password (supports Subsonic salted MD5 `t`+`s` tokens, hex `enc:`, OpenSubsonic `apiKey`, and `Bearer` headers):

```bash
silo \
  -base "$HOME/Music" \
  -host 0.0.0.0:8443 \
  -readonly=true \
  -subsonic=true \
  -probe=true \
  -apikey="my-strong-secret" \
  -tls-cert=/etc/ssl/silo/fullchain.pem \
  -tls-key=/etc/ssl/silo/privkey.pem
```

## How Tags & Album Art Work Without a Database

1. **With `-enrich=true` or `-probe=true`** *(when `ffprobe`/`ffmpeg` are installed)*: `silo` reads real ID3v2/FLAC/Vorbis/M4A tags (`Artist`, `Album`, `Title`, `Track`, `Disc`, `Year`, `Genre`, `Duration`, `Bitrate`) and extracts embedded cover art once into hidden `.meta.json` and `.cover.jpg` sidecar files.
2. **Without `ffmpeg`**: `silo` still works out of the box — inferring Artist/Album from your folder structure (`Artist/Album/01 - Track.mp3`), parsing `01 - ` / `1-02 ` disc-track prefixes for proper album track order, and serving `cover.jpg` / `folder.jpg` / `front.jpg` images placed in album folders.
