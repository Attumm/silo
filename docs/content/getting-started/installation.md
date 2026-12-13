---
title: "Install silo"
linkTitle: "1. Install silo"
description: "Install the single static binary on macOS, Linux, Raspberry Pi, Windows, or Docker in seconds."
weight: 1
badge: "Start Here"
---

`silo` ships in two zero-dependency editions built from the exact same ~3.8 MB Go codebase:

1. **Silo Desktop App (No Terminal)** — Double-click `Silo.app` (macOS), `Silo-Desktop.exe` (Windows, no console window), or `silo-desktop` (Linux) to pick any folder and flip capabilities on/off visually.
2. **Silo CLI Binary** — Single static executable for servers, NAS boxes, Raspberry Pi, scripts, and Docker.

## Desktop App (macOS, Windows & Linux — No Terminal)

Download the prepackaged Desktop App archive for your OS from **[GitHub Releases](https://github.com/Attumm/silo/releases)** (or use the auto-detected 1-click button on the [Silo Home Page](https://attumm.github.io/silo/)):

- **macOS**: `Silo-Desktop_<version>_darwin_arm64.zip` (Apple Silicon) · `Silo-Desktop_<version>_darwin_amd64.zip` (Intel) — unzip and open **`Silo.app`**. *(On first launch of an unsigned open-source app on macOS, Right-Click → **Open**.)*
- **Windows**: `Silo-Desktop_<version>_windows_amd64.zip` · `Silo-Desktop_<version>_windows_arm64.zip` — unzip and double-click **`Silo-Desktop.exe`** (opens in a native desktop app window with zero CMD console).
- **Linux**: `Silo-Desktop_<version>_linux_amd64.tar.gz` · `Silo-Desktop_<version>_linux_arm64.tar.gz` — run `./install-desktop.sh` once to add **Silo Desktop** to your application launcher, or run `./silo-desktop`.

> **Tip:** Already installed the `silo` CLI binary? Run `silo -desktop` at any time to open the exact same visual Desktop Wrapper control panel.

## macOS & Linux (One-Line Installer)

Detects your OS and CPU (`arm64` Apple Silicon / Raspberry Pi, `amd64`, or `armv7`), downloads the latest GitHub Release, and verifies its `SHA-256` checksum before installing:

```bash
curl -fsSL https://raw.githubusercontent.com/Attumm/silo/master/scripts/install.sh | sh
```

To install into `~/.local/bin` without `sudo`, or pin a version:

```bash
SILO_VERSION=v1.0.0 INSTALL_DIR="$HOME/.local/bin" \
  sh -c "$(curl -fsSL https://raw.githubusercontent.com/Attumm/silo/master/scripts/install.sh)"
```

## Windows, macOS & Linux Direct Downloads

Download prebuilt `.tar.gz` and `.zip` archives (plus `SHA256SUMS`) directly from **[GitHub Releases](https://github.com/Attumm/silo/releases)**:

- **macOS**: `silo_<version>_darwin_arm64.tar.gz` (M1–M4) · `silo_<version>_darwin_amd64.tar.gz` (Intel)
- **Linux / NAS / Pi**: `silo_<version>_linux_amd64.tar.gz` · `silo_<version>_linux_arm64.tar.gz` · `silo_<version>_linux_armv7.tar.gz`
- **Windows**: `silo_<version>_windows_amd64.zip` · `silo_<version>_windows_arm64.zip`

## Package Managers

```bash
# Go 1.24+ toolchain
CGO_ENABLED=0 go install github.com/Attumm/silo@latest

# Homebrew (macOS & Linux)
brew install attumm/tap/silo
```

```powershell
# Scoop (Windows PowerShell)
scoop bucket add attumm https://github.com/Attumm/scoop-bucket
scoop install silo
```

## Docker (`ghcr.io/attumm/silo`)

Two multi-arch (`linux/amd64`, `linux/arm64`) images are published on every release:

- **`ghcr.io/attumm/silo:latest`** (~18 MB): Ultra-minimal static server.
- **`ghcr.io/attumm/silo:ffmpeg`**: Includes `ffmpeg` and `ffprobe` ready for `-remux=true` (browser `.mkv` playback) and `-probe=true` (ID3/video tag & cover art extraction).

```bash
docker run -d --name silo \
  -p 8000:8000 \
  -v "$HOME/Downloads:/files:ro" \
  ghcr.io/attumm/silo:latest \
  -base=/files -readonly=true -webdav=true -subsonic=true
```
