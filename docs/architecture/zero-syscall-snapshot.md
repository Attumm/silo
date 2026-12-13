# Zero-Syscall `Snapshot` Cache Architecture

The centerpiece of `silo` is its **immutable, lock-free in-memory `Cache` (`atomic.Pointer[Snapshot]`)**, which completely decouples inbound HTTP and protocol traffic from host OS filesystem syscalls and upstream object storage calls.

## Why Decoupling Web Traffic From Syscalls Matters

In containerized deployments (Docker, Kubernetes, Podman) and networked storage mounts:

1. **Kernel & Container Syscall Overhead**: Every `openat`, `getdents64`, or `newfstatat` crosses user-to-kernel boundaries (amplified by KPTI/Spectre mitigations), passes through `seccomp-bpf` and LSM filters, traverses OverlayFS union layers or `virtiofs`/FUSE/CSI volume bridges, and contends on kernel VFS `dcache`/`inode` locks.
2. **Thread Blocking Under Cold/Slow I/O**: On HDD arrays, USB drives, NFS/SMB mounts, or S3 (`50–300 ms` per `ListObjectsV2` page), coupling metadata endpoints to storage I/O blocks OS threads and exposes the host to trivial crawl/404 exhaustion.
3. **`O(1)` Backend Load Bounded by Config (`-sync`)**: In `silo`, **only** the background `syncFiles` loop (`-sync`, default `600` seconds) walks storage metadata, and `Cycle` only advances when entries actually change. Whether `silo` receives 10 requests/hour or **10,000,000+ requests/hour**, host metadata syscalls triggered by API traffic remain **zero**.

## Lock-Free `Snapshot` Indexes

Each published `Snapshot` precomputes read-only indexes once per changed `Cycle`:

- `Items`: `O(1)` map lookup by virtual key (`"/Movies/SciFi/Solaris.mp4"`).
- `children`: `O(1)` pre-sorted direct children slice per directory (powering WebDAV `PROPFIND`, DLNA `BrowseDirectChildren`, and Subsonic `getMusicDirectory`).
- `subtitles`: `O(1)` paired `.vtt` / `.srt` / `.ass` lookup per media item.
- `CoverFile`: Sidecar `.cover.jpg` metadata attached at walk time so cover art resolves in `O(1)` RAM with zero `os.Stat` syscalls while keeping sidecars hidden from public file listings.
- `Music()`: Lazily initialized once per `Snapshot` (`sync.Once`), pre-indexing Subsonic artists, albums, sorted tracks, and genres.
- **Zero-Syscall `HEAD`**: `HEAD /content/*`, `HEAD /webdav/*`, and `HEAD /s3/*` (`HeadObject`) serve `Content-Length`, `Last-Modified`, `ETag`, conditional `304`, and DLNA headers directly from `Snapshot` without opening a file descriptor.

## Security by Opaque Key Allowlist

HTTP handlers never join untrusted URL paths onto filesystem paths to probe the OS. Every item route (`/detail/<key>`, `/content/<key>`, `/delete/<key>`, `/vtt/<key>`, `/remux/<key>`) decodes the key once and looks it up in `Snapshot.Items`. Unknown or traversal keys (`../../etc/passwd`) fail in nanoseconds in Go RAM.
