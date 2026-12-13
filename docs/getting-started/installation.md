# Installation

`silo` compiles to a **single static executable** (`CGO_ENABLED=0`) with **zero external Go module dependencies** and **zero runtime dependencies**.

## 1. Prebuilt Binary (macOS & Linux — One-Liner)

Downloads the matching static release archive from GitHub Releases and verifies its `SHA-256` digest against `SHA256SUMS` before installing:

```bash
curl -fsSL https://raw.githubusercontent.com/Attumm/silo/master/scripts/install.sh | sh
```

To install into a custom user directory or pin a specific version:

```bash
SILO_VERSION=v1.0.0 INSTALL_DIR="$HOME/.local/bin" \
  sh -c "$(curl -fsSL https://raw.githubusercontent.com/Attumm/silo/master/scripts/install.sh)"
```

## 2. Direct Release Archives (macOS, Linux, Raspberry Pi, Windows)

Every [GitHub Release](https://github.com/Attumm/silo/releases) publishes signed provenance attestations, `SHA256SUMS`, and static archives for:

| Platform | Architecture | Archive |
| :--- | :--- | :--- |
| **macOS (Apple Silicon)** | `darwin/arm64` | `silo_<version>_darwin_arm64.tar.gz` |
| **macOS (Intel)** | `darwin/amd64` | `silo_<version>_darwin_amd64.tar.gz` |
| **Linux (x86_64)** | `linux/amd64` | `silo_<version>_linux_amd64.tar.gz` |
| **Linux (ARM64 / Pi 4 & 5)** | `linux/arm64` | `silo_<version>_linux_arm64.tar.gz` |
| **Linux (ARMv7 / 32-bit Pi)** | `linux/armv7` | `silo_<version>_linux_armv7.tar.gz` |
| **Windows (x64)** | `windows/amd64` | `silo_<version>_windows_amd64.zip` |
| **Windows (ARM64)** | `windows/arm64` | `silo_<version>_windows_arm64.zip` |

Verify SLSA build provenance with GitHub CLI:

```bash
gh attestation verify silo_*_darwin_arm64.tar.gz --repo Attumm/silo
```

## 3. Package Managers (Homebrew, Scoop & `go install`)

### Go Toolchain (Go 1.24+)

```bash
CGO_ENABLED=0 go install github.com/Attumm/silo@latest
silo -version
```

### Homebrew (macOS & Linux)

```bash
brew install attumm/tap/silo
```

### Scoop (Windows)

```powershell
scoop bucket add attumm https://github.com/Attumm/scoop-bucket
scoop install silo
```

## 4. Docker / GitHub Container Registry (`ghcr.io/attumm/silo`)

Multi-arch images (`linux/amd64`, `linux/arm64`) are published automatically on every release tag:

```bash
# Minimal static server (~18 MB):
docker run -d --name silo \
  -p 8000:8000 \
  -v "$HOME/Downloads:/files:ro" \
  ghcr.io/attumm/silo:latest -base=/files -readonly=true

# Media server variant (includes ffmpeg & ffprobe for -probe and -remux):
docker run -d --name silo \
  --network host \
  -v "$HOME/Downloads:/files" \
  ghcr.io/attumm/silo:ffmpeg \
  -base=/files -readonly=true -dlna=true -subsonic=true -webdav=true -remux=true
```
