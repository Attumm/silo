---
title: "Safe Family / Team Drop-Box Over a Read-Only Archive"
linkTitle: "Read-Only + Safe Drop-Box"
description: "Keep your archive 100% immutable while opening a write-only /inbox/ dropbox for receiving photos and files."
weight: 7
badge: "Sharing & Uploads"
---

Want friends, family, or automated scripts to send you files **without** giving anyone permission to overwrite or delete your existing library? Combine `-readonly=true` with `-inbox=true`.

## 1. Read-Only Archive + Write-Only `/inbox/` Drop-Box

```bash
silo \
  -base "$HOME/Archive" \
  -host 0.0.0.0:8000 \
  -readonly=true \
  -inbox=true
```

### What Happens in This Mode

- **Existing files cannot be modified or deleted**: `POST /upload/` and `DELETE` return `403 Forbidden`.
- **Isolated create-only drop-box**: Anyone using the **Upload → Inbox** tab in `/modern/` (or `curl`) can drop new files into `/inbox/<name>/`.
- **Overwrite-proof even inside `/inbox/`**: Uploading a filename that already exists in `/inbox/alice/` returns `409 Conflict` instead of overwriting it.

```bash
# Drop vacation.zip into /inbox/alice/ from terminal:
curl -X POST "http://127.0.0.1:8000/inbox/?user=alice" \
  -F "uploadfile=@./vacation.zip"
```

## 2. Full Read/Write Server Protected by `-apikey` & HTTPS

If you want full uploads (`/upload/`) and deletes enabled only for yourself with an API key over native HTTPS:

```bash
silo \
  -base /srv/files \
  -host 0.0.0.0:8443 \
  -apikey "my-secret-token" \
  -tls-cert /etc/ssl/silo/fullchain.pem \
  -tls-key /etc/ssl/silo/privkey.pem
```

```bash
# Upload into docs/2026/ with X-API-Key (or enter the key inside /modern/ UI):
curl -X POST "https://files.example.com:8443/upload/" \
  -H "X-API-Key: my-secret-token" \
  -F "uploadfile=@./report.pdf" \
  -F "dirs[]=docs" \
  -F "dirs[]=2026"
```
