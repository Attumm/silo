# Shadow Metadata & `ffprobe` Media Enricher

`silo` requires **zero database** (no SQLite, no PostgreSQL). Optional rich metadata lives alongside files as human-readable JSON sidecars (`<filename>.meta.json`) and cover sidecars (`<filename>.cover.jpg`).

## Sidecar Schema (`<filename>.meta.json`)

Both `LocalStorage` and `S3Storage` automatically ingest `<filename>.meta.json` during `syncOnce` (memoized by S3 `ETag` so unchanged sidecars are never re-downloaded) while hiding sidecars from public listings:

```json
{
  "Title": "Veridis Quo",
  "Artist": "Daft Punk",
  "Album": "Discovery",
  "Genre": "Electronic",
  "Track": 11,
  "Disc": 1,
  "Year": 2001,
  "DurationSec": 345.2,
  "BitrateKbps": 320,
  "Width": 0,
  "Height": 0,
  "AudioCodec": "mp3",
  "DLNAProfile": "MP3",
  "CoverArt": "/Music/DaftPunk/Discovery/11 - Veridis Quo.mp3.cover.jpg",
  "Tags": ["electronic", "french-house"],
  "SHA256": "..."
}
```

## Automatic Enrichment (`-enrich` & `-probe`)

When `ffprobe` and `ffmpeg` are installed on `PATH`:

- **One-shot CLI mode (`-enrich=true`)**: Walks `-base`, probes un-indexed or modified audio/video files (`SourceSize` + `SourceMtime` memoization), extracts embedded ID3/FLAC/MP4 cover art into `<file>.cover.jpg`, computes exact `DLNA.ORG_PN` profiles (`AVC_MP4_MP_HD_720p_AAC`, `AVC_MP4_MP_HD_1080i_AAC`, `MATROSKA`, `MP3`, `JPEG_LRG`), writes `.meta.json` atomically, and exits.
- **Continuous background mode (`-probe=true`)**: Runs incremental enrichment automatically at the start of each local `syncOnce` cycle before publishing a new `Snapshot`.
