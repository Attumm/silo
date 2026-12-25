#!/usr/bin/env python3
"""
Gate 4 — Complete 19-Artifact & Critical User Journey (CUJ) E2E Verifier for Silo.

Verifies every distributed build output strictly black-box (outside Go package boundaries):
  - A1..A7  : All 7 cross-OS static CLI archives (.tar.gz / .zip) — binary headers (Mach-O, ELF with
              ZERO PT_INTERP dynamic linker, PE32+ WINDOWS_CUI==3), unpacked /tmp execution outside
              the repo tree, -version stamp, all 6 web UIs, /api/desktop/* 404 isolation, and full
              `docker-test/security_cuj.py` (CUJ 6 HTTPS+Inbox, CUJ 7 APIKey+Cycle, -enrich, env vars, ?as=).
  - A8..A9  : macOS Desktop .dmg (arm64 + amd64) — hdiutil attach, Info.plist version, AppIcon.icns,
              /Applications symlink, Mach-O headers, otool -L (WebKit/Cocoa), codesign --verify --deep --strict,
              and live in-process Silo.app boot + folder switch + capability toggle + QR SVG + clean quit.
  - A10..A11: Windows Desktop .exe (x64 + arm64) — PE32+ headers, Subsystem == 2 (WINDOWS_GUI, zero console),
              Win32/COM DLL import allowlist, plus live boot + folder switch + toggle + quit on Windows hosts.
  - A12..A15: Linux Desktop .deb (amd64 + arm64) & FUSE-free Type-2 .AppImage (x86_64 + aarch64) — ar/control
              Depends, ELF64 headers, AI\x02 magic, SquashFS superblock, plus full `docker-test/desktop_e2e.py`
              inside a real Xvfb + WebKit2GTK + Playwright + zbarimg container (CUJ 1).
  - A16..A17: Production `Dockerfile` and `Dockerfile.ffmpeg` — image build with VERSION arg, non-root appuser,
              -version stamp, ffmpeg/ffprobe availability, and live HTTP 200 across /, /modern/, /legacy/.
  - A18     : `GOPROXY=off CGO_ENABLED=0 go install` standalone compilation & out-of-tree /tmp execution.
  - A19     : SHA256SUMS, Homebrew (`silo.rb`), Scoop (`silo.json`), Hugo docs (`--panicOnWarning`), and
              1-to-1 filename parity with `docs/static/docs.js`.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import pathlib
import platform
import plistlib
import re
import shutil
import socket
import struct
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent.parent


def banner(title: str) -> None:
    print(f"\n==================================================================\n[GATE 4] {title}\n==================================================================", flush=True)


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def http_get(url: str, headers: dict[str, str] | None = None, method: str = "GET", body: bytes | None = None) -> tuple[int, bytes]:
    req = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=8) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


# ---------------------------------------------------------------------------
# Pure-Python Binary Format Inspectors (Mach-O, ELF32/64, PE32+, .deb, AppImage)
# ---------------------------------------------------------------------------

def verify_macho_header(data: bytes, expected_cpu: str, label: str, max_minos: tuple[int, int] = (11, 0)) -> tuple[int, int, int]:
    assert len(data) > 32, f"[{label}] Binary too small"
    magic, cputype, _cpusubtype, _filetype, ncmds, _sizeofcmds, _flags, _reserved = struct.unpack("<IIIIIIII", data[:32])
    assert magic == 0xFEEDFACF, f"[{label}] Expected 64-bit Mach-O magic 0xFEEDFACF, got 0x{magic:08x}"
    want_cpu = 0x0100000C if expected_cpu == "arm64" else 0x01000007
    assert cputype == want_cpu, f"[{label}] Expected Mach-O cputype 0x{want_cpu:08x} ({expected_cpu}), got 0x{cputype:08x}"

    # Parse Mach-O load commands to enforce macOS minimum OS target (minos <= 11.0)
    # and system-only dylib linkage (0 /opt/homebrew or /usr/local leaks).
    minos_ver: tuple[int, int, int] | None = None
    off = 32
    for _ in range(ncmds):
        assert off + 8 <= len(data), f"[{label}] Truncated Mach-O load commands"
        cmd, cmdsize = struct.unpack("<II", data[off : off + 8])
        assert cmdsize >= 8 and off + cmdsize <= len(data), f"[{label}] Invalid Mach-O load command size {cmdsize}"
        if cmd == 0x32 and cmdsize >= 24:  # LC_BUILD_VERSION
            _platform, minos_raw, _sdk_raw, _ntools = struct.unpack("<IIII", data[off + 8 : off + 24])
            minos_ver = (minos_raw >> 16, (minos_raw >> 8) & 0xFF, minos_raw & 0xFF)
        elif cmd == 0x24 and cmdsize >= 16 and minos_ver is None:  # LC_VERSION_MIN_MACOSX
            ver_raw, _sdk_raw = struct.unpack("<II", data[off + 8 : off + 16])
            minos_ver = (ver_raw >> 16, (ver_raw >> 8) & 0xFF, ver_raw & 0xFF)
        elif cmd in (0x0C, 0x18, 0x1F) and cmdsize > 12:  # LC_LOAD_DYLIB / WEAK / REEXPORT
            str_off = struct.unpack("<I", data[off + 8 : off + 12])[0]
            if off + str_off < off + cmdsize:
                raw_path = data[off + str_off : off + cmdsize].split(b"\x00", 1)[0].decode("utf-8", "replace")
                assert raw_path.startswith(("/System/Library/", "/usr/lib/")), (
                    f"[{label}] Non-system macOS dylib leaked into release binary: {raw_path}"
                )
        off += cmdsize

    assert minos_ver is not None, f"[{label}] Missing LC_BUILD_VERSION / LC_VERSION_MIN_MACOSX in Mach-O binary"
    assert minos_ver[:2] <= max_minos, (
        f"[{label}] Mach-O minos {minos_ver[0]}.{minos_ver[1]}.{minos_ver[2]} exceeds allowed macOS {max_minos[0]}.{max_minos[1]} floor "
        f"(would fail with LaunchServices error -10825 on macOS < {minos_ver[0]}.{minos_ver[1]})!"
    )
    return minos_ver


def verify_elf_header(data: bytes, expected_arch: str, require_static_no_interp: bool, label: str) -> None:
    assert data[:4] == b"\x7fELF", f"[{label}] Missing ELF magic"
    ei_class = data[4]
    if expected_arch == "armv7":
        assert ei_class == 1, f"[{label}] Expected ELF32 for armv7, got class {ei_class}"
        e_machine = struct.unpack("<H", data[18:20])[0]
        assert e_machine == 40, f"[{label}] Expected EM_ARM (40), got {e_machine}"
        e_phoff, _, _, e_phentsize, e_phnum = struct.unpack("<IIIHH", data[28:44])
    else:
        assert ei_class == 2, f"[{label}] Expected ELF64, got class {ei_class}"
        e_machine = struct.unpack("<H", data[18:20])[0]
        want_m = 62 if expected_arch == "amd64" else 183
        assert e_machine == want_m, f"[{label}] Expected ELF machine {want_m} ({expected_arch}), got {e_machine}"
        e_phoff = struct.unpack("<Q", data[32:40])[0]
        e_phentsize, e_phnum = struct.unpack("<HH", data[54:58])

    if require_static_no_interp:
        for idx in range(e_phnum):
            off = e_phoff + idx * e_phentsize
            p_type = struct.unpack("<I", data[off : off + 4])[0]
            assert p_type != 3, f"[{label}] Found PT_INTERP dynamic linker segment — static CLI leaked CGo!"


ALLOWED_WIN_SYSTEM_DLLS = {
    "kernel32.dll", "user32.dll", "gdi32.dll", "shell32.dll", "ole32.dll",
    "advapi32.dll", "comdlg32.dll", "shlwapi.dll", "ws2_32.dll", "winmm.dll",
    "ntdll.dll", "bcryptprimitives.dll", "crypt32.dll", "secur32.dll",
    "iphlpapi.dll", "dnsapi.dll", "uxtheme.dll", "dwmapi.dll", "oleaut32.dll",
}


def verify_pe_header(data: bytes, expected_arch: str, expected_subsystem: int, label: str) -> set[str]:
    assert data[:2] == b"MZ", f"[{label}] Missing MZ DOS header"
    pe_off = struct.unpack("<I", data[0x3C:0x40])[0]
    assert data[pe_off : pe_off + 4] == b"PE\x00\x00", f"[{label}] Missing PE\\0\\0 signature"
    machine, num_sections = struct.unpack("<HH", data[pe_off + 4 : pe_off + 8])
    opt_hdr_size = struct.unpack("<H", data[pe_off + 20 : pe_off + 22])[0]
    want_machine = 0x8664 if expected_arch in ("amd64", "x64") else 0xAA64
    assert machine == want_machine, f"[{label}] Expected PE machine 0x{want_machine:04x}, got 0x{machine:04x}"

    opt_off = pe_off + 24
    opt_magic = struct.unpack("<H", data[opt_off : opt_off + 2])[0]
    assert opt_magic == 0x20B, f"[{label}] Expected PE32+ magic 0x20B, got 0x{opt_magic:04x}"
    subsystem = struct.unpack("<H", data[opt_off + 68 : opt_off + 70])[0]
    assert subsystem == expected_subsystem, (
        f"[{label}] Expected PE Subsystem {expected_subsystem} "
        f"({'WINDOWS_GUI' if expected_subsystem == 2 else 'WINDOWS_CUI'}), got {subsystem}"
    )

    # Parse PE Import Directory Table (DataDirectory[1] at opt_off + 120 in PE32+) to inspect imported DLL names
    imp_rva, imp_size = struct.unpack("<II", data[opt_off + 120 : opt_off + 128])
    sections: list[tuple[int, int, int]] = []
    sec_table_off = opt_off + opt_hdr_size
    for i in range(num_sections):
        sh = data[sec_table_off + i * 40 : sec_table_off + (i + 1) * 40]
        vsize, vrva, raw_size, raw_ptr = struct.unpack("<IIII", sh[8:24])
        sections.append((vrva, max(vsize, raw_size), raw_ptr))

    def rva_to_off(rva: int) -> int | None:
        for vrva, span, raw_ptr in sections:
            if vrva <= rva < vrva + span:
                return raw_ptr + (rva - vrva)
        return None

    imported_dlls: set[str] = set()
    if imp_rva and imp_size:
        pos = rva_to_off(imp_rva)
        while pos is not None and pos + 20 <= len(data):
            ilt, ts, fwd, name_rva, iat = struct.unpack("<IIIII", data[pos : pos + 20])
            if ilt == 0 and name_rva == 0 and iat == 0:
                break
            noff = rva_to_off(name_rva)
            if noff is not None:
                end = data.find(b"\x00", noff)
                if end > noff:
                    imported_dlls.add(data[noff:end].decode("ascii", "ignore").lower())
            pos += 20

    unexpected = imported_dlls - ALLOWED_WIN_SYSTEM_DLLS
    assert not unexpected, f"[{label}] Unexpected external Windows DLL dependencies: {unexpected}"
    return imported_dlls


# ---------------------------------------------------------------------------
# A1..A7: Static CLI Archives + Host Unpacked Boot + Security CUJs
# ---------------------------------------------------------------------------

CLI_SPECS = [
    ("darwin_arm64", "tar.gz", "silo", "macho", "arm64"),
    ("darwin_amd64", "tar.gz", "silo", "macho", "amd64"),
    ("linux_amd64", "tar.gz", "silo", "elf", "amd64"),
    ("linux_arm64", "tar.gz", "silo", "elf", "arm64"),
    ("linux_armv7", "tar.gz", "silo", "elf", "armv7"),
    ("windows_amd64", "zip", "silo.exe", "pe", "amd64"),
    ("windows_arm64", "zip", "silo.exe", "pe", "arm64"),
]


def build_cli_release_python(cli_dir: pathlib.Path, version: str) -> None:
    """Cross-compiles all 7 static CLI archives + SHA256SUMS + store manifests natively in Python (for Windows hosts)."""
    cli_dir.mkdir(parents=True, exist_ok=True)
    targets = [
        ("darwin", "arm64", "", "darwin_arm64", "tar.gz", "silo"),
        ("darwin", "amd64", "", "darwin_amd64", "tar.gz", "silo"),
        ("linux", "amd64", "", "linux_amd64", "tar.gz", "silo"),
        ("linux", "arm64", "", "linux_arm64", "tar.gz", "silo"),
        ("linux", "arm", "7", "linux_armv7", "tar.gz", "silo"),
        ("windows", "amd64", "", "windows_amd64", "zip", "silo.exe"),
        ("windows", "arm64", "", "windows_arm64", "zip", "silo.exe"),
    ]
    sums: list[str] = []
    with tempfile.TemporaryDirectory(prefix="silo-win-cli-") as stg_tmp:
        stg_root = pathlib.Path(stg_tmp)
        for goos, goarch, goarm, label, ext, bin_name in targets:
            pkg_name = f"silo_{version}_{label}"
            stage_dir = stg_root / pkg_name
            stage_dir.mkdir(parents=True, exist_ok=True)
            bin_out = stage_dir / bin_name

            env = os.environ.copy()
            env["CGO_ENABLED"] = "0"
            env["GOOS"] = goos
            env["GOARCH"] = goarch
            if goarm:
                env["GOARM"] = goarm
            else:
                env.pop("GOARM", None)

            subprocess.run(
                [
                    "go", "build", "-trimpath",
                    f"-ldflags=-s -w -buildid= -X github.com/Attumm/silo/internal/config.buildVersion={version}",
                    "-o", str(bin_out), "./cmd/silo",
                ],
                cwd=str(ROOT),
                env=env,
                check=True,
            )
            shutil.copy2(ROOT / "LICENSE", stage_dir / "LICENSE")
            shutil.copy2(ROOT / "README.md", stage_dir / "README.md")

            archive_path = cli_dir / f"{pkg_name}.{ext}"
            if ext == "tar.gz":
                with tarfile.open(archive_path, "w:gz") as tf:
                    for fname in (bin_name, "LICENSE", "README.md"):
                        fp = stage_dir / fname
                        ti = tarfile.TarInfo(name=fname)
                        ti.size = fp.stat().st_size
                        ti.mtime = 1767225600
                        ti.mode = 0o755 if fname == bin_name else 0o644
                        with open(fp, "rb") as fobj:
                            tf.addfile(ti, fobj)
            else:
                with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
                    for fname in (bin_name, "LICENSE", "README.md"):
                        fp = stage_dir / fname
                        zi = zipfile.ZipInfo(fname, date_time=(2026, 1, 1, 0, 0, 0))
                        zi.compress_type = zipfile.ZIP_DEFLATED
                        zi.external_attr = (0o755 if fname.endswith(".exe") else 0o644) << 16
                        zf.writestr(zi, fp.read_bytes())

            digest = hashlib.sha256(archive_path.read_bytes()).hexdigest()
            sums.append(f"{digest}  {archive_path.name}")

    sums_path = cli_dir / "SHA256SUMS"
    sums_path.write_text("\n".join(sorted(sums, key=lambda s: s.split()[1])) + "\n", encoding="utf-8")
    subprocess.run(
        [sys.executable, str(ROOT / "scripts" / "render_store_manifests.py"), version, str(sums_path), str(cli_dir / "stores")],
        cwd=str(ROOT),
        check=True,
    )


def verify_cli_archives(cli_dir: pathlib.Path, version: str) -> None:
    banner(f"A1..A7: Verifying 7 Cross-OS Static CLI Archives (v{version})")
    host_sys = platform.system().lower()
    host_mach = platform.machine().lower()
    host_arch = "arm64" if host_mach in ("arm64", "aarch64") else "amd64"
    host_label = f"{'darwin' if host_sys == 'darwin' else ('windows' if host_sys == 'windows' else 'linux')}_{host_arch}"

    host_extracted_bin: pathlib.Path | None = None
    extract_tmp = pathlib.Path(tempfile.mkdtemp(prefix="silo-cli-unpack-"))
    try:
        for label, ext, bin_name, fmt, arch in CLI_SPECS:
            pkg = cli_dir / f"silo_{version}_{label}.{ext}"
            assert pkg.is_file(), f"Missing CLI archive: {pkg}"
            size_mb = pkg.stat().st_size / (1024 * 1024)
            assert 0.5 < size_mb < 12.0, f"Unexpected CLI archive size for {pkg.name}: {size_mb:.2f} MB"

            if ext == "tar.gz":
                with tarfile.open(pkg, "r:gz") as tf:
                    names = set(tf.getnames())
                    assert names == {bin_name, "LICENSE", "README.md"}, f"Unexpected tar members in {pkg.name}: {names}"
                    bin_bytes = tf.extractfile(bin_name).read()
                    if label == host_label:
                        tf.extractall(extract_tmp, filter="data")
                        host_extracted_bin = extract_tmp / bin_name
                        host_extracted_bin.chmod(0o755)
            else:
                with zipfile.ZipFile(pkg, "r") as zf:
                    names = set(zf.namelist())
                    assert names == {bin_name, "LICENSE", "README.md"}, f"Unexpected zip members in {pkg.name}: {names}"
                    bin_bytes = zf.read(bin_name)
                    if label == host_label:
                        zf.extractall(extract_tmp)
                        host_extracted_bin = extract_tmp / bin_name

            if fmt == "macho":
                verify_macho_header(bin_bytes, arch, pkg.name)
            elif fmt == "elf":
                verify_elf_header(bin_bytes, arch, require_static_no_interp=True, label=pkg.name)
            elif fmt == "pe":
                verify_pe_header(bin_bytes, arch, expected_subsystem=3, label=pkg.name)
            print(f"  [OK] {pkg.name:40s} ({size_mb:.2f} MB, header & 0-CGo static verified)")

        # Live runtime execution of unpacked host CLI archive from /tmp outside repo directory!
        assert host_extracted_bin and host_extracted_bin.is_file(), f"Host archive {host_label} was not extracted"
        if host_sys == "darwin" and shutil.which("otool"):
            ot = subprocess.run(["otool", "-L", str(host_extracted_bin)], capture_output=True, text=True, check=True).stdout
            non_sys = [ln.strip() for ln in ot.splitlines()[1:] if not ln.strip().startswith(("/usr/lib/", "/System/Library/"))]
            assert not non_sys, f"Unexpected non-system dylibs in static macOS CLI: {non_sys}"

        banner_out = subprocess.run(
            [str(host_extracted_bin), "-version"],
            cwd=tempfile.gettempdir(),
            capture_output=True,
            text=True,
            check=True,
        ).stdout.strip()
        assert f"silo v{version}" in banner_out, f"Expected 'silo v{version}' in -version, got '{banner_out}'"

        # Boot unpacked host binary from /tmp and verify all 6 embedded Web UIs + desktop API isolation
        with tempfile.TemporaryDirectory(prefix="silo-cli-web-") as data_tmp:
            (pathlib.Path(data_tmp) / "hello.txt").write_text("from-unpacked-archive", encoding="utf-8")
            port = free_port()
            base_url = f"http://127.0.0.1:{port}"
            proc = subprocess.Popen(
                [str(host_extracted_bin), f"-base={data_tmp}", f"-host=127.0.0.1:{port}"],
                cwd=tempfile.gettempdir(),
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
            )
            try:
                deadline = time.monotonic() + 8.0
                while time.monotonic() < deadline:
                    st_h, raw_h = http_get(f"{base_url}/health")
                    if st_h == 200 and int(json.loads(raw_h.decode("utf-8")).get("lastCycle", 0)) > 0:
                        break
                    time.sleep(0.05)
                for route in ("/", "/modern/", "/themeforest/", "/codrops/", "/classic/", "/legacy/"):
                    st, body = http_get(f"{base_url}{route}")
                    assert st == 200 and len(body) > 20, f"Unpacked CLI failed on {route}: HTTP {st}"
                st_cy, cy_body = http_get(f"{base_url}/cycle/")
                assert st_cy == 200 and int(json.loads(cy_body.decode("utf-8"))) > 0, f"Unpacked CLI failed on /cycle/: {st_cy} {cy_body!r}"
                assert http_get(f"{base_url}/api/desktop/status")[0] == 404
                assert http_get(f"{base_url}/api/desktop/ping")[0] == 404
                if (ROOT / "cmd" / "silo").is_dir():
                    assert http_get(f"{base_url}/desktop/")[0] == 404, "cmd/silo leaked /desktop/ static assets!"
                print(f"  [OK] Unpacked {host_label} binary booted from /tmp: -version='{banner_out}', all 6 Web UIs 200")
            finally:
                proc.terminate()
                proc.wait(timeout=5)
                if proc.stdout:
                    proc.stdout.close()

        # Run full black-box Security, Lifecycle & Standalone Mode CUJs against unpacked host binary!
        if host_sys != "windows" or shutil.which("openssl"):
            subprocess.run(
                [sys.executable, str(ROOT / "docker-test" / "security_cuj.py"), "--bin", str(host_extracted_bin)],
                cwd=tempfile.gettempdir(),
                check=True,
            )
    finally:
        shutil.rmtree(extract_tmp, ignore_errors=True)


# ---------------------------------------------------------------------------
# A8..A15: Native Desktop Packages (.dmg, .exe, .deb, .AppImage)
# ---------------------------------------------------------------------------

def _use_live_native_window() -> bool:
    """Enable real native OS GUI window & embedded WebView execution by default in CI or when SILO_DESKTOP_LIVE_WINDOW=1."""
    if os.environ.get("SILO_DESKTOP_HEADLESS") == "1":
        return False
    return os.environ.get("SILO_DESKTOP_LIVE_WINDOW") == "1" or bool(os.environ.get("GITHUB_ACTIONS") or os.environ.get("CI"))


def _wait_for_embedded_webview_activity(
    control_url: str,
    hdr: dict[str, str],
    label: str,
    expected_engine: str,
    cfg_dir: pathlib.Path | None = None,
    timeout_sec: float = 25.0,
) -> dict:
    """Polls /api/desktop/status until the real embedded OS WebView (WKWebView / WebView2 / WebKit2GTK) loads index.html + app.js and calls /api/desktop/status."""
    deadline = time.monotonic() + timeout_sec
    last_obj: dict = {}
    while time.monotonic() < deadline:
        st_s, raw_s = http_get(f"{control_url}/api/desktop/status", headers=hdr)
        if st_s == 200:
            last_obj = json.loads(raw_s.decode("utf-8"))
            assert last_obj.get("uiMode") == "native-webview", (
                f"[{label}] Expected uiMode=='native-webview' (not headless!), got {last_obj.get('uiMode')!r}"
            )
            if last_obj.get("webViewSessionActive") is True and int(last_obj.get("uiClientRequests", 0)) >= 2:
                ua = str(last_obj.get("lastUiUserAgent", ""))
                assert expected_engine.lower() in ua.lower(), (
                    f"[{label}] Embedded WebView User-Agent {ua!r} did not match expected engine {expected_engine!r}"
                )
                return last_obj
        time.sleep(0.2)
    wv_err = ""
    if cfg_dir and (cfg_dir / "webview2-error.txt").is_file():
        wv_err = f", webview2-error.txt={ (cfg_dir / 'webview2-error.txt').read_text(encoding='utf-8', errors='replace')!r}"
    raise AssertionError(
        f"[{label}] Real native embedded WebView ({expected_engine}) never loaded UI or executed JS within {timeout_sec}s! "
        f"Last /api/desktop/status: uiMode={last_obj.get('uiMode')!r}, "
        f"webViewSessionActive={last_obj.get('webViewSessionActive')!r}, "
        f"uiClientRequests={last_obj.get('uiClientRequests')!r}, "
        f"lastUiUserAgent={last_obj.get('lastUiUserAgent')!r}{wv_err}"
    )


def run_macos_launchservices_open_test(app_bundle: pathlib.Path, version: str, label: str, arch_flag: str | None = None) -> None:
    """Installs Silo.app and launches it through real macOS LaunchServices (`/usr/bin/open -n`), proving real WKWebView execution when live window mode is active."""
    live_gui = _use_live_native_window()
    with tempfile.TemporaryDirectory(prefix="silo-ls-open-") as tmp:
        root = pathlib.Path(tmp)
        cfg_dir = root / "cfg"
        data_dir = root / "Data"
        cfg_dir.mkdir()
        data_dir.mkdir()
        (data_dir / "installed_ok.txt").write_text("launchservices-ok", encoding="utf-8")

        port = free_port()
        (cfg_dir / "desktop.json").write_text(
            json.dumps({"baseDir": str(data_dir), "port": port, "autoStart": True}),
            encoding="utf-8",
        )
        open_cmd = ["/usr/bin/open", "-n", "-g", "-j"]
        if arch_flag:
            open_cmd.extend(["--arch", arch_flag])
        open_cmd.extend([
            "--env", f"SILO_DESKTOP_CONFIG_DIR={cfg_dir}",
            "--env", "SILO_DESKTOP_BACKGROUND=1",
            "--env", "SILO_DESKTOP_NO_MODAL_ERR=1",
        ])
        if not live_gui:
            open_cmd.extend(["--env", "SILO_DESKTOP_HEADLESS=1"])
        open_cmd.append(str(app_bundle))

        res = subprocess.run(open_cmd, capture_output=True, text=True)
        assert res.returncode == 0, (
            f"[{label}] macOS LaunchServices `open` rejected {app_bundle} (rc={res.returncode}):\n{res.stdout}\n{res.stderr}"
        )

        launched_pid: int | None = None
        try:
            inst_file = cfg_dir / "desktop-instance.json"
            deadline = time.monotonic() + 15.0
            rec = None
            while time.monotonic() < deadline:
                if inst_file.is_file():
                    try:
                        cand = json.loads(inst_file.read_text(encoding="utf-8"))
                        if http_get(f"{cand['controlUrl']}/api/desktop/ping")[0] == 200:
                            rec = cand
                            launched_pid = int(cand["pid"])
                            break
                    except Exception:
                        pass
                time.sleep(0.15)
            assert rec is not None, f"[{label}] LaunchServices-opened Silo.app never created desktop-instance.json"

            token = rec["launchUrl"].split("token=", 1)[1]
            hdr = {"X-Silo-Desktop-Token": token, "Content-Type": "application/json"}
            st_s, raw_s = http_get(f"{rec['controlUrl']}/api/desktop/status", headers=hdr)
            assert st_s == 200
            st_obj = json.loads(raw_s.decode("utf-8"))
            assert st_obj["version"] == version and st_obj["running"] is True
            if live_gui:
                st_obj = _wait_for_embedded_webview_activity(rec["controlUrl"], hdr, label, expected_engine="AppleWebKit", cfg_dir=cfg_dir)
            assert b"installed_ok.txt" in http_get(f"http://127.0.0.1:{port}/list/")[1]

            assert http_get(f"{rec['controlUrl']}/api/desktop/quit", headers=hdr, method="POST")[0] == 200
            exit_deadline = time.monotonic() + 10.0
            while launched_pid and time.monotonic() < exit_deadline:
                try:
                    os.kill(launched_pid, 0)
                except ProcessLookupError:
                    launched_pid = None
                    break
                time.sleep(0.1)
            assert launched_pid is None, f"[{label}] Silo.app PID did not exit cleanly after /api/desktop/quit"
            mode_note = f"real Cocoa + WKWebView ({st_obj.get('uiClientRequests')} UI reqs, UA={st_obj.get('lastUiUserAgent', '')[:42]}...)" if live_gui else "headless"
            print(f"  [OK] [{label}] macOS LaunchServices `open -n Silo.app` install & live boot verified ({mode_note})")
        finally:
            if launched_pid:
                try:
                    os.kill(launched_pid, 9)
                except ProcessLookupError:
                    pass


def run_desktop_gui_or_headless_smoke(bin_path: pathlib.Path, version: str, label: str, cmd_prefix: list[str] | None = None) -> None:
    """Boots a native Desktop binary (macOS Silo.app or Windows .exe) in-process, proves real embedded WebView execution in CI/live mode, and tests folder hot-swap, toggles, QR SVG & quit."""
    live_gui = _use_live_native_window()
    expected_engine = "Edg/" if platform.system() == "Windows" else "AppleWebKit"
    tmp = tempfile.mkdtemp(prefix="silo-desk-smoke-")
    try:
        root = pathlib.Path(tmp)
        cfg_dir = root / "cfg"
        dir_a = root / "DirA"
        dir_b = root / "DirB"
        cfg_dir.mkdir()
        dir_a.mkdir()
        dir_b.mkdir()
        (dir_a / "only_a.txt").write_text("a", encoding="utf-8")
        (dir_b / "only_b.txt").write_text("b", encoding="utf-8")

        port = free_port()
        (cfg_dir / "desktop.json").write_text(
            json.dumps({"baseDir": str(dir_a), "port": port, "autoStart": True, "webdav": False}),
            encoding="utf-8",
        )
        env = os.environ.copy()
        env["SILO_DESKTOP_CONFIG_DIR"] = str(cfg_dir)
        env["SILO_DESKTOP_BACKGROUND"] = "1"
        env["SILO_DESKTOP_NO_MODAL_ERR"] = "1"
        if live_gui:
            env.pop("SILO_DESKTOP_HEADLESS", None)
            if platform.system() == "Windows" and not env.get("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"):
                env["WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"] = "--no-sandbox --disable-gpu"
        else:
            env["SILO_DESKTOP_HEADLESS"] = "1"

        cmd = [*(cmd_prefix or []), str(bin_path)]
        proc = subprocess.Popen(
            cmd,
            env=env,
            cwd=tempfile.gettempdir(),
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        try:
            inst_file = cfg_dir / "desktop-instance.json"
            deadline = time.monotonic() + 15.0
            rec = None
            while time.monotonic() < deadline:
                if proc.poll() is not None:
                    out = proc.stdout.read().decode("utf-8", "replace") if proc.stdout else ""
                    raise RuntimeError(f"[{label}] Desktop binary exited early ({proc.returncode}):\n{out}")
                if inst_file.is_file():
                    try:
                        cand = json.loads(inst_file.read_text(encoding="utf-8"))
                        if http_get(f"{cand['controlUrl']}/api/desktop/ping")[0] == 200:
                            rec = cand
                            break
                    except Exception:
                        pass
                time.sleep(0.15)
            assert rec is not None, f"[{label}] Timed out waiting for desktop-instance.json"

            token = rec["launchUrl"].split("token=", 1)[1]
            hdr = {"X-Silo-Desktop-Token": token, "Content-Type": "application/json"}

            # 1. Verify status, version, single PID & embedded control UI assets (do NOT pass session cookie here so uiClientRequests strictly measures real embedded WebView traffic!)
            st_ui, ui_html = http_get(rec["launchUrl"])
            assert st_ui == 200 and b"capWebDAV" in ui_html, f"[{label}] Desktop wrapper HTML missing controls"

            st_s, raw_s = http_get(f"{rec['controlUrl']}/api/desktop/status", headers=hdr)
            assert st_s == 200
            st_obj = json.loads(raw_s.decode("utf-8"))
            assert st_obj["version"] == version, f"[{label}] Expected version '{version}', got '{st_obj['version']}'"
            assert st_obj["inProcess"] is True and st_obj["running"] is True and st_obj["pid"] == proc.pid
            if live_gui:
                st_obj = _wait_for_embedded_webview_activity(rec["controlUrl"], hdr, label, expected_engine=expected_engine, cfg_dir=cfg_dir)

            # 2. Hot-swap folder DirA -> DirB & enable WebDAV in the exact same PID
            assert b"only_a.txt" in http_get(f"http://127.0.0.1:{port}/list/")[1]
            assert http_get(f"http://127.0.0.1:{port}/webdav/", method="OPTIONS")[0] == 404

            new_cfg = dict(st_obj["config"])
            new_cfg["baseDir"] = str(dir_b)
            new_cfg["webdav"] = True
            new_cfg["restart"] = True
            st_ap, raw_ap = http_get(
                f"{rec['controlUrl']}/api/desktop/apply",
                headers=hdr,
                method="POST",
                body=json.dumps(new_cfg).encode("utf-8"),
            )
            assert st_ap == 200, f"[{label}] /api/desktop/apply failed: {st_ap} {raw_ap!r}"
            ap_obj = json.loads(raw_ap.decode("utf-8"))
            assert ap_obj["pid"] == proc.pid, f"[{label}] PID changed across hot-reconfig!"

            deadline = time.monotonic() + 6.0
            while time.monotonic() < deadline:
                if b"only_b.txt" in http_get(f"http://127.0.0.1:{port}/list/")[1] and http_get(f"http://127.0.0.1:{port}/webdav/", method="OPTIONS")[0] == 200:
                    break
                time.sleep(0.1)
            assert b"only_b.txt" in http_get(f"http://127.0.0.1:{port}/list/")[1]
            assert http_get(f"http://127.0.0.1:{port}/webdav/", method="OPTIONS")[0] == 200

            # 3. Verify ISO/IEC 18004 QR SVG endpoint
            st_qr, raw_qr = http_get(f"{rec['controlUrl']}/api/desktop/qr.svg", headers=hdr)
            assert st_qr == 200 and b"<svg" in raw_qr and b"<path" in raw_qr

            # 4. Clean quit
            assert http_get(f"{rec['controlUrl']}/api/desktop/quit", headers=hdr, method="POST")[0] == 200
            assert proc.wait(timeout=10) == 0
            mode_note = f"uiMode=native-webview, {st_obj.get('uiClientRequests')} WebView UI reqs" if live_gui else "uiMode=headless"
            print(f"  [OK] [{label}] Live boot ({mode_note}), version='{version}', DirA->DirB hot-swap in PID {proc.pid}, WebDAV toggle, QR SVG & quit passed")
        finally:
            if proc.poll() is None:
                if platform.system() == "Windows":
                    subprocess.run(["taskkill", "/F", "/T", "/PID", str(proc.pid)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                else:
                    proc.kill()
                proc.wait(timeout=5)
            if proc.stdout:
                proc.stdout.close()
    finally:
        for _ in range(10):
            try:
                shutil.rmtree(tmp)
                break
            except PermissionError:
                time.sleep(0.3)
        else:
            shutil.rmtree(tmp, ignore_errors=True)


def verify_desktop_artifacts(desk_dir: pathlib.Path, version: str, skip_docker: bool) -> None:
    banner(f"A8..A15: Verifying Native Desktop Installers (.dmg, .exe, .deb, .AppImage) (v{version})")

    # 1. Windows .exe (A10 & A11 — cross-compiled on ALL hosts!)
    for arch, label in (("amd64", "x64"), ("arm64", "arm64")):
        exe_path = desk_dir / f"Silo-{version}-Windows-{label}.exe"
        assert exe_path.is_file(), f"Missing Windows Desktop installer: {exe_path}"
        mb = exe_path.stat().st_size / (1024 * 1024)
        assert 2.0 < mb < 15.0, f"Unexpected Windows .exe size: {mb:.2f} MB"
        dlls = verify_pe_header(exe_path.read_bytes(), arch, expected_subsystem=2, label=exe_path.name)
        print(f"  [OK] {exe_path.name:40s} ({mb:.2f} MB, PE32+ WINDOWS_GUI==2, DLLs={sorted(dlls)})")

    if platform.system() == "Windows":
        win_arch = "arm64" if platform.machine().lower() in ("arm64", "aarch64") else "x64"
        run_desktop_gui_or_headless_smoke(desk_dir / f"Silo-{version}-Windows-{win_arch}.exe", version, f"Windows-{win_arch}.exe")

    # 2. macOS .dmg (A8 & A9 — built on Darwin)
    if platform.system() == "Darwin":
        host_arch = "arm64" if platform.machine().lower() in ("arm64", "aarch64") else "amd64"
        has_rosetta = (
            host_arch == "arm64"
            and shutil.which("arch") is not None
            and subprocess.run(["arch", "-x86_64", "/usr/bin/true"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0
        )
        for arch in ("arm64", "amd64"):
            dmg_path = desk_dir / f"Silo-{version}-macOS-{arch}.dmg"
            assert dmg_path.is_file(), f"Missing macOS .dmg: {dmg_path}"
            mb = dmg_path.stat().st_size / (1024 * 1024)
            assert 1.5 < mb < 12.0, f"Unexpected .dmg size: {mb:.2f} MB"

            mnt_dir = pathlib.Path(tempfile.mkdtemp(prefix=f"silo-dmg-{arch}-"))
            try:
                subprocess.run(
                    ["hdiutil", "attach", "-readonly", "-nobrowse", "-mountpoint", str(mnt_dir), str(dmg_path)],
                    check=True,
                    stdout=subprocess.DEVNULL,
                )
                app_dir = mnt_dir / "Silo.app"
                assert app_dir.is_dir() and (mnt_dir / "Applications").is_symlink(), f"Malformed .dmg layout in {dmg_path.name}"
                plist = plistlib.loads((app_dir / "Contents" / "Info.plist").read_bytes())
                want_short_ver = (
                    version.split("-")[0]
                    if version and version[0].isdigit()
                    else (ROOT / "VERSION").read_text(encoding="utf-8").strip().lstrip("v").split("-")[0]
                )
                assert plist.get("CFBundleVersion") == version and plist.get("CFBundleShortVersionString") == want_short_ver, (
                    f"Info.plist version mismatch: {plist}"
                )
                assert (app_dir / "Contents" / "Resources" / "AppIcon.icns").is_file()

                macho_bin = app_dir / "Contents" / "MacOS" / "Silo"
                minos_ver = verify_macho_header(macho_bin.read_bytes(), arch, dmg_path.name)
                subprocess.run(["codesign", "--verify", "--deep", "--strict", str(app_dir)], check=True)
                ot = subprocess.run(["otool", "-L", str(macho_bin)], capture_output=True, text=True, check=True).stdout
                assert "WebKit.framework" in ot and "Cocoa.framework" in ot, f"Missing WebKit/Cocoa in {dmg_path.name}:\n{ot}"
                print(
                    f"  [OK] {dmg_path.name:40s} ({mb:.2f} MB, minos={minos_ver[0]}.{minos_ver[1]}, "
                    f"codesign strict, WebKit+Cocoa, Info.plist=={version})"
                )

                can_exec_arch = (arch == host_arch) or (arch == "amd64" and has_rosetta)
                if can_exec_arch:
                    arch_flag = "x86_64" if (arch == "amd64" and host_arch == "arm64") else None
                    cmd_prefix = ["arch", "-x86_64"] if arch_flag else None
                    with tempfile.TemporaryDirectory(prefix="silo-app-copy-") as app_tmp:
                        install_apps = pathlib.Path(app_tmp) / "Applications"
                        install_apps.mkdir(parents=True, exist_ok=True)
                        copied_app = install_apps / "Silo.app"
                        shutil.copytree(app_dir, copied_app, symlinks=True)
                        run_macos_launchservices_open_test(copied_app, version, dmg_path.name, arch_flag=arch_flag)
                        run_desktop_gui_or_headless_smoke(
                            copied_app / "Contents" / "MacOS" / "Silo",
                            version,
                            dmg_path.name,
                            cmd_prefix=cmd_prefix,
                        )
                        if arch == host_arch:
                            # Also verify scripts/install.sh --desktop on a browser-quarantined .dmg copy:
                            # proves SHA-256 verification, codesign check, quarantine removal, and LaunchServices boot!
                            rel_stage = pathlib.Path(app_tmp) / "quarantined-release"
                            app_dest_dir = pathlib.Path(app_tmp) / "InstalledApps"
                            rel_stage.mkdir(parents=True, exist_ok=True)
                            q_dmg = rel_stage / dmg_path.name
                            shutil.copy2(dmg_path, q_dmg)
                            q_sha = hashlib.sha256(q_dmg.read_bytes()).hexdigest()
                            (rel_stage / "SHA256SUMS").write_text(f"{q_sha}  {dmg_path.name}\n", encoding="utf-8")
                            if shutil.which("xattr"):
                                subprocess.run(
                                    [
                                        "xattr", "-w", "com.apple.quarantine",
                                        "0081;6b297c46;Chrome;00000000-0000-0000-0000-000000000000",
                                        str(q_dmg),
                                    ],
                                    check=True,
                                )
                            inst_env = os.environ.copy()
                            inst_env["SILO_LOCAL_RELEASE_DIR"] = str(rel_stage)
                            inst_env["SILO_VERSION"] = version
                            inst_env["INSTALL_APP_DIR"] = str(app_dest_dir)
                            subprocess.run(
                                ["sh", str(ROOT / "scripts" / "install.sh"), "--desktop"],
                                cwd=str(ROOT),
                                env=inst_env,
                                check=True,
                            )
                            installed_app = app_dest_dir / "Silo.app"
                            assert installed_app.is_dir(), f"install.sh --desktop did not create {installed_app}"
                            if shutil.which("xattr"):
                                x_out = subprocess.run(
                                    ["xattr", str(installed_app)],
                                    capture_output=True, text=True, check=True,
                                ).stdout
                                assert "com.apple.quarantine" not in x_out, (
                                    f"install.sh --desktop left com.apple.quarantine on {installed_app}: {x_out}"
                                )
                            run_macos_launchservices_open_test(
                                installed_app, version, f"install.sh --desktop ({dmg_path.name})"
                            )
            finally:
                subprocess.run(["hdiutil", "detach", "-force", str(mnt_dir)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                shutil.rmtree(mnt_dir, ignore_errors=True)

    # 3. Linux .deb & Type-2 .AppImage (A12..A15 — built on Linux or macOS+Docker)
    has_linux_pkgs = (desk_dir / f"silo-desktop_{version}_amd64.deb").is_file()
    if platform.system() == "Linux" or (not skip_docker and shutil.which("docker")):
        assert has_linux_pkgs, f"Expected Linux .deb/.AppImage packages in {desk_dir}"

    if has_linux_pkgs:
        for deb_arch, app_arch in (("amd64", "x86_64"), ("arm64", "aarch64")):
            deb_p = desk_dir / f"silo-desktop_{version}_{deb_arch}.deb"
            app_p = desk_dir / f"Silo-{version}-Linux-{app_arch}.AppImage"
            assert deb_p.is_file() and app_p.is_file(), f"Missing Linux package for {deb_arch}"

            # Structural .deb ar + control + ELF64 check
            deb_raw = deb_p.read_bytes()
            assert deb_raw.startswith(b"!<arch>\ndebian-binary"), f"Invalid .deb ar header in {deb_p.name}"
            assert b"Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37" in extract_deb_member(deb_raw, "control.tar.gz", "./control")
            elf_bin = extract_deb_member(deb_raw, "data.tar.gz", "./usr/bin/silo-desktop")
            verify_elf_header(elf_bin, deb_arch, require_static_no_interp=False, label=deb_p.name)

            # Structural AppImage Type-2 ELF64 + AI\x02 + SquashFS superblock check
            # (Ensure +x bit is set even when downloaded via actions/download-artifact)
            if platform.system() != "Windows":
                app_p.chmod(app_p.stat().st_mode | 0o111)
            app_raw = app_p.read_bytes()
            verify_elf_header(app_raw, deb_arch, require_static_no_interp=False, label=app_p.name)
            assert app_raw[8:11] == b"AI\x02", f"Missing AppImage Type-2 AI\\x02 magic in {app_p.name}"
            assert b"hsqs" in app_raw, f"Missing embedded little-endian SquashFS ('hsqs') superblock in {app_p.name}"
            print(f"  [OK] {deb_p.name} + {app_p.name} (ar/Depends, ELF64, AI\\x02 & SquashFS verified)")

        if not skip_docker and shutil.which("docker"):
            banner("Running Live Linux Desktop (.deb + FUSE-free .AppImage) CUJ 1 under Xvfb + WebKit2GTK + Playwright + zbarimg")
            docker_cmd = (
                "apt-get update -qq && "
                "apt-get install -y -qq --no-install-recommends "
                "xvfb x11-utils libgtk-3-0 libwebkit2gtk-4.1-0 zbar-tools squashfs-tools >/dev/null && "
                "pip install -q --no-cache-dir playwright==1.49.1 && "
                f"python3 /repo/docker-test/desktop_e2e.py --dist-dir /dist --version {version}"
            )
            subprocess.run(
                [
                    "docker", "run", "--rm", "--ipc=host",
                    "-v", f"{ROOT}:/repo:ro",
                    "-v", f"{desk_dir}:/dist:ro",
                    "mcr.microsoft.com/playwright/python:v1.49.1-noble",
                    "bash", "-c", docker_cmd,
                ],
                check=True,
            )


def extract_deb_member(deb_bytes: bytes, tar_member_name: str, inner_path: str) -> bytes:
    pos = 8  # skip "!<arch>\n"
    while pos + 60 <= len(deb_bytes):
        hdr = deb_bytes[pos : pos + 60]
        name = hdr[:16].decode("ascii", "ignore").strip().rstrip("/")
        size = int(hdr[48:58].decode("ascii").strip())
        payload = deb_bytes[pos + 60 : pos + 60 + size]
        if name == tar_member_name:
            with tarfile.open(fileobj=io.BytesIO(payload), mode="r:gz") as tf:
                return tf.extractfile(inner_path).read()
        pos += 60 + size + (size % 2)
    raise AssertionError(f"{tar_member_name}:{inner_path} not found in .deb")


# ---------------------------------------------------------------------------
# A16..A19: Production Dockerfiles, `go install`, Checksums, Manifests & Docs
# ---------------------------------------------------------------------------

def verify_production_dockerfiles(version: str) -> None:
    banner(f"A16..A17: Verifying Production Dockerfile & Dockerfile.ffmpeg (v{version})")
    for df, tag, has_ff in (("Dockerfile", "silo-prod-e2e:slim", False), ("Dockerfile.ffmpeg", "silo-prod-e2e:ffmpeg", True)):
        subprocess.run(
            ["docker", "build", "-f", str(ROOT / df), "--build-arg", f"VERSION={version}", "-t", tag, str(ROOT)],
            check=True,
        )
        ver_out = subprocess.run(["docker", "run", "--rm", tag, "-version"], capture_output=True, text=True, check=True).stdout.strip()
        assert f"silo v{version}" in ver_out, f"[{df}] Expected 'silo v{version}', got '{ver_out}'"
        uid_out = subprocess.run(["docker", "run", "--rm", "--entrypoint", "id", tag, "-u"], capture_output=True, text=True, check=True).stdout.strip()
        assert uid_out != "0", f"[{df}] Production container must run as non-root appuser, got uid={uid_out}"
        if has_ff:
            subprocess.run(["docker", "run", "--rm", "--entrypoint", "ffprobe", tag, "-version"], check=True, stdout=subprocess.DEVNULL)

        # Boot container with mounted temp folder and verify /, /modern/, /legacy/
        with tempfile.TemporaryDirectory(prefix="silo-df-e2e-") as tmp:
            os.chmod(tmp, 0o755)
            p = pathlib.Path(tmp) / "probe.txt"
            p.write_text("docker-prod-ok", encoding="utf-8")
            p.chmod(0o644)
            host_port = free_port()
            cid = subprocess.run(
                ["docker", "run", "-d", "--rm", "-p", f"127.0.0.1:{host_port}:8000", "-v", f"{tmp}:/files:ro", tag, "-readonly=true"],
                capture_output=True,
                text=True,
                check=True,
            ).stdout.strip()
            try:
                base_url = f"http://127.0.0.1:{host_port}"
                deadline = time.monotonic() + 10.0
                while time.monotonic() < deadline:
                    try:
                        st_h, raw_h = http_get(f"{base_url}/health")
                        if st_h == 200 and int(json.loads(raw_h.decode("utf-8")).get("lastCycle", 0)) > 0:
                            break
                    except Exception:
                        pass
                    time.sleep(0.1)
                for route in ("/", "/modern/", "/legacy/", "/list/"):
                    st, raw = http_get(f"{base_url}{route}")
                    assert st == 200, f"[{df}] HTTP {st} on {route}"
                    if route == "/list/":
                        assert b"probe.txt" in raw
            finally:
                subprocess.run(["docker", "rm", "-f", cid], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        print(f"  [OK] {df:20s} (-version='{ver_out}', non-root uid={uid_out}, /, /modern/, /legacy/ 200)")


def verify_go_install_standalone() -> None:
    banner("A18: Verifying Standalone `GOPROXY=off CGO_ENABLED=0 go install` Out-of-Tree Boot")
    pkg_target = "./cmd/silo" if (ROOT / "cmd" / "silo").is_dir() else "."
    with tempfile.TemporaryDirectory(prefix="silo-goinstall-") as gobin:
        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        env["GOPROXY"] = "off"
        env["GOBIN"] = gobin
        subprocess.run(["go", "install", pkg_target], cwd=str(ROOT), env=env, check=True)
        exe = pathlib.Path(gobin) / ("silo.exe" if platform.system() == "Windows" else "silo")
        assert exe.is_file(), f"go install {pkg_target} did not produce {exe}"

        ver_out = subprocess.run([str(exe), "-version"], cwd=tempfile.gettempdir(), capture_output=True, text=True, check=True).stdout.strip()
        root_ver = (ROOT / "VERSION").read_text(encoding="utf-8").strip()
        assert f"silo v{root_ver}" in ver_out, f"go install binary missing embedded VERSION '{root_ver}': got '{ver_out}'"
        print(f"  [OK] `go install {pkg_target}` offline build & out-of-tree -version='{ver_out}' verified")


def verify_manifests_and_docs_parity(cli_dir: pathlib.Path, version: str, combined_dir: pathlib.Path | None = None) -> None:
    banner(f"A19: Verifying SHA256SUMS, Homebrew/Scoop Manifests, Hugo Docs & docs.js Filename Parity (v{version})")
    sums_dir = combined_dir if combined_dir else cli_dir
    sums_file = sums_dir / "SHA256SUMS"
    assert sums_file.is_file(), f"Missing SHA256SUMS in {sums_dir}"

    recorded: dict[str, str] = {}
    for line in sums_file.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line:
            continue
        digest, fname = line.split(None, 1)
        fname = fname.lstrip("*")
        fpath = sums_dir / fname
        assert fpath.is_file(), f"SHA256SUMS entry {fname} missing on disk in {sums_dir}"
        actual = hashlib.sha256(fpath.read_bytes()).hexdigest()
        assert actual == digest, f"SHA256 mismatch for {fname}: expected {digest}, got {actual}"
        recorded[fname] = digest

    expected_cli = {f"silo_{version}_{spec[0]}.{spec[1]}" for spec in CLI_SPECS}
    expected_desk = {
        f"Silo-{version}-macOS-arm64.dmg",
        f"Silo-{version}-macOS-amd64.dmg",
        f"Silo-{version}-Windows-x64.exe",
        f"Silo-{version}-Windows-arm64.exe",
        f"silo-desktop_{version}_amd64.deb",
        f"silo-desktop_{version}_arm64.deb",
        f"Silo-{version}-Linux-x86_64.AppImage",
        f"Silo-{version}-Linux-aarch64.AppImage",
    }
    assert expected_cli.issubset(recorded.keys()), f"Missing CLI archives in SHA256SUMS: {expected_cli - recorded.keys()}"
    if combined_dir:
        assert set(recorded.keys()) == (expected_cli | expected_desk), (
            f"Combined 15-asset SHA256SUMS mismatch: got {sorted(recorded.keys())}"
        )
        with tempfile.TemporaryDirectory(prefix="silo-full-stores-") as full_st:
            subprocess.run(
                [sys.executable, str(ROOT / "scripts" / "render_store_manifests.py"), version, str(combined_dir / "SHA256SUMS"), full_st],
                cwd=str(ROOT),
                check=True,
            )
            cask_rb = pathlib.Path(full_st) / "homebrew" / "Casks" / "silo.rb"
            assert cask_rb.is_file(), "Expected render_store_manifests.py to render Casks/silo.rb from 15-asset SHA256SUMS"
            cask_txt = cask_rb.read_text(encoding="utf-8")
            assert recorded[f"Silo-{version}-macOS-arm64.dmg"] in cask_txt
            assert recorded[f"Silo-{version}-macOS-amd64.dmg"] in cask_txt
            if shutil.which("ruby"):
                subprocess.run(["ruby", "-c", str(cask_rb)], check=True, stdout=subprocess.DEVNULL)

    # Validate Homebrew & Scoop manifests
    stores_dir = cli_dir / "stores"
    if stores_dir.is_dir():
        rb_files = list(stores_dir.rglob("*.rb"))
        json_files = list(stores_dir.rglob("*.json"))
        assert rb_files and json_files, f"Missing .rb or .json manifests in {stores_dir}"
        for rb in rb_files:
            txt = rb.read_text(encoding="utf-8")
            if rb.parent.name == "Casks":
                assert recorded[f"Silo-{version}-macOS-arm64.dmg"] in txt
                assert recorded[f"Silo-{version}-macOS-amd64.dmg"] in txt
            else:
                assert recorded[f"silo_{version}_darwin_arm64.tar.gz"] in txt
            if shutil.which("ruby"):
                subprocess.run(["ruby", "-c", str(rb)], check=True, stdout=subprocess.DEVNULL)
        for jf in json_files:
            jobj = json.loads(jf.read_text(encoding="utf-8"))
            jtxt = json.dumps(jobj)
            assert recorded[f"silo_{version}_windows_amd64.zip"] in jtxt

    # Verify docs/static/docs.js filename builders match all 15 release filenames 1-to-1!
    docs_js = (ROOT / "docs" / "static" / "docs.js").read_text(encoding="utf-8")
    rendered_from_js: set[str] = set()
    for prefix, suffix in re.findall(r'"(Silo-|silo-desktop_)"\s*\+\s*v\s*\+\s*"([^"]+)"', docs_js):
        rendered_from_js.add(f"{prefix}{version}{suffix}")
    for plat_id, ext in re.findall(r'\{\s*id:\s*"([^"]+)"[^}]*?ext:\s*"([^"]+)"', docs_js):
        rendered_from_js.add(f"silo_{version}_{plat_id}.{ext}")
    want_all_15 = expected_cli | expected_desk
    assert rendered_from_js == want_all_15, (
        f"docs.js download templates drifted from release artifacts!\n"
        f"  Missing in docs.js: {want_all_15 - rendered_from_js}\n"
        f"  Extra in docs.js  : {rendered_from_js - want_all_15}"
    )
    print(f"  [OK] docs.js matches all 15 release filenames 1-to-1; SHA256SUMS ({len(recorded)} files) & store manifests verified")

    if platform.system() != "Windows" and shutil.which("hugo"):
        subprocess.run(["bash", str(ROOT / "scripts" / "build_docs.sh")], cwd=str(ROOT), check=True)
        print("  [OK] Hugo documentation site built cleanly (--minify --panicOnWarning)")


def main() -> None:
    import io as _io
    global io
    io = _io

    parser = argparse.ArgumentParser(description="Run Gate 4 Complete 19-Artifact & CUJ E2E Suite")
    default_ver = (ROOT / "VERSION").read_text(encoding="utf-8").strip() + "-e2e"
    parser.add_argument("--version", default=default_ver, help="Version stamp for built artifacts")
    parser.add_argument("--skip-docker", action="store_true", help="Skip Docker-dependent checks")
    parser.add_argument("--verify-combined-dir", default="", help="Verify a pre-assembled 15-artifact release folder")
    parser.add_argument("--verify-cli-dir", default="", help="Verify pre-built CLI archives in this directory without rebuilding")
    parser.add_argument("--verify-desktop-dir", default="", help="Verify pre-built Desktop installers in this directory without rebuilding")
    parser.add_argument("--export-artifacts-dir", default="", help="Optional directory to export built CLI + Desktop artifacts")
    args = parser.parse_args()

    ver = args.version.lstrip("v")

    if args.verify_combined_dir:
        comb = pathlib.Path(args.verify_combined_dir).resolve()
        verify_manifests_and_docs_parity(comb, ver, combined_dir=comb)
        return

    if args.verify_cli_dir or args.verify_desktop_dir:
        if args.verify_cli_dir:
            verify_cli_archives(pathlib.Path(args.verify_cli_dir).resolve(), ver)
        if args.verify_desktop_dir:
            verify_desktop_artifacts(pathlib.Path(args.verify_desktop_dir).resolve(), ver, skip_docker=args.skip_docker)
        print("\n==================================================================")
        print(f"PRE-RELEASE INSTALLABILITY & LAUNCH VERIFICATION PASSED (v{ver})!")
        print("==================================================================", flush=True)
        return

    with tempfile.TemporaryDirectory(prefix="silo-gate4-") as work_tmp:
        work = pathlib.Path(work_tmp)
        cli_out = work / "cli"
        desk_out = work / "desktop"

        # Build 7 static CLI archives + SHA256SUMS + store manifests
        if platform.system() == "Windows":
            build_cli_release_python(cli_out, ver)
        else:
            env = os.environ.copy()
            env["OUT_DIR"] = str(cli_out)
            subprocess.run(["bash", str(ROOT / "scripts" / "build_release.sh"), ver], cwd=str(ROOT), env=env, check=True)
        verify_cli_archives(cli_out, ver)

        # Build Native Desktop packages (.dmg on macOS, .exe everywhere, .deb + .AppImage on Linux or Docker)
        desk_env = os.environ.copy()
        if args.skip_docker:
            desk_env["SILO_SKIP_DOCKER"] = "1"
        subprocess.run([sys.executable, str(ROOT / "scripts" / "package_desktop.py"), ver, str(desk_out)], cwd=str(ROOT), env=desk_env, check=True)
        verify_desktop_artifacts(desk_out, ver, skip_docker=args.skip_docker)

        # Verify production Dockerfiles (A16 & A17)
        if not args.skip_docker and shutil.which("docker"):
            verify_production_dockerfiles(ver)

        # Verify standalone `go install` (A18)
        verify_go_install_standalone()

        # If running on macOS + Docker, we actually built ALL 15 artifacts (7 CLI + 2 .dmg + 2 .exe + 2 .deb + 2 .AppImage)!
        combined_dir: pathlib.Path | None = None
        if (desk_out / f"Silo-{ver}-macOS-arm64.dmg").is_file() and (desk_out / f"silo-desktop_{ver}_amd64.deb").is_file():
            combined_dir = work / "combined15"
            combined_dir.mkdir()
            for f in list(cli_out.glob("silo_*")) + [p for p in desk_out.iterdir() if p.is_file()]:
                shutil.copy2(f, combined_dir / f.name)
            lines = []
            for p in sorted(combined_dir.iterdir()):
                if p.is_file():
                    lines.append(f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}")
            (combined_dir / "SHA256SUMS").write_text("\n".join(lines) + "\n", encoding="utf-8")

        verify_manifests_and_docs_parity(cli_out, ver, combined_dir=combined_dir)

        if args.export_artifacts_dir:
            exp = pathlib.Path(args.export_artifacts_dir)
            exp.mkdir(parents=True, exist_ok=True)
            for f in cli_out.iterdir():
                if f.is_file():
                    shutil.copy2(f, exp / f.name)
                elif f.is_dir():
                    dst = exp / f.name
                    if dst.exists():
                        shutil.rmtree(dst)
                    shutil.copytree(f, dst)
            for f in desk_out.iterdir():
                if f.is_file():
                    shutil.copy2(f, exp / f.name)

    print("\n==================================================================")
    print(f"GATE 4 PASSED: ALL ARTIFACTS, SECURITY CUJS & NATIVE DESKTOP E2E VERIFIED (v{ver})!")
    print("==================================================================", flush=True)


if __name__ == "__main__":
    main()
