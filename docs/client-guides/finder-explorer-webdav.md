# macOS Finder, Windows Explorer & Mounts (WebDAV)

Enable the read-only RFC 4918 WebDAV virtual filesystem at `/webdav/`:

```bash
silo -base "$HOME/Downloads" -host 0.0.0.0:8000 -webdav=true -readonly=true
```

## Connecting Clients

- **macOS Finder**: Press `⌘K` (*Go → Connect to Server*), enter `http://127.0.0.1:8000/webdav/`, and select **Guest**.
- **Windows File Explorer**: *Map Network Drive* → `http://<host>:8000/webdav/`.
- **Cyberduck / Transmit / Mountain Duck / Owlfiles / Kodi / Infuse**: Add a WebDAV connection pointing to `/webdav/`.
- **`rclone`**:
  ```bash
  rclone ls :webdav,url=http://127.0.0.1:8000/webdav/:
  ```

All `OPTIONS`, `PROPFIND` (`allprop`, `propname`, selected properties with `200`/`404` multi-propstat), and `HEAD` metadata calls execute in `O(1)` from `Snapshot` with zero host filesystem syscalls.
