# S3 Backend, Tiered Caching & Edge Peering

`silo` implements both an **inbound S3 storage client** (`S3Storage`, AWS Signature V4 in pure Go stdlib) and an **outbound S3-compatible server** (`/s3/`).

## Two-Tier S3 Read Architecture

1. **Layer 1 — Zero-Syscall RAM `Snapshot`**:
   - Background `syncOnce` walks `ListObjectsV2` (with pagination and RFC 3986 SigV4 URI escaping for spaces, `+`, `&`, Unicode) and materializes virtual directory nodes plus `.meta.json` and `.cover.jpg` sidecar pointers in memory.
   - If the upstream S3 endpoint returns an error (`500`/`503`/timeout) mid-walk, `WalkErrorChecker` aborts cache replacement and **preserves the last known-good `Snapshot`**.
2. **Layer 2 — Read-Through Local Disk Cache (`-s3-cache-dir`)**:
   - Objects up to `-s3-cache-max-mb` (default `256` MB) are cached locally keyed by `key + ETag + size`, serving subsequent byte-range requests at local NVMe speed.
   - Objects larger than `-s3-cache-max-mb` stream directly from upstream S3 using an on-demand HTTP `Range: bytes=<offset>-` `io.ReadSeekCloser` so `4K` videos support instant seeking without downloading multi-GB files first.

## `silo`-to-`silo` Edge Caching Over `/s3/`

Because `silo -s3-api=true` exposes any archive as an S3-compatible endpoint (`/s3/`), a second `silo` node on a remote LAN can mount the first `silo` via `-backend=s3 -s3-endpoint=https://origin.example.com/s3 -s3-bucket=silo -s3-cache-dir=/var/cache/silo` — instantly projecting the remote archive locally over DLNA, OpenSubsonic, WebDAV, OPDS, and RSS with local disk caching.
