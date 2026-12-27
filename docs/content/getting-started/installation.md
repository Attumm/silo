---
title: "Install silo"
linkTitle: "1. Install silo"
description: "Install the single static binary on macOS, Linux, Raspberry Pi, Windows, or Docker in seconds."
weight: 1
badge: "Start Here"
---

`silo` is available as a **native double-clickable Desktop App** (`~4–10 MB` `.dmg` / `.exe` / `.AppImage` / `.deb` — zero terminal required) or as a **single ~3.6 MB static CLI executable** for headless servers, NAS boxes, and Docker.

## Native Desktop App (macOS, Windows & Linux)

Open **[Silo Downloads](../../downloads/)** or **[GitHub Releases](https://github.com/Attumm/silo/releases)** (or click the auto-detected download button on the [Silo Home Page](../../)):

- **macOS (`WKWebView` + Menu-Bar Tray, macOS 11+)**:
  - **Homebrew Cask (recommended — installs `/Applications/Silo.app` ready to open with zero Gatekeeper prompt)**:
    ```bash
    brew tap attumm/tap && brew trust attumm/tap
    brew install --cask attumm/tap/silo
    ```
  - **One-line `Silo.app` installer (verifies `SHA-256` & `codesign`, quarantine-free)**:
    ```bash
    curl -fsSL https://attumm.github.io/silo/install.sh | sh -s -- --desktop
    ```
  - **Direct `.dmg` download**: Open `Silo-<version>-macOS-arm64.dmg` (Apple Silicon) or `Silo-<version>-macOS-amd64.dmg` (Intel) and drag **`Silo.app`** to **`Applications`**. Because builds are ad-hoc signed rather than Apple-notarized, macOS 15 Sequoia requires allowing first launch via **System Settings → Privacy & Security → Open Anyway** (or running `xattr -dr com.apple.quarantine /Applications/Silo.app`).
- **Windows (`WebView2` + System Tray)**: Double-click `Silo-<version>-Windows-x64.exe` or `Silo-<version>-Windows-arm64.exe` — opens in its own native desktop window and lives in the Windows System Tray when closed. Because builds are currently unsigned, Windows SmartScreen may show a one-time prompt: click **More info → Run anyway**.
- **Linux (`WebKit2GTK` + System Tray)**: Double-click `silo-desktop_<version>_amd64.deb` / `arm64.deb` in Software Center, or double-click the standalone `Silo-<version>-Linux-x86_64.AppImage` / `aarch64.AppImage`.

## macOS & Linux CLI (One-Line Installer)

Detects your OS and CPU (`arm64` Apple Silicon / Raspberry Pi, `amd64`, or `armv7`), downloads the latest GitHub Release, verifies its `SHA-256` checksum, and installs into `/opt/homebrew/bin`, `/usr/local/bin`, or `~/.local/bin`:

```bash
curl -fsSL https://attumm.github.io/silo/install.sh | sh
```

To install into `~/.local/bin` without `sudo`, or pin a version:

```bash
SILO_VERSION=v{{< version >}} INSTALL_DIR="$HOME/.local/bin" \
  sh -c "$(curl -fsSL https://attumm.github.io/silo/install.sh)"
```

## Windows, macOS & Linux Direct Downloads

Download prebuilt `.tar.gz` and `.zip` archives (plus `SHA256SUMS`) directly from **[GitHub Releases](https://github.com/Attumm/silo/releases)**:

- **macOS**: `silo_<version>_darwin_arm64.tar.gz` (M1–M4) · `silo_<version>_darwin_amd64.tar.gz` (Intel)
- **Linux / NAS / Pi**: `silo_<version>_linux_amd64.tar.gz` · `silo_<version>_linux_arm64.tar.gz` · `silo_<version>_linux_armv7.tar.gz`
- **Windows**: `silo_<version>_windows_amd64.zip` · `silo_<version>_windows_arm64.zip`

## Package Managers

- **Homebrew Tap**: [Attumm/homebrew-tap](https://github.com/Attumm/homebrew-tap) (`Casks/silo.rb` & `Formula/silo.rb`)
- **Windows Scoop Bucket**: [Attumm/scoop-bucket](https://github.com/Attumm/scoop-bucket) (`bucket/silo.json`)

```bash
# Go 1.24+ toolchain
CGO_ENABLED=0 go install github.com/Attumm/silo/cmd/silo@latest

# Homebrew Desktop App (`Silo.app` on macOS) & CLI (macOS / Linux)
brew tap attumm/tap && brew trust attumm/tap
brew install --cask attumm/tap/silo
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
