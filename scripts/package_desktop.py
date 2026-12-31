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
REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent


def repo_base_version() -> str:
    for ver_file in (REPO_ROOT / "VERSION", REPO_ROOT / "internal" / "config" / "VERSION"):
        if ver_file.is_file():
            v = ver_file.read_text(encoding="utf-8").strip().lstrip("v")
            if v and v[0].isdigit():
                return v.split("-")[0]
    return "0.0.0"

ICNS_SIZES: tuple[tuple[bytes, int], ...] = (
    (b"icp4", 16),    # 16x16 (hand-pixeled design/icon/icon-16.png, byte-identical)
    (b"icp5", 32),    # 32x32
    (b"icp6", 64),    # 64x64
    (b"ic07", 128),   # 128x128
    (b"ic08", 256),   # 256x256
    (b"ic09", 512),   # 512x512
    (b"ic10", 1024),  # 1024x1024 (512x512@2x master)
    (b"ic11", 32),    # 16x16@2x
    (b"ic12", 64),    # 32x32@2x
    (b"ic13", 256),   # 128x128@2x
    (b"ic14", 512),   # 256x256@2x
)

ICO_SIZES: tuple[int, ...] = (16, 32, 48, 64, 128, 256)
HICOLOR_SIZES: tuple[int, ...] = (16, 32, 48, 64, 128, 256, 512)


REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent


def load_icon_assets(root: pathlib.Path = REPO_ROOT) -> tuple[bytes, dict[int, bytes]]:
    design_icons = root / "design" / "icon"
    embed_icons = root / "internal" / "desktop" / "nativeui" / "icons"

    svg_bytes = (embed_icons / "icon.svg").read_bytes()
    png_map: dict[int, bytes] = {
        16: (design_icons / "icon-16.png").read_bytes(),
        32: (design_icons / "icon-32.png").read_bytes(),
        48: (embed_icons / "icon-48.png").read_bytes(),
        64: (embed_icons / "icon-64.png").read_bytes(),
        128: (embed_icons / "icon-128.png").read_bytes(),
        256: (embed_icons / "icon-256.png").read_bytes(),
        512: (embed_icons / "icon-512.png").read_bytes(),
        1024: (design_icons / "icon-1024.png").read_bytes(),
    }
    return svg_bytes, png_map


def make_silo_svg(root: pathlib.Path = REPO_ROOT) -> bytes:
    """Returns the vectorized Granary Amber app icon SVG from the locked icon assets."""
    return load_icon_assets(root)[0]


def make_silo_png_256(root: pathlib.Path = REPO_ROOT) -> bytes:
    """Returns the 256x256 Granary Amber icon PNG from design/icon assets (keeps release.yml entry-point compatibility)."""
    return load_icon_assets(root)[1][256]


def make_macos_icns(png_map: dict[int, bytes] | bytes | None = None) -> bytes:
    if not isinstance(png_map, dict):
        _, png_map = load_icon_assets(REPO_ROOT)
    chunks = bytearray()
    for tag, sz in ICNS_SIZES:
        payload = png_map[sz]
        chunks += tag + struct.pack(">I", 8 + len(payload)) + payload
    return b"icns" + struct.pack(">I", 8 + len(chunks)) + bytes(chunks)


def make_windows_ico(png_map: dict[int, bytes]) -> bytes:
    entries = [(sz, png_map[sz]) for sz in ICO_SIZES]
    hdr = struct.pack("<HHH", 0, 1, len(entries))
    offset = 6 + 16 * len(entries)
    dir_bytes = bytearray()
    img_bytes = bytearray()
    for sz, payload in entries:
        dim = 0 if sz >= 256 else sz
        dir_bytes += struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(payload), offset)
        img_bytes += payload
        offset += len(payload)
    return hdr + bytes(dir_bytes) + bytes(img_bytes)


def make_windows_coff_rsrc_syso(arch: str, png_map: dict[int, bytes]) -> bytes:
    """Builds a minimal COFF .syso object embedding RT_GROUP_ICON + RT_ICON (16..256px) for Go's PE linker."""
    machine = 0x8664 if arch == "amd64" else 0xAA64
    reloc_type = 0x0003 if arch == "amd64" else 0x0002  # ADDR32NB

    pngs = [(sz, png_map[sz]) for sz in ICO_SIZES]
    n = len(pngs)
    grp = bytearray(struct.pack("<HHH", 0, 1, n))
    for idx, (sz, data) in enumerate(pngs, start=1):
        dim = 0 if sz >= 256 else sz
        grp += struct.pack("<BBBBHHIH", dim, dim, 0, 0, 1, 32, len(data), idx)

    def dir_hdr(named: int, ided: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, named, ided)

    def dir_ent(ident: int, offset: int, is_dir: bool) -> bytes:
        return struct.pack("<II", ident, (0x80000000 | offset) if is_dir else offset)

    off_type3 = 32
    off_type14 = off_type3 + (16 + n * 8)
    off_langs = off_type14 + (16 + 8)
    off_data_entries = off_langs + (n + 1) * 24
    off_payloads = off_data_entries + (n + 1) * 16

    rsrc = bytearray()
    rsrc += dir_hdr(0, 2)
    rsrc += dir_ent(3, off_type3, True)   # RT_ICON
    rsrc += dir_ent(14, off_type14, True)  # RT_GROUP_ICON

    rsrc += dir_hdr(0, n)
    for i in range(n):
        rsrc += dir_ent(i + 1, off_langs + i * 24, True)

    rsrc += dir_hdr(0, 1)
    rsrc += dir_ent(1, off_langs + n * 24, True)

    for i in range(n + 1):
        rsrc += dir_hdr(0, 1)
        rsrc += dir_ent(0x0409, off_data_entries + i * 16, False)

    payload_blobs = [data for _, data in pngs] + [bytes(grp)]
    cur = off_payloads
    while cur % 8 != 0:
        cur += 1
    pad_before = cur - off_payloads

    data_offsets: list[tuple[int, int]] = []
    for blob in payload_blobs:
        data_offsets.append((cur, len(blob)))
        cur += len(blob)
        while cur % 8 != 0:
            cur += 1

    reloc_offsets: list[int] = []
    for poff, plen in data_offsets:
        reloc_offsets.append(len(rsrc))
        rsrc += struct.pack("<IIII", poff, plen, 0, 0)

    rsrc += b"\x00" * pad_before
    for blob in payload_blobs:
        rsrc += blob
        while len(rsrc) % 8 != 0:
            rsrc += b"\x00"

    num_relocs = len(reloc_offsets)
    raw_ptr = 20 + 40
    reloc_ptr = raw_ptr + len(rsrc)
    sym_ptr = reloc_ptr + num_relocs * 10

    coff_hdr = struct.pack("<HHIIIHH", machine, 1, 0, sym_ptr, 1, 0, 0)
    sec_hdr = struct.pack("<8sIIIIIIHHI", b".rsrc\x00\x00\x00", 0, 0, len(rsrc), raw_ptr, reloc_ptr, 0, num_relocs, 0, 0x40000040)
    relocs = b"".join(struct.pack("<IIH", roff, 0, reloc_type) for roff in reloc_offsets)
    symtab = struct.pack("<8sIhHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)
    strtab = struct.pack("<I", 4)
    return coff_hdr + sec_hdr + bytes(rsrc) + relocs + symtab + strtab


def make_macos_info_plist(version: str) -> bytes:
    clean_ver = version.split("-")[0] if version and version[0].isdigit() else repo_base_version()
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
  <key>NSAppleEventsUsageDescription</key>
  <string>Silo connects Finder to your shared local WebDAV drive when you click Mount in Finder.</string>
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
StartupWMClass=silo-desktop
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

        sign_id = os.environ.get("APPLE_SIGN_IDENTITY", "").strip()
        if shutil.which("codesign"):
            if sign_id:
                subprocess.run(
                    [
                        "codesign", "--force", "--deep", "--options", "runtime",
                        "--timestamp", "--sign", sign_id, str(dmg_root / "Silo.app"),
                    ],
                    check=True,
                )
            else:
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
        if sign_id and shutil.which("codesign"):
            subprocess.run(
                ["codesign", "--force", "--timestamp", "--sign", sign_id, str(dmg_out)],
                check=True,
            )
            notary_key = os.environ.get("APPLE_NOTARY_KEY_PATH", "").strip()
            notary_kid = os.environ.get("APPLE_NOTARY_KEY_ID", "").strip()
            notary_iss = os.environ.get("APPLE_NOTARY_ISSUER_ID", "").strip()
            if notary_key and notary_kid and notary_iss and shutil.which("xcrun"):
                subprocess.run(
                    [
                        "xcrun", "notarytool", "submit", str(dmg_out),
                        "--key", notary_key, "--key-id", notary_kid,
                        "--issuer", notary_iss, "--wait",
                    ],
                    check=True,
                )
                subprocess.run(["xcrun", "stapler", "staple", str(dmg_out)], check=True)


def build_windows_exes(root: pathlib.Path, out_dir: pathlib.Path, version: str, png_map: dict[int, bytes]) -> None:
    cmd_dir = root / "cmd" / "silo-desktop"
    syso_paths = [
        (arch, cmd_dir / f"rsrc_windows_{arch}.syso")
        for arch in ("amd64", "arm64")
    ]
    try:
        for arch, syso_file in syso_paths:
            syso_file.write_bytes(make_windows_coff_rsrc_syso(arch, png_map))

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
    finally:
        for _, syso_file in syso_paths:
            if syso_file.exists():
                syso_file.unlink()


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


def write_debian_package(
    deb_path: pathlib.Path,
    version: str,
    deb_arch: str,
    bin_bytes: bytes,
    desktop_bytes: bytes,
    svg_bytes: bytes,
    png_map: dict[int, bytes],
) -> None:
    deb_ver = version if version and version[0].isdigit() else f"{repo_base_version()}~{version}"
    icon_total = len(svg_bytes) + sum(len(png_map[sz]) for sz in HICOLOR_SIZES)
    installed_kb = max(1, (len(bin_bytes) + icon_total) // 1024)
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

    data_entries: list[tuple[str, bytes, int]] = [
        ("usr/bin/silo-desktop", bin_bytes, 0o755),
        ("usr/share/applications/silo-desktop.desktop", desktop_bytes, 0o644),
        ("usr/share/icons/hicolor/scalable/apps/silo-desktop.svg", svg_bytes, 0o644),
    ]
    for sz in HICOLOR_SIZES:
        data_entries.append((f"usr/share/icons/hicolor/{sz}x{sz}/apps/silo-desktop.png", png_map[sz], 0o644))

    control_tar = _tar_gz_from_entries([("control", control, 0o644)])
    data_tar = _tar_gz_from_entries(data_entries)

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


def build_linux_packages(
    root: pathlib.Path,
    out_dir: pathlib.Path,
    staging: pathlib.Path,
    version: str,
    desktop_bytes: bytes,
    svg_bytes: bytes,
    png_map: dict[int, bytes],
) -> None:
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
    png_256 = png_map[256]
    for arch_tag in ("amd64", "arm64"):
        appdir = linux_work / f"AppDir-{arch_tag}"
        (appdir / "usr" / "bin").mkdir(parents=True, exist_ok=True)
        (appdir / "usr" / "share" / "applications").mkdir(parents=True, exist_ok=True)
        (appdir / "usr" / "share" / "icons" / "hicolor" / "scalable" / "apps").mkdir(parents=True, exist_ok=True)
        (appdir / "silo-desktop.desktop").write_bytes(desktop_bytes)
        (appdir / "usr" / "share" / "applications" / "silo-desktop.desktop").write_bytes(desktop_bytes)
        (appdir / "silo-desktop.png").write_bytes(png_256)
        (appdir / ".DirIcon").write_bytes(png_256)
        (appdir / "usr" / "share" / "icons" / "hicolor" / "scalable" / "apps" / "silo-desktop.svg").write_bytes(svg_bytes)
        for sz in HICOLOR_SIZES:
            sz_dir = appdir / "usr" / "share" / "icons" / "hicolor" / f"{sz}x{sz}" / "apps"
            sz_dir.mkdir(parents=True, exist_ok=True)
            (sz_dir / "silo-desktop.png").write_bytes(png_map[sz])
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
        write_debian_package(deb_out, version, goarch, bin_bytes, desktop_bytes, svg_bytes, png_map)

        appimg_out = out_dir / f"Silo-{version}-Linux-{appimg_arch}.AppImage"
        print(f"  -> Packaging Type-2 AppImage:  {appimg_out.name}")
        assemble_type2_appimage(appimg_out, rt_bytes, bin_bytes, sqfs_bytes)


def main() -> None:
    root = pathlib.Path(__file__).resolve().parent.parent
    raw_ver = sys.argv[1] if len(sys.argv) > 1 else (root / "VERSION").read_text(encoding="utf-8").strip()
    version = raw_ver.lstrip("v")
    out_dir = pathlib.Path(sys.argv[2]) if len(sys.argv) > 2 else (root / "dist" / "desktop")

    out_dir.mkdir(parents=True, exist_ok=True)
    svg_bytes, png_map = load_icon_assets(root)
    icns_bytes = make_macos_icns(png_map)
    ico_bytes = make_windows_ico(png_map)
    plist_bytes = make_macos_info_plist(version)
    desktop_bytes = make_linux_desktop_entry()

    # Export packaged multi-size icons inside <out_dir>/icons/ (subdirectory so top-level release files stay 1-to-1)
    icons_out = out_dir / "icons"
    icons_out.mkdir(parents=True, exist_ok=True)
    (icons_out / "AppIcon.icns").write_bytes(icns_bytes)
    (icons_out / "Silo.ico").write_bytes(ico_bytes)
    (icons_out / "silo-desktop.svg").write_bytes(svg_bytes)

    with tempfile.TemporaryDirectory(prefix="silo-desktop-pkg-") as tmp:
        staging = pathlib.Path(tmp)
        build_macos_dmgs(root, out_dir, staging, version, icns_bytes, plist_bytes)
        build_windows_exes(root, out_dir, version, png_map)
        build_linux_packages(root, out_dir, staging, version, desktop_bytes, svg_bytes, png_map)

    print("==================================================================")
    print(f"Packaged Silo Desktop v{version} native installers -> {out_dir}")
    for p in sorted(out_dir.iterdir()):
        if p.is_file():
            mb = p.stat().st_size / (1024 * 1024)
            print(f"  - {p.name:42s} ({mb:.2f} MB)")
    print("==================================================================")


if __name__ == "__main__":
    main()
