#!/usr/bin/env python3
"""Package native OS WebView + Menu-Bar/System-Tray desktop installers for Silo.

Artifacts produced into <out_dir>:
  - macOS (.dmg):   Silo-<ver>-macOS-arm64.dmg, Silo-<ver>-macOS-amd64.dmg
                    (Compressed UDZO disk image containing ad-hoc signed Silo.app + /Applications drag target)
  - Windows (.exe): Silo-<ver>-Windows-x64.exe, Silo-<ver>-Windows-arm64.exe
                    (Single-file native Win32 + Edge WebView2 + System Tray GUI executable, -H=windowsgui)
  - Linux (.deb & .AppImage):
                    silo-desktop_<ver>_amd64.deb, silo-desktop_<ver>_arm64.deb
                    Silo-<ver>-Linux-x86_64.AppImage, Silo-<ver>-Linux-aarch64.AppImage
                    (Native GTK3 + WebKit2GTK + System Tray GUI app, FUSE-free Type-2 AppImage + Debian package)
"""

from __future__ import annotations

import io
import os
import pathlib
import platform
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import zlib

FIXED_MTIME = 1767225600


def make_silo_svg() -> bytes:
    return """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" width="256" height="256">
  <defs>
    <linearGradient id="g" x1="0%" y1="0%" x2="100%" y2="100%">
      <stop offset="0%" stop-color="#38bdf8"/>
      <stop offset="100%" stop-color="#0284c7"/>
    </linearGradient>
  </defs>
  <rect x="16" y="16" width="224" height="224" rx="52" fill="url(#g)"/>
  <path d="M166 90c0-15-16-26-38-26-23 0-39 11-39 27 0 15 12 22 35 27l11 3c15 3 21 7 21 15 0 9-9 15-24 15-16 0-27-6-29-17H77c2 23 22 38 54 38 31 0 51-14 51-35 0-17-12-26-38-32l-12-3c-13-3-18-6-18-13 0-8 8-13 20-13 13 0 21 5 23 14h9z" fill="#ffffff"/>
</svg>
""".encode("utf-8")


def _png_chunk(tag: bytes, data: bytes) -> bytes:
    crc = zlib.crc32(tag + data) & 0xFFFFFFFF
    return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", crc)


def make_silo_png_256() -> bytes:
    w = h = 256
    rows = bytearray()
    for y in range(h):
        rows.append(0)
        t = y / 255.0
        bg_r = int(56 * (1.0 - t) + 2 * t)
        bg_g = int(189 * (1.0 - t) + 132 * t)
        bg_b = int(248 * (1.0 - t) + 199 * t)
        for x in range(w):
            dx = max(16 + 50 - x, 0, x - (240 - 50))
            dy = max(16 + 50 - y, 0, y - (240 - 50))
            if x < 16 or x > 240 or y < 16 or y > 240 or dx * dx + dy * dy > 50 * 50:
                rows.extend((0, 0, 0, 0))
                continue
            nx = (x - 128) / 64.0
            ny = (y - 128) / 64.0
            top_r2 = nx * nx + ((ny + 0.36) * 1.18) ** 2
            bot_r2 = nx * nx + ((ny - 0.36) * 1.18) ** 2
            in_s = (
                (0.16 <= top_r2 <= 0.56 and (ny < -0.22 or nx < 0.05))
                or (0.16 <= bot_r2 <= 0.56 and (ny > 0.22 or nx > -0.05))
                or (abs(ny - 0.38 * nx) < 0.14 and abs(nx) < 0.58)
            )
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
    chunk = b"ic08" + struct.pack(">I", 8 + len(png_256)) + png_256
    return b"icns" + struct.pack(">I", 8 + len(chunk)) + chunk


def make_macos_info_plist(version: str) -> bytes:
    clean_ver = version.split("-")[0] if version and version[0].isdigit() else "1.0.1"
    return f"""<?xml version="1.0" encoding="UTF-8"?>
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
  <string>Silo</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>LSMinimumSystemVersion</key>
  <string>11.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
""".encode("utf-8")


def make_linux_desktop_entry() -> bytes:
    return """[Desktop Entry]
Type=Application
Name=Silo
GenericName=Personal File & Media Server
Comment=Point Silo at any folder and toggle Smart TV, Music, WebDAV & Web sharing
Exec=silo-desktop
Icon=silo-desktop
Terminal=false
Categories=Network;FileTransfer;AudioVideo;
StartupNotify=true
""".encode("utf-8")


def build_macos_dmgs(root: pathlib.Path, out_dir: pathlib.Path, staging: pathlib.Path, version: str, icns: bytes, plist: bytes) -> None:
    if platform.system() != "Darwin":
        print("  [skip macOS .dmg: host is not macOS]")
        return

    for goarch in ("arm64", "amd64"):
        dmg_name = f"Silo-{version}-macOS-{goarch}.dmg"
        print(f"  -> Building native macOS WKWebView + Menu-Bar Tray disk image: {dmg_name}")
        dmg_root = staging / f"dmg-{goarch}"
        app_dir = dmg_root / "Silo.app" / "Contents"
        (app_dir / "MacOS").mkdir(parents=True, exist_ok=True)
        (app_dir / "Resources").mkdir(parents=True, exist_ok=True)
        (app_dir / "Info.plist").write_bytes(plist)
        (app_dir / "Resources" / "AppIcon.icns").write_bytes(icns)

        exe_out = app_dir / "MacOS" / "Silo"
        env = os.environ.copy()
        env["CGO_ENABLED"] = "1"
        env["GOOS"] = "darwin"
        env["GOARCH"] = goarch
        env["MACOSX_DEPLOYMENT_TARGET"] = "11.0"
        env["CGO_CFLAGS"] = "-mmacosx-version-min=11.0"
        env["CGO_LDFLAGS"] = "-mmacosx-version-min=11.0"
        subprocess.run(
            [
                "go", "build", "-trimpath", "-buildvcs=false",
                f"-ldflags=-s -w -buildid= -X github.com/Attumm/silo/internal/config.buildVersion={version}",
                "-o", str(exe_out), "./cmd/silo-desktop",
            ],
            cwd=str(root),
            env=env,
            check=True,
        )
        exe_out.chmod(0o755)

        if shutil.which("codesign"):
            subprocess.run(
                ["codesign", "--force", "--deep", "--sign", "-", str(dmg_root / "Silo.app")],
                check=True,
            )

        # Also copy unpacked Silo.app for instant local inspection on host arch
        host_arch = "arm64" if platform.machine() in ("arm64", "aarch64") else "amd64"
        if goarch == host_arch:
            local_app = out_dir / "Silo.app"
            if local_app.exists():
                shutil.rmtree(local_app)
            shutil.copytree(dmg_root / "Silo.app", local_app, symlinks=True)

        os.symlink("/Applications", dmg_root / "Applications")
        dmg_out = out_dir / dmg_name
        if dmg_out.exists():
            dmg_out.unlink()
        subprocess.run(
            [
                "hdiutil", "create",
                "-volname", "Silo",
                "-srcfolder", str(dmg_root),
                "-ov", "-format", "UDZO",
                str(dmg_out),
            ],
            check=True,
            stdout=subprocess.DEVNULL,
        )


def build_windows_exes(root: pathlib.Path, out_dir: pathlib.Path, version: str) -> None:
    for goarch, label in (("amd64", "x64"), ("arm64", "arm64")):
        exe_name = f"Silo-{version}-Windows-{label}.exe"
        print(f"  -> Building native Windows Win32 + WebView2 + System Tray executable: {exe_name}")
        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        env["GOOS"] = "windows"
        env["GOARCH"] = goarch
        subprocess.run(
            [
                "go", "build", "-trimpath", "-buildvcs=false",
                f"-ldflags=-s -w -buildid= -H=windowsgui -X github.com/Attumm/silo/internal/config.buildVersion={version}",
                "-o", str(out_dir / exe_name), "./cmd/silo-desktop",
            ],
            cwd=str(root),
            env=env,
            check=True,
        )


def _tar_gz_from_entries(entries: list[tuple[str, bytes, int]]) -> bytes:
    buf = io.BytesIO()
    with gzip_deterministic(buf) as gz:
        with tarfile.open(fileobj=gz, mode="w") as tf:
            created_dirs: set[str] = set()
            for path_str, payload, mode in entries:
                parts = path_str.strip("/").split("/")
                for idx in range(1, len(parts)):
                    d = "./" + "/".join(parts[:idx])
                    if d not in created_dirs:
                        created_dirs.add(d)
                        di = tarfile.TarInfo(name=d)
                        di.type = tarfile.DIRTYPE
                        di.mode = 0o755
                        di.mtime = FIXED_MTIME
                        di.uid = di.gid = 0
                        di.uname = di.gname = "root"
                        tf.addfile(di)
                ti = tarfile.TarInfo(name="./" + path_str.lstrip("/"))
                ti.size = len(payload)
                ti.mode = mode
                ti.mtime = FIXED_MTIME
                ti.uid = ti.gid = 0
                ti.uname = ti.gname = "root"
                tf.addfile(ti, io.BytesIO(payload))
    return buf.getvalue()


class gzip_deterministic:
    def __init__(self, raw_buf: io.BytesIO):
        import gzip
        self._gz = gzip.GzipFile(filename="", mode="wb", fileobj=raw_buf, mtime=FIXED_MTIME)

    def __enter__(self):
        return self._gz

    def __exit__(self, exc_type, exc, tb):
        self._gz.close()


def _ar_member(name: str, data: bytes) -> bytes:
    hdr = f"{name:<16}{FIXED_MTIME:<12}{0:<6}{0:<6}{0o100644:<8}{len(data):<10}`\n".encode("ascii")
    pad = b"\n" if (len(data) % 2 == 1) else b""
    return hdr + data + pad


def write_debian_package(deb_path: pathlib.Path, version: str, deb_arch: str, bin_bytes: bytes, desktop_bytes: bytes, svg_bytes: bytes, png_bytes: bytes) -> None:
    deb_ver = version if version and version[0].isdigit() else f"1.0.1~{version}"
    installed_kb = max(1, (len(bin_bytes) + len(svg_bytes) + len(png_bytes)) // 1024)
    control = f"""Package: silo-desktop
Version: {deb_ver}
Section: net
Priority: optional
Architecture: {deb_arch}
Installed-Size: {installed_kb}
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37
Recommends: libayatana-appindicator3-1 | libappindicator3-1
Maintainer: Silo Maintainers <https://github.com/Attumm/silo>
Homepage: https://attumm.github.io/silo/
Description: Visual Desktop App for Silo File & Media Server
 Point Silo at any directory and toggle Read-Only, Smart TV DLNA/UPnP,
 OpenSubsonic Music, Finder/Explorer WebDAV, and Web UIs from a native
 WebKit2GTK desktop window and system tray icon.
""".encode("utf-8")

    control_tar = _tar_gz_from_entries([("control", control, 0o644)])
    data_tar = _tar_gz_from_entries([
        ("usr/bin/silo-desktop", bin_bytes, 0o755),
        ("usr/share/applications/silo-desktop.desktop", desktop_bytes, 0o644),
        ("usr/share/icons/hicolor/scalable/apps/silo-desktop.svg", svg_bytes, 0o644),
        ("usr/share/icons/hicolor/256x256/apps/silo-desktop.png", png_bytes, 0o644),
    ])

    ar_bytes = (
        b"!<arch>\n"
        + _ar_member("debian-binary", b"2.0\n")
        + _ar_member("control.tar.gz", control_tar)
        + _ar_member("data.tar.gz", data_tar)
    )
    deb_path.write_bytes(ar_bytes)


APPIMAGE_RUNTIME_C = r"""
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

/* Patched post-compile with exact byte offsets & lengths inside this AppImage file */
#include <zlib.h>
static volatile uint64_t PAYLOAD_ZLIB_OFFSET = 0x1122334455667788ULL;
static volatile uint64_t PAYLOAD_ZLIB_SIZE   = 0x2233445566778899ULL;
static volatile uint64_t PAYLOAD_RAW_SIZE    = 0x445566778899AABBULL;
static volatile uint64_t SQUASHFS_OFFSET     = 0x33445566778899AAULL;

int main(int argc, char **argv) {
    if (argc >= 2) {
        if (strcmp(argv[1], "--appimage-offset") == 0) {
            printf("%llu\n", (unsigned long long)SQUASHFS_OFFSET);
            return 0;
        }
        if (strcmp(argv[1], "--appimage-version") == 0) {
            printf("type2-memfd-silo\n");
            return 0;
        }
        if (strcmp(argv[1], "--appimage-extract") == 0) {
            char selfPath[4096];
            ssize_t n = readlink("/proc/self/exe", selfPath, sizeof(selfPath) - 1);
            if (n <= 0) return 1;
            selfPath[n] = '\0';
            char offStr[64];
            snprintf(offStr, sizeof(offStr), "%llu", (unsigned long long)SQUASHFS_OFFSET);
            execlp("unsquashfs", "unsquashfs", "-f", "-d", "squashfs-root", "-o", offStr, selfPath, (char *)NULL);
            perror("unsquashfs");
            return 1;
        }
        if (strcmp(argv[1], "--appimage-extract-and-run") == 0) {
            for (int i = 1; i < argc; i++) {
                argv[i] = argv[i + 1];
            }
            argc--;
        }
    }

    int selfFd = open("/proc/self/exe", O_RDONLY);
    if (selfFd < 0) {
        perror("open /proc/self/exe");
        return 1;
    }
    if (lseek(selfFd, (off_t)PAYLOAD_ZLIB_OFFSET, SEEK_SET) < 0) {
        perror("lseek payload");
        close(selfFd);
        return 1;
    }

    unsigned char *zbuf = (unsigned char *)malloc((size_t)PAYLOAD_ZLIB_SIZE);
    unsigned char *rawbuf = (unsigned char *)malloc((size_t)PAYLOAD_RAW_SIZE);
    if (!zbuf || !rawbuf) {
        perror("malloc");
        close(selfFd);
        return 1;
    }
    uint64_t rem = PAYLOAD_ZLIB_SIZE;
    size_t pos = 0;
    while (rem > 0) {
        ssize_t r = read(selfFd, zbuf + pos, (size_t)rem);
        if (r <= 0) {
            perror("read payload");
            close(selfFd);
            return 1;
        }
        pos += (size_t)r;
        rem -= (uint64_t)r;
    }
    close(selfFd);

    uLongf destLen = (uLongf)PAYLOAD_RAW_SIZE;
    if (uncompress(rawbuf, &destLen, zbuf, (uLong)PAYLOAD_ZLIB_SIZE) != Z_OK || destLen != (uLongf)PAYLOAD_RAW_SIZE) {
        fprintf(stderr, "AppImage payload decompression failed\n");
        return 1;
    }
    free(zbuf);

    int mfd = memfd_create("silo-desktop", MFD_CLOEXEC);
    if (mfd < 0) {
        perror("memfd_create");
        return 1;
    }
    size_t woff = 0;
    while (woff < (size_t)destLen) {
        ssize_t w = write(mfd, rawbuf + woff, (size_t)destLen - woff);
        if (w <= 0) {
            perror("write memfd");
            close(mfd);
            return 1;
        }
        woff += (size_t)w;
    }
    free(rawbuf);

    extern char **environ;
    fexecve(mfd, argv, environ);
    perror("fexecve");
    close(mfd);
    return 1;
}
"""


def _patch_u64(blob: bytearray, sentinel: int, value: int) -> None:
    needle = struct.pack("<Q", sentinel)
    idx = blob.find(needle)
    if idx < 0:
        raise RuntimeError(f"sentinel 0x{sentinel:x} not found in AppImage runtime")
    blob[idx : idx + 8] = struct.pack("<Q", value)


def assemble_type2_appimage(out_path: pathlib.Path, runtime_bytes: bytes, app_bin: bytes, squashfs_bytes: bytes) -> None:
    rt = bytearray(runtime_bytes)
    # Stamp official AppImage Type-2 ELF magic ('A', 'I', 0x02) at ELF e_ident[8..10]
    rt[8:11] = b"AI\x02"

    while len(rt) % 64 != 0:
        rt.append(0)
    z_offset = len(rt)

    z_bin = zlib.compress(app_bin, level=9)
    padded_z = bytearray(z_bin)
    while (z_offset + len(padded_z)) % 64 != 0:
        padded_z.append(0)
    sqfs_offset = z_offset + len(padded_z)

    _patch_u64(rt, 0x1122334455667788, z_offset)
    _patch_u64(rt, 0x2233445566778899, len(z_bin))
    _patch_u64(rt, 0x445566778899AABB, len(app_bin))
    _patch_u64(rt, 0x33445566778899AA, sqfs_offset)

    out_path.write_bytes(bytes(rt) + bytes(padded_z) + squashfs_bytes)
    out_path.chmod(0o755)


def build_linux_packages(root: pathlib.Path, out_dir: pathlib.Path, staging: pathlib.Path, version: str, desktop_bytes: bytes, svg_bytes: bytes, png_bytes: bytes) -> None:
    is_linux = platform.system() == "Linux"
    skip_docker = os.environ.get("SILO_SKIP_DOCKER") == "1"
    has_docker = (
        not skip_docker
        and shutil.which("docker") is not None
        and subprocess.run(["docker", "info"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0
    )

    if not is_linux and not has_docker:
        print("  [skip Linux CGo packages: neither Linux host nor running Docker daemon available]")
        return

    linux_work = staging / "linux-build"
    linux_work.mkdir(parents=True, exist_ok=True)
    (linux_work / "runtime.c").write_text(APPIMAGE_RUNTIME_C, encoding="utf-8")

    # Prepare AppDir template for mksquashfs
    for arch_tag in ("amd64", "arm64"):
        appdir = linux_work / f"AppDir-{arch_tag}"
        (appdir / "usr" / "bin").mkdir(parents=True, exist_ok=True)
        (appdir / "usr" / "share" / "applications").mkdir(parents=True, exist_ok=True)
        (appdir / "usr" / "share" / "icons" / "hicolor" / "scalable" / "apps").mkdir(parents=True, exist_ok=True)
        (appdir / "silo-desktop.desktop").write_bytes(desktop_bytes)
        (appdir / "usr" / "share" / "applications" / "silo-desktop.desktop").write_bytes(desktop_bytes)
        (appdir / "silo-desktop.png").write_bytes(png_bytes)
        (appdir / ".DirIcon").write_bytes(png_bytes)
        (appdir / "usr" / "share" / "icons" / "hicolor" / "scalable" / "apps" / "silo-desktop.svg").write_bytes(svg_bytes)
        apprun = appdir / "AppRun"
        apprun.write_text('#!/bin/sh\nHERE="$(dirname "$(readlink -f "$0")")"\nexec "$HERE/usr/bin/silo-desktop" "$@"\n', encoding="utf-8")
        apprun.chmod(0o755)

    build_script = f"""set -eu
cd /src
export PATH="/usr/local/go/bin:$PATH"

compile_one() {{
  goarch="$1"
  cc_bin="$2"
  echo "  -> [linux/$goarch] Compiling native CGo GTK3/WebKit2GTK + Tray binary & AppImage runtime..."
  CGO_ENABLED=1 GOOS=linux GOARCH="$goarch" CC="$cc_bin" \\
    go build -trimpath -buildvcs=false \\
    -ldflags="-s -w -buildid= -X github.com/Attumm/silo/internal/config.buildVersion={version}" \\
    -o "/work/silo-desktop-$goarch" ./cmd/silo-desktop
  "$cc_bin" -Os -s /work/runtime.c -o "/work/runtime-$goarch" -lz
  cp "/work/silo-desktop-$goarch" "/work/AppDir-$goarch/usr/bin/silo-desktop"
  chmod 0755 "/work/AppDir-$goarch/usr/bin/silo-desktop"
  mksquashfs "/work/AppDir-$goarch" "/work/appdir-$goarch.sqfs" -root-owned -noappend -comp gzip >/dev/null
}}

HOST_ARCH="$(dpkg --print-architecture)"
if [ "$HOST_ARCH" = "amd64" ]; then
  compile_one amd64 gcc
  compile_one arm64 aarch64-linux-gnu-gcc
else
  compile_one arm64 gcc
  compile_one amd64 x86_64-linux-gnu-gcc
fi
"""

    has_both_cc = bool(shutil.which("aarch64-linux-gnu-gcc") and shutil.which("x86_64-linux-gnu-gcc"))
    has_both_zlib = (
        (pathlib.Path("/usr/lib/aarch64-linux-gnu/libz.so").exists() or pathlib.Path("/usr/lib/aarch64-linux-gnu/libz.a").exists())
        and (pathlib.Path("/usr/lib/x86_64-linux-gnu/libz.so").exists() or pathlib.Path("/usr/lib/x86_64-linux-gnu/libz.a").exists())
    )
    use_host_linux_toolchain = (
        is_linux
        and os.environ.get("SILO_LINUX_USE_DOCKER") != "1"
        and shutil.which("mksquashfs") is not None
        and has_both_cc
        and has_both_zlib
    )

    if use_host_linux_toolchain:
        with tempfile.NamedTemporaryFile("w", suffix=".sh", delete=False) as tf:
            tf.write(build_script.replace("/src", str(root)).replace("/work", str(linux_work)))
            script_path = tf.name
        try:
            subprocess.run(["sh", script_path], check=True)
        finally:
            os.unlink(script_path)
    elif not has_docker:
        print("  [skip Linux CGo packages: host cross-toolchain unavailable and Docker disabled]")
        return
    else:
        print("  -> Building Linux amd64 & arm64 CGo binaries + SquashFS inside golang:1.24-bookworm container...")
        docker_cmd = (
            "apt-get update -qq && "
            "apt-get install -y -qq --no-install-recommends squashfs-tools gcc libc6-dev zlib1g-dev "
            "gcc-aarch64-linux-gnu libc6-dev-arm64-cross gcc-x86-64-linux-gnu libc6-dev-amd64-cross >/dev/null && "
            "dpkg --add-architecture amd64 && dpkg --add-architecture arm64 && "
            "apt-get update -qq && apt-get install -y -qq --no-install-recommends zlib1g-dev:amd64 zlib1g-dev:arm64 >/dev/null && "
            + build_script
        )
        subprocess.run(
            [
                "docker", "run", "--rm",
                "-v", f"{root}:/src:ro",
                "-v", f"{linux_work}:/work",
                "golang:1.24-bookworm",
                "sh", "-c", docker_cmd,
            ],
            check=True,
        )

    for goarch, appimg_arch in (("amd64", "x86_64"), ("arm64", "aarch64")):
        bin_bytes = (linux_work / f"silo-desktop-{goarch}").read_bytes()
        rt_bytes = (linux_work / f"runtime-{goarch}").read_bytes()
        sqfs_bytes = (linux_work / f"appdir-{goarch}.sqfs").read_bytes()

        deb_out = out_dir / f"silo-desktop_{version}_{goarch}.deb"
        print(f"  -> Packaging Debian installer: {deb_out.name}")
        write_debian_package(deb_out, version, goarch, bin_bytes, desktop_bytes, svg_bytes, png_bytes)

        appimg_out = out_dir / f"Silo-{version}-Linux-{appimg_arch}.AppImage"
        print(f"  -> Packaging Type-2 AppImage:  {appimg_out.name}")
        assemble_type2_appimage(appimg_out, rt_bytes, bin_bytes, sqfs_bytes)


def main() -> None:
    root = pathlib.Path(__file__).resolve().parent.parent
    raw_ver = sys.argv[1] if len(sys.argv) > 1 else (root / "VERSION").read_text(encoding="utf-8").strip()
    version = raw_ver.lstrip("v")
    out_dir = pathlib.Path(sys.argv[2]) if len(sys.argv) > 2 else (root / "dist" / "desktop")

    out_dir.mkdir(parents=True, exist_ok=True)
    svg_bytes = make_silo_svg()
    png_bytes = make_silo_png_256()
    icns_bytes = make_macos_icns(png_bytes)
    plist_bytes = make_macos_info_plist(version)
    desktop_bytes = make_linux_desktop_entry()

    with tempfile.TemporaryDirectory(prefix="silo-desktop-pkg-") as tmp:
        staging = pathlib.Path(tmp)
        build_macos_dmgs(root, out_dir, staging, version, icns_bytes, plist_bytes)
        build_windows_exes(root, out_dir, version)
        build_linux_packages(root, out_dir, staging, version, desktop_bytes, svg_bytes, png_bytes)

    print("==================================================================")
    print(f"Packaged Silo Desktop v{version} native installers -> {out_dir}")
    for p in sorted(out_dir.iterdir()):
        if p.is_file():
            mb = p.stat().st_size / (1024 * 1024)
            print(f"  - {p.name:42s} ({mb:.2f} MB)")
    print("==================================================================")


if __name__ == "__main__":
    main()
