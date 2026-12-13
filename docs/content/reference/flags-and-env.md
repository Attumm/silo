---
title: "All CLI Flags & Environment Variables"
linkTitle: "CLI Flags & Env Vars"
description: "Complete cheat-sheet of every silo flag and matching environment variable, grouped by use case."
weight: 1
badge: "Reference"
---

Every setting can be passed via **environment variable** or **CLI flag** (CLI flags override environment variables):

```bash
# Equivalent environment variable + CLI override example:
readonly=true sync=120 silo -base "$HOME/Downloads" -host 0.0.0.0:8000 -dlna=true
```

## Core Server & Sync

| CLI Flag | Env Var | Default | When to Use It |
| :--- | :--- | :--- | :--- |
| `-base` | `base` | `/files` | Folder on disk to index and serve (`-backend=local`) |
| `-host` | `host` | `0.0.0.0:8000` | Bind address (`127.0.0.1:8000` for local-only, `0.0.0.0:8000` for Wi-Fi/LAN) |
| `-sync` | `sync` | `600` | Seconds between background storage scans (`Cache` handles all requests in between with zero disk syscalls) |
| `-external-url` | `external-url` | `not-set` | Explicit LAN/public URL (e.g. `http://192.168.1.50:8000`) placed in DLNA announcements & playlists |
| `-cors` | `cors` | `not-set` | Allowed origin for `Access-Control-Allow-Origin` when embedding `silo` APIs on another domain |
| `-desktop` | — | `false` | Launch the visual **Silo Desktop** GUI wrapper (choose folder & toggle capabilities without CLI flags) |
| `-version` | — | `false` | Print `silo vX.Y.Z (<os>/<arch>)` and exit |

## Safety, Sharing & HTTPS

| CLI Flag | Env Var | Default | When to Use It |
| :--- | :--- | :--- | :--- |
| `-readonly` | `readonly` | `false` | Set `true` to block all `/upload/` and `DELETE` calls |
| `-inbox` | `inbox` | `false` | Set `true` to open a create-only `/inbox/?user=<name>` drop-box (works even with `-readonly=true`) |
| `-apikey` | `apikey` | `not-set` | Require a secret key for uploads/deletes, Subsonic login, and S3 SigV4 writes |
| `-tls-cert` | `tls-cert` | `not-set` | Path to TLS certificate PEM (`fullchain.pem`) for built-in HTTPS |
| `-tls-key` | `tls-key` | `not-set` | Path to TLS private key PEM (`privkey.pem`) for built-in HTTPS |

## Native App Protocols & Media Helpers (Opt-In)

All optional protocol surfaces default to `false` so you only expose what you use:

| CLI Flag | Env Var | Default | What It Enables |
| :--- | :--- | :--- | :--- |
| `-dlna` | `dlna` | `false` | Smart TV & UPnP MediaServer (`/dlna/`) + LAN SSDP discovery (`239.255.255.250:1900`) |
| `-dlna-name` | `dlna-name` | `Silo (<host>)` | Custom server name shown on Smart TVs |
| `-subsonic` | `subsonic` | `false` | OpenSubsonic `/rest/*` music API (*Symfonium, Supersonic, Feishin, Amperfy*) |
| `-webdav` | `webdav` | `false` | Read-only `/webdav/` network drive (*macOS Finder `⌘K`, Windows Explorer, Infuse, Kodi*) |
| `-s3-api` | `s3-api` | `false` | Outbound `/s3/` S3-compatible server (*`aws s3`, `rclone`, `silo`-to-`silo` edge cache*) |
| `-remux` | `remux` | `false` | On-the-fly `/remux/<key>` fragmented MP4 container remuxing for `.mkv`/`.avi` via `ffmpeg` |
| `-probe` | `probe` | `false` | Automatically extract ID3/FLAC/video durations, codecs & cover art via `ffprobe`/`ffmpeg` during sync |
| `-enrich` | `enrich` | `false` | One-shot CLI mode: generate `.meta.json` + `.cover.jpg` sidecars in `-base` and exit |

## S3 Backend & Local SSD Cache

| CLI Flag | Env Var | Default | When to Use It |
| :--- | :--- | :--- | :--- |
| `-backend` | `backend` | `local` | Switch from `local` disk to upstream `s3` object storage |
| `-s3-endpoint` | `s3-endpoint` | `not-set` | S3 URL (`https://s3.amazonaws.com`, R2, MinIO, SeaweedFS, or `http://peer:8000/s3`) |
| `-s3-bucket` | `s3-bucket` | `""` | Bucket name to index |
| `-s3-region` | `s3-region` | `us-east-1` | AWS SigV4 region |
| `-s3-access-key` | `s3-access-key` | `not-set` | S3 Access Key ID (leave unset for public buckets) |
| `-s3-secret-key` | `s3-secret-key` | `not-set` | S3 Secret Access Key |
| `-s3-prefix` | `s3-prefix` | `""` | Restrict indexing to a key prefix inside the bucket |
| `-s3-cache-dir` | `s3-cache-dir` | `not-set` | Local SSD folder to cache hot S3 files on first read |
| `-s3-cache-max-mb` | `s3-cache-max-mb` | `256` | Max file size (MB) saved in `-s3-cache-dir` (larger files stream via HTTP Range) |
