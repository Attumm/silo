# 60-Second Quickstart

## Serve Any Local Folder Across Every Protocol

Point `silo` at any folder (for example `~/Downloads`) in read-only mode with all native app protocols enabled:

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

Once started, open or connect immediately:

- **Modern Web UI**: `http://127.0.0.1:8000/modern/` (UI chooser at `http://127.0.0.1:8000/`)
- **macOS Finder (WebDAV)**: Press `⌘K` → `http://127.0.0.1:8000/webdav/` → Connect as **Guest**
- **Smart TVs & VLC UPnP**: Auto-discovered on LAN as `Silo (<hostname>)`
- **Music Apps (Supersonic / Feishin / Symfonium)**: Server `http://127.0.0.1:8000`
- **Podcast Apps**: Subscribe to `http://127.0.0.1:8000/list/rss/?type=audio`
- **E-Readers (KOReader / Panels)**: Add OPDS catalog `http://127.0.0.1:8000/list/opds/`
- **VLC / mpv Playlists**: Open `http://127.0.0.1:8000/list/xspf/?type=video`

## Serve an S3 Bucket With Layer-1 RAM + Layer-2 Disk Caching

`silo` can index any AWS S3, SeaweedFS, Garage, or MinIO bucket into its zero-syscall RAM `Snapshot` while caching hot objects on local disk:

```bash
silo \
  -backend s3 \
  -s3-endpoint https://s3.amazonaws.com \
  -s3-bucket my-media-archive \
  -s3-region us-east-1 \
  -s3-access-key "$AWS_ACCESS_KEY_ID" \
  -s3-secret-key "$AWS_SECRET_ACCESS_KEY" \
  -s3-cache-dir /var/cache/silo \
  -s3-cache-max-mb 512 \
  -readonly=true \
  -subsonic=true \
  -webdav=true
```

## Optional Media Tag & Cover Art Enrichment (`ffprobe` / `ffmpeg`)

To extract exact audio/video durations, ID3/FLAC/Vorbis track numbers, bitrates, video dimensions, DLNA profiles, and embedded cover art into `<file>.meta.json` and `<file>.cover.jpg` sidecars:

```bash
# Run once and exit:
silo -base "$HOME/Music" -enrich=true

# Or probe new/changed files automatically during background syncs:
silo -base "$HOME/Music" -probe=true -subsonic=true -dlna=true
```
