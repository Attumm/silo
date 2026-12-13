---
title: "S3 Local SSD Gateway, Edge Caching & CLI Backups"
linkTitle: "S3 Gateway & Edge Cache"
description: "Browse S3/R2/MinIO buckets at RAM speed with local SSD read-through caching, chain silo nodes, or mirror with rclone and wget."
weight: 8
badge: "S3 & Backups"
---

`silo` speaks S3 **both ways** in pure Go stdlib: it can **mount an upstream S3 bucket** (`-backend=s3`) with local RAM + SSD caching, and it can **expose any local folder as an S3 endpoint** (`-s3-api=true`).

## 1. Fast Local Gateway in Front of AWS S3 / Cloudflare R2 / MinIO

Mount a remote object bucket once so Finder (`-webdav`), Smart TVs (`-dlna`), VLC, and music apps (`-subsonic`) browse it with **zero repeated S3 `LIST` API calls** and cache hot files on your local SSD:

```bash
silo \
  -backend s3 \
  -s3-endpoint https://s3.us-east-1.amazonaws.com \
  -s3-bucket my-media-archive \
  -s3-region us-east-1 \
  -s3-access-key "$AWS_ACCESS_KEY_ID" \
  -s3-secret-key "$AWS_SECRET_ACCESS_KEY" \
  -s3-cache-dir /var/cache/silo \
  -s3-cache-max-mb 512 \
  -readonly=true \
  -webdav=true \
  -subsonic=true \
  -dlna=true
```

- **Files ≤ `512 MB`** (`-s3-cache-max-mb`): Downloaded once on first play into `/var/cache/silo` and served from local SSD thereafter.
- **Huge `4K` movies > `512 MB`**: Stream and seek instantly over upstream HTTP byte-ranges without waiting for a full download.
- **Upstream outage resilience**: If S3 temporarily returns `500`/`503` during a background sync, `silo` preserves its existing in-memory catalog instead of wiping listings.

## 2. Tiered `silo`-to-`silo` LAN Edge Cache

Have a large NAS in another location or over Tailscale/WireGuard? Run `silo -s3-api=true` on the NAS, and run a second local `silo` pointing `-backend=s3` at it with a local NVMe cache:

```bash
# 1. Origin NAS (exposes /s3):
silo -base /mnt/nas/library -host 0.0.0.0:8000 -readonly=true -s3-api=true

# 2. Local Living-Room Edge Cache (caches hot files on NVMe & broadcasts DLNA locally):
silo \
  -backend s3 \
  -s3-endpoint http://nas.tailnet:8000/s3 \
  -s3-bucket silo \
  -s3-cache-dir /nvme/silo-cache \
  -host 0.0.0.0:8001 \
  -dlna=true \
  -webdav=true
```

## 3. Mirror or Back Up With `rclone`, `aws` CLI, or `wget`

```bash
# Crawl or mirror any folder with zero config over Autoindex HTML (/items):
wget -r -np "http://127.0.0.1:8000/items?dirs=Docs"
rclone lsf --http-url "http://127.0.0.1:8000/items" :http:

# Or use standard AWS S3 CLI / rclone S3 when -s3-api=true is enabled:
aws --no-sign-request --endpoint-url http://127.0.0.1:8000/s3 s3 ls s3://silo/ --recursive
```
