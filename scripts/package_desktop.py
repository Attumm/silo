#!/usr/bin/env python3
"""Cross-compile and package zero-dependency Silo Desktop app bundles.

Produces double-clickable, no-terminal desktop archives across:
  - macOS (Apple Silicon & Intel): Silo-Desktop_<ver>_darwin_{arm64,amd64}.zip -> Silo.app
  - Windows (x64 & ARM64):         Silo-Desktop_<ver>_windows_{amd64,arm64}.zip -> Silo-Desktop.exe (-H=windowsgui)
  - Linux (x86_64 & ARM64):        Silo-Desktop_<ver>_linux_{amd64,arm64}.tar.gz -> Silo-Desktop/ (with Silo.desktop + SVG icon)
"""

from __future__ import annotations

import io
import os
import pathlib
import struct
import subprocess
import sys
import tarfile
import zipfile
import zlib

FIXED_ZIP_DT = (2026, 1, 1, 0, 0, 0)
FIXED_MTIME = 1767225600


def make_silo_svg() -> bytes:
    svg = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="256" height="256">
  <defs>
    <linearGradient id="g" x1="0%" y1="0%" x2="100%" y2="100%">
      <stop offset="0%" stop-color="#38bdf8"/>
      <stop offset="100%" stop-color="#0284c7"/>
    </linearGradient>
  </defs>
  <rect x="16" y="16" width="224" height="224" rx="52" fill="url(#g)"/>
  <path d="M166 90c0-15-16-26-38-26-23 0-39 11-39 27 0 15 12 22 35 27l11 3c15 3 21 7 21 15 0 9-9 15-24 15-16 0-27-6-29-17H77c2 23 22 38 54 38 31 0 51-14 51-35 0-17-12-26-38-32l-12-3c-13-3-18-6-18-13 0-8 8-13 20-13 13 0 21 5 23 14h9z" fill="#ffffff"/>
</svg>
"""
    return svg.encode("utf-8")


def _png_chunk(tag: bytes, data: bytes) -> bytes:
    crc = zlib.crc32(tag + data) & 0xFFFFFFFF
    return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", crc)


def make_silo_png_256() -> bytes:
    """Render a clean 256x256 RGBA PNG app icon using pure Python stdlib."""
    w = h = 256
    rows = bytearray()
    # Rounded square SDF + crisp geometric 'S' glyph
    for y in range(h):
        rows.append(0)  # PNG filter type 0
        t = y / 255.0
        bg_r = int(56 * (1.0 - t) + 2 * t)
        bg_g = int(189 * (1.0 - t) + 132 * t)
        bg_b = int(248 * (1.0 - t) + 199 * t)
        for x in range(w):
            # Rounded rect bounds [16..240] with radius 50
            dx = max(16 + 50 - x, 0, x - (240 - 50))
            dy = max(16 + 50 - y, 0, y - (240 - 50))
            dist2 = dx * dx + dy * dy
            if x < 16 or x > 240 or y < 16 or y > 240 or dist2 > 50 * 50:
                rows.extend((0, 0, 0, 0))
                continue

            # Draw bold white 'S' ribbon inside icon
            nx = (x - 128) / 64.0
            ny = (y - 128) / 64.0
            in_s = False
            # Top arc
            top_dy = ny + 0.36
            top_r2 = nx * nx + (top_dy * 1.18) ** 2
            if 0.16 <= top_r2 <= 0.56 and (ny < -0.22 or nx < 0.05):
                in_s = True
            # Bottom arc
            bot_dy = ny - 0.36
            bot_r2 = nx * nx + (bot_dy * 1.18) ** 2
            if 0.16 <= bot_r2 <= 0.56 and (ny > 0.22 or nx > -0.05):
                in_s = True
            # Diagonal spine
            if abs(ny - 0.38 * nx) < 0.14 and abs(nx) < 0.58:
                in_s = True

            if in_s:
                rows.extend((255, 255, 255, 255))
            else:
                rows.extend((bg_r, bg_g, bg_b, 255))

    ihdr = struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)
    idat = zlib.compress(bytes(rows), level=9)
    return (
        b"\x89PNG\r\n\x1a\n"
        + _png_chunk(b"IHDR", ihdr)
        + _png_chunk(b"IDAT", idat)
        + _png_chunk(b"IEND", b"")
    )


def make_macos_icns(png_256: bytes) -> bytes:
    """Wrap a 256x256 PNG payload inside an Apple ICNS container ('ic08' chunk)."""
    chunk = b"ic08" + struct.pack(">I", 8 + len(png_256)) + png_256
    return b"icns" + struct.pack(">I", 8 + len(chunk)) + chunk


def make_macos_info_plist(version: str) -> bytes:
    clean_ver = version.split("-")[0] if version and version[0].isdigit() else "1.0.0"
    plist = f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>Silo</string>
  <key>CFBundleDisplayName</key>
  <string>Silo</string>
  <key>CFBundleIdentifier</key>
  <string>io.github.attumm.silo.desktop</string>
  <key>CFBundleVersion</key>
  <string>{version}</string>
  <key>CFBundleShortVersionString</key>
  <string>{clean_ver}</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleExecutable</key>
  <string>silo-desktop</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>LSMinimumSystemVersion</key>
  <string>11.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
"""
    return plist.encode("utf-8")


def write_zip_entry(zf: zipfile.ZipFile, arcname: str, data: bytes, mode: int) -> None:
    info = zipfile.ZipInfo(arcname, date_time=FIXED_ZIP_DT)
    info.compress_type = zipfile.ZIP_DEFLATED
    info.create_system = 3  # Unix permissions preserved on macOS/Linux extraction
    info.external_attr = (0o100000 | mode) << 16
    zf.writestr(info, data)


def compile_desktop_binary(root: pathlib.Path, out_bin: pathlib.Path, goos: str, goarch: str, version: str) -> None:
    ldflags = f"-s -w -buildid= -X main.version={version} -X main.defaultDesktop=true"
    if goos == "windows":
        ldflags += " -H=windowsgui"
    env = os.environ.copy()
    env["CGO_ENABLED"] = "0"
    env["GOOS"] = goos
    env["GOARCH"] = goarch
    subprocess.run(
        ["go", "build", "-trimpath", f"-ldflags={ldflags}", "-o", str(out_bin), "."],
        cwd=str(root),
        env=env,
        check=True,
    )


def main() -> None:
    if len(sys.argv) != 4:
        raise SystemExit("usage: package_desktop.py <version> <out_dir> <staging_dir>")

    version = sys.argv[1].lstrip("v")
    out_dir = pathlib.Path(sys.argv[2])
    staging_dir = pathlib.Path(sys.argv[3])
    root = pathlib.Path(__file__).resolve().parent.parent

    out_dir.mkdir(parents=True, exist_ok=True)
    staging_dir.mkdir(parents=True, exist_ok=True)

    license_bytes = (root / "LICENSE").read_bytes()
    readme_bytes = (root / "README.md").read_bytes()
    svg_bytes = make_silo_svg()
    png_bytes = make_silo_png_256()
    icns_bytes = make_macos_icns(png_bytes)
    plist_bytes = make_macos_info_plist(version)

    # 1. macOS .app Bundles (Apple Silicon & Intel)
    for goarch in ("arm64", "amd64"):
        pkg = f"Silo-Desktop_{version}_darwin_{goarch}"
        print(f"  -> Packaging macOS Desktop bundle ({pkg}.zip -> Silo.app)")
        bin_path = staging_dir / f"silo-desktop-darwin-{goarch}"
        compile_desktop_binary(root, bin_path, "darwin", goarch, version)
        bin_bytes = bin_path.read_bytes()

        zip_path = out_dir / f"{pkg}.zip"
        with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            write_zip_entry(zf, "Silo.app/Contents/Info.plist", plist_bytes, 0o644)
            write_zip_entry(zf, "Silo.app/Contents/MacOS/silo-desktop", bin_bytes, 0o755)
            write_zip_entry(zf, "Silo.app/Contents/Resources/AppIcon.icns", icns_bytes, 0o644)
            write_zip_entry(zf, "README.md", readme_bytes, 0o644)
            write_zip_entry(zf, "LICENSE", license_bytes, 0o644)

    # 2. Windows GUI Bundles (-H=windowsgui, zero console window)
    for goarch in ("amd64", "arm64"):
        pkg = f"Silo-Desktop_{version}_windows_{goarch}"
        print(f"  -> Packaging Windows Desktop GUI ({pkg}.zip -> Silo-Desktop.exe)")
        bin_path = staging_dir / f"Silo-Desktop-{goarch}.exe"
        compile_desktop_binary(root, bin_path, "windows", goarch, version)
        bin_bytes = bin_path.read_bytes()

        zip_path = out_dir / f"{pkg}.zip"
        with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            write_zip_entry(zf, "Silo-Desktop.exe", bin_bytes, 0o755)
            write_zip_entry(zf, "README.md", readme_bytes, 0o644)
            write_zip_entry(zf, "LICENSE", license_bytes, 0o644)

    # 3. Linux Desktop Launcher Bundles (x86_64 & ARM64)
    desktop_entry = """[Desktop Entry]
Type=Application
Name=Silo Desktop
Comment=Choose any folder and toggle Smart TV, Music, WebDAV & Web sharing
Exec=silo-desktop
Icon=silo
Terminal=false
Categories=Network;FileTools;AudioVideo;
""".encode("utf-8")

    install_sh = """#!/usr/bin/env sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
mkdir -p "$HOME/.local/bin" "$HOME/.local/share/applications" "$HOME/.local/share/icons/hicolor/scalable/apps"
install -m 0755 "$DIR/silo-desktop" "$HOME/.local/bin/silo-desktop"
install -m 0644 "$DIR/silo.svg" "$HOME/.local/share/icons/hicolor/scalable/apps/silo.svg"
sed "s|Exec=silo-desktop|Exec=$HOME/.local/bin/silo-desktop|" "$DIR/Silo.desktop" > "$HOME/.local/share/applications/Silo.desktop"
echo "Installed Silo Desktop launcher to ~/.local/share/applications/Silo.desktop"
""".encode("utf-8")

    for goarch in ("amd64", "arm64"):
        pkg = f"Silo-Desktop_{version}_linux_{goarch}"
        print(f"  -> Packaging Linux Desktop bundle ({pkg}.tar.gz)")
        bin_path = staging_dir / f"silo-desktop-linux-{goarch}"
        compile_desktop_binary(root, bin_path, "linux", goarch, version)
        bin_bytes = bin_path.read_bytes()

        tar_path = out_dir / f"{pkg}.tar.gz"
        with tarfile.open(tar_path, "w:gz") as tf:
            for rel_name, payload, mode in (
                ("Silo-Desktop/silo-desktop", bin_bytes, 0o755),
                ("Silo-Desktop/install-desktop.sh", install_sh, 0o755),
                ("Silo-Desktop/Silo.desktop", desktop_entry, 0o644),
                ("Silo-Desktop/silo.svg", svg_bytes, 0o644),
                ("Silo-Desktop/README.md", readme_bytes, 0o644),
                ("Silo-Desktop/LICENSE", license_bytes, 0o644),
            ):
                ti = tarfile.TarInfo(name=rel_name)
                ti.size = len(payload)
                ti.mode = mode
                ti.mtime = FIXED_MTIME
                ti.uid = 0
                ti.gid = 0
                ti.uname = ""
                ti.gname = ""
                tf.addfile(ti, io.BytesIO(payload))


if __name__ == "__main__":
    main()
