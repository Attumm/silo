# Configuration Reference

Every option can be set via **environment variable** and overridden by **command-line flag**.

## Core Server & Sync Settings

| CLI Flag | Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `-version` | — | `false` | Print `silo vX.Y.Z (<os>/<arch>)` and exit |
| `-base` | `base` | `/files` | Local root directory when `-backend=local` |
| `-host` | `host` | `0.0.0.0:8000` | Listen address (`ip:port`) |
| `-sync` | `sync` | `600` | Pause in seconds between background storage sync walks |
| `-readonly` | `readonly` | `false` | Forbid HTTP uploads and deletes (`403 Forbidden`) |
| `-inbox` | `inbox` | `false` | Enable write-only `/inbox/<subpath>` dropbox even when `-readonly=true` |
| `-apikey` | `apikey` | `not-set` | Secret required via `X-API-Key`, `Authorization: Bearer`, Subsonic auth, or S3 SigV4 |
| `-cors` | `cors` | `not-set` | Value emitted in `Access-Control-Allow-Origin` |
| `-tls-cert` | `tls-cert` | `not-set` | Path to TLS certificate PEM file |
| `-tls-key` | `tls-key` | `not-set` | Path to TLS private key PEM file |
| `-external-url` | `external-url` | `not-set` | Public base URL (e.g. `http://192.168.1.50:8000`) advertised in DLNA SSDP, DIDL-Lite, and feeds |

## Opt-In Protocol Surfaces

All extra protocol surfaces default to `false` to keep the default attack surface minimal:

| CLI Flag | Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `-dlna` | `dlna` | `false` | Enable `/dlna/` UPnP MediaServer & SSDP LAN multicast (`239.255.255.250:1900`) |
| `-dlna-name` | `dlna-name` | `Silo (<host>)` | Friendly name shown on Smart TVs and UPnP players |
| `-subsonic` | `subsonic` | `false` | Enable OpenSubsonic `/rest/*` music API (1.16.1 + OpenSubsonic extensions) |
| `-webdav` | `webdav` | `false` | Enable read-only `/webdav/` RFC 4918 virtual mount |
| `-s3-api` | `s3-api` | `false` | Enable outbound `/s3/` S3-compatible server endpoint |
| `-remux` | `remux` | `false` | Enable on-the-fly `ffmpeg` container remuxing at `/remux/<encoded-key>` |
| `-probe` | `probe` | `false` | Extract `.meta.json` & `.cover.jpg` sidecars with `ffprobe`/`ffmpeg` during local sync |
| `-enrich` | `enrich` | `false` | Run one-shot sidecar media enrichment on `-base` and exit |

## S3 Storage Backend & Read-Through Disk Cache

| CLI Flag | Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `-backend` | `backend` | `local` | Active storage backend: `local` or `s3` |
| `-s3-endpoint` | `s3-endpoint` | `not-set` | Upstream S3 endpoint URL (e.g. `https://s3.amazonaws.com` or `http://peer:8000/s3`) |
| `-s3-bucket` | `s3-bucket` | `""` | Upstream S3 bucket name |
| `-s3-region` | `s3-region` | `us-east-1` | AWS SigV4 signing region |
| `-s3-access-key` | `s3-access-key` | `not-set` | S3 access key ID (omit for public/unsigned endpoints) |
| `-s3-secret-key` | `s3-secret-key` | `not-set` | S3 secret access key |
| `-s3-prefix` | `s3-prefix` | `""` | Optional key prefix inside the bucket |
| `-s3-cache-dir` | `s3-cache-dir` | `not-set` | Local directory for Layer-2 read-through caching of S3 objects |
| `-s3-cache-max-mb` | `s3-cache-max-mb` | `256` | Maximum object size (MB) stored in `-s3-cache-dir` (larger objects stream via HTTP Range) |
