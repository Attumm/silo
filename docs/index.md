# silo

**Zero-dependency Go storage and multi-protocol media server — backed by a lock-free, zero-syscall in-memory `Snapshot` cache.**

`silo` indexes a local directory or an upstream S3 bucket on a configurable background sync loop (`-sync`) into an immutable in-memory `Snapshot`, decoupling incoming HTTP and media-protocol traffic from host OS syscalls so a single static binary scales to millions of API calls per hour.

From that single in-memory index, `silo` exposes your files simultaneously across:

- **Bundled Zero-npm Web UIs** (`/modern/`, `/themeforest/`, `/codrops/`, `/classic/`, `/legacy/`)
- **JSON REST & Autoindex HTML** (`/list/`, `/list/group/`, `/detail/`, `/content/`, `/items`)
- **DLNA / UPnP Smart TV MediaServer** (`/dlna/`, SSDP `239.255.255.250:1900`, Samsung/LG/Sony headers)
- **OpenSubsonic Music API** (`/rest/*` — Symfonium, Supersonic, Feishin, Amperfy, play:Sub)
- **Read-Only WebDAV Virtual Mount** (`/webdav/` — macOS Finder `⌘K`, Windows Explorer, Kodi, Infuse)
- **S3-Compatible Endpoint** (`/s3/` — `rclone`, `aws s3`, `boto3`, `restic`, `silo`-to-`silo` edge caching)
- **Podcast RSS 2.0, OPDS 1.2 E-Book Catalog & VLC XSPF / M3U8 Playlists** (`/list/rss/`, `/list/opds/`, `/list/xspf/`, `/list/m3u/`)

```{toctree}
:maxdepth: 2
:caption: Getting Started

getting-started/installation
getting-started/quickstart
getting-started/configuration
```

```{toctree}
:maxdepth: 2
:caption: Core Architecture

architecture/zero-syscall-snapshot
architecture/shadow-metadata-enricher
architecture/s3-and-tiered-caching
```

```{toctree}
:maxdepth: 2
:caption: Native App & Device Guides

client-guides/smart-tvs-dlna
client-guides/music-opensubsonic
client-guides/finder-explorer-webdav
client-guides/ebooks-koreader-opds
client-guides/podcasts-rss
client-guides/vlc-mpv-playlists
```

```{toctree}
:maxdepth: 2
:caption: Reference & Engineering

api-reference/http-endpoints
development/quality-gate-benchmarks
development/contributing-releasing
```
