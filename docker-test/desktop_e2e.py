#!/usr/bin/env python3
"""
Black-Box Native Desktop Artifact & CUJ 1 E2E Suite (Linux .deb + FUSE-free Type-2 .AppImage):
  1. Verifies ZERO libfuse packages are installed inside the test container.
  2. Installs `silo-desktop_<ver>_<arch>.deb` via `dpkg -i`, launches `/usr/bin/silo-desktop`
     under `Xvfb` with real GTK3 + WebKit2GTK (`libwebkit2gtk-4.1`), and verifies:
       - Real X11 GtkWindow ("Silo") maps on the Xvfb display (`xwininfo -root -tree`).
       - Single OS PID (`0` child `silo` processes).
       - Full Playwright CUJ 1 on `desktop-instance.json` `launchUrl`:
           * 0 `pageerror`, 0 `console.error`, 0 HTTP >= 400.
           * Folder switch (`FolderA` -> `FolderB`) via the visual folder browser modal updates `/list/`
             inside the exact same OS PID.
           * Live capability switches (`WebDAV`, `OpenSubsonic`, `DLNA`, `Read-Only`, `Inbox`) dynamically
             enable/disable routes on the running media port.
           * Wi-Fi QR modal renders valid ISO/IEC 18004 SVG; PNG screenshot optically decodes via `zbarimg`
             and the decoded URL serves `200 OK`.
           * Styled `#quitModal`: Cancel keeps server alive; Confirm Quit exits 0 cleanly.
  3. Verifies `Silo-<ver>-Linux-<appimg_arch>.AppImage`:
       - `--appimage-version`, `--appimage-offset`, and `--appimage-extract` (`unsquashfs`).
       - Direct execution under `Xvfb` WITHOUT FUSE (`memfd_create` + `fexecve`) and with
         `--appimage-extract-and-run` flag stripping, reporting `version == <ver>` and exiting 0 on quit.
"""
from __future__ import annotations

import argparse
import io
import json
import os
import pathlib
import platform
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import uuid


def step(msg: str) -> None:
    print(f"\n=== [DESKTOP E2E] {msg} ===", flush=True)


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def http_req(url: str, method: str = "GET", headers: dict[str, str] | None = None, body: bytes | None = None) -> tuple[int, bytes]:
    req = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=8) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def build_multipart(filename: str, payload: bytes) -> tuple[bytes, str]:
    boundary = f"----DesktopE2E{uuid.uuid4().hex}"
    buf = io.BytesIO()
    buf.write(f"--{boundary}\r\n".encode())
    buf.write(f'Content-Disposition: form-data; name="uploadfile"; filename="{filename}"\r\n'.encode())
    buf.write(b"Content-Type: application/octet-stream\r\n\r\n")
    buf.write(payload + b"\r\n")
    buf.write(f"--{boundary}--\r\n".encode())
    return buf.getvalue(), f"multipart/form-data; boundary={boundary}"


def count_silo_processes() -> list[tuple[int, str]]:
    found: list[tuple[int, str]] = []
    proc_root = pathlib.Path("/proc")
    my_pid = os.getpid()
    for entry in proc_root.iterdir():
        if not entry.name.isdigit():
            continue
        pid = int(entry.name)
        if pid == my_pid:
            continue
        try:
            comm = (entry / "comm").read_text(encoding="utf-8", errors="ignore").strip()
            if "silo" in comm:
                found.append((pid, comm))
        except OSError:
            continue
    return found


def assert_zero_libfuse() -> None:
    step("Verifying container has ZERO libfuse packages installed (FUSE-free AppImage proof)")
    res = subprocess.run(["dpkg-query", "-W", "-f=${Package} ${Status}\n"], capture_output=True, text=True, check=True)
    fuse_pkgs = [
        line for line in res.stdout.splitlines()
        if "install ok installed" in line and ("libfuse" in line or line.startswith("fuse "))
    ]
    assert not fuse_pkgs, f"Expected zero FUSE packages installed, found: {fuse_pkgs}"
    print("  [OK] Confirmed 0 FUSE / libfuse packages installed")


def wait_for_instance_file(instance_file: pathlib.Path, proc: subprocess.Popen[bytes], timeout_sec: float = 20.0) -> dict:
    deadline = time.monotonic() + timeout_sec
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            out = proc.stdout.read().decode("utf-8", "replace") if proc.stdout else ""
            raise RuntimeError(f"Desktop binary exited early ({proc.returncode}):\n{out}")
        if instance_file.is_file():
            try:
                rec = json.loads(instance_file.read_text(encoding="utf-8"))
                st, _ = http_req(f"{rec['controlUrl']}/api/desktop/ping")
                if st == 200:
                    return rec
            except Exception:
                pass
        time.sleep(0.15)
    raise RuntimeError(f"Timed out waiting for {instance_file}")


def wait_for_x11_window(display: str, title_substr: str = "Silo", timeout_sec: float = 15.0) -> str:
    env = os.environ.copy()
    env["DISPLAY"] = display
    deadline = time.monotonic() + timeout_sec
    last_tree = ""
    while time.monotonic() < deadline:
        res = subprocess.run(["xwininfo", "-root", "-tree"], env=env, capture_output=True, text=True)
        last_tree = res.stdout
        if res.returncode == 0 and f'"{title_substr}' in res.stdout:
            return res.stdout
        time.sleep(0.2)
    raise RuntimeError(f"Native GtkWindow '{title_substr}' never mapped on DISPLAY={display}:\n{last_tree}")


def run_cuj1_on_installed_deb(deb_path: pathlib.Path, expected_version: str) -> None:
    step(f"Installing {deb_path.name} and executing full CUJ 1 under Xvfb + WebKit2GTK + Playwright + zbarimg")
    subprocess.run(["dpkg", "-i", str(deb_path)], check=True)
    assert pathlib.Path("/usr/bin/silo-desktop").is_file(), "/usr/bin/silo-desktop missing after dpkg -i"
    assert pathlib.Path("/usr/share/applications/silo-desktop.desktop").is_file(), ".desktop entry missing"

    with tempfile.TemporaryDirectory(prefix="silo-desk-cuj1-") as tmp:
        root = pathlib.Path(tmp)
        cfg_dir = root / "cfg"
        cfg_dir.mkdir()
        folder_a = root / "FolderA"
        folder_b = root / "FolderB"
        folder_a.mkdir()
        folder_b.mkdir()
        (folder_a / "alpha_song.txt").write_text("from-folder-a", encoding="utf-8")
        (folder_b / "bravo_movie.txt").write_text("from-folder-b", encoding="utf-8")

        media_port = free_port()
        (cfg_dir / "desktop.json").write_text(
            json.dumps({
                "baseDir": str(folder_a),
                "port": media_port,
                "allowLan": False,
                "readOnly": False,
                "dlna": False,
                "subsonic": False,
                "webdav": False,
                "inbox": False,
                "remux": False,
                "probe": False,
                "s3Api": False,
                "syncSec": 60,
                "autoStart": True,
                "uiStyle": "/modern/",
            }),
            encoding="utf-8",
        )

        # Start dedicated Xvfb display so we can inspect X11 window tree via xwininfo
        display = ":99"
        xvfb = subprocess.Popen(["Xvfb", display, "-screen", "0", "1360x860x24", "-nolisten", "tcp"])
        time.sleep(0.4)
        env = os.environ.copy()
        env["DISPLAY"] = display
        env["SILO_DESKTOP_CONFIG_DIR"] = str(cfg_dir)
        env["WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS"] = "1"
        env["WEBKIT_DISABLE_COMPOSITING_MODE"] = "1"
        env["NO_AT_BRIDGE"] = "1"

        proc = subprocess.Popen(
            ["/usr/bin/silo-desktop"],
            env=env,
            cwd=tempfile.gettempdir(),
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        try:
            instance_file = cfg_dir / "desktop-instance.json"
            rec = wait_for_instance_file(instance_file, proc)
            app_pid = int(rec["pid"])
            assert app_pid == proc.pid, f"PID mismatch: instance={app_pid} vs proc={proc.pid}"

            # 1. Prove real native GTK3/WebKit2GTK window mapped on X11 AND zero child silo processes exist
            wait_for_x11_window(display, "Silo")
            silo_procs = [p for p in count_silo_processes() if p[0] == app_pid or p[1] == "silo"]
            assert len(silo_procs) == 1 and silo_procs[0][0] == app_pid, f"Expected single in-process PID {app_pid}, saw {silo_procs}"
            print(f"  [OK] Native GtkWindow mapped on {display} in single PID {app_pid} (0 child silo processes)")

            # 2. Drive the Desktop Control UI in Playwright (CUJ 1)
            from playwright.sync_api import sync_playwright

            media_base = f"http://127.0.0.1:{media_port}"
            with sync_playwright() as pw:
                browser = pw.chromium.launch(headless=True)
                ctx = browser.new_context(viewport={"width": 1360, "height": 860})
                page = ctx.new_page()
                errs: list[str] = []
                page.on("pageerror", lambda exc: errs.append(f"pageerror: {exc}"))
                page.on("console", lambda m: errs.append(f"console.error: {m.text}") if m.type == "error" else None)
                page.on(
                    "response",
                    lambda r: errs.append(f"HTTP {r.status} on {r.url}")
                    if r.url.startswith(rec["controlUrl"]) and r.status >= 400
                    else None,
                )

                page.goto(rec["launchUrl"], wait_until="networkidle")
                page.wait_for_function(
                    "() => document.getElementById('statusHeadline')?.innerText.includes('Running')",
                    timeout=10000,
                )
                ver_txt = page.locator("#versionLabel").inner_text()
                assert expected_version in ver_txt, f"Expected version '{expected_version}' in '#versionLabel', got '{ver_txt}'"

                # Verify initial FolderA is served on media port
                st_a, raw_a = http_req(f"{media_base}/list/")
                assert st_a == 200 and b"alpha_song.txt" in raw_a, f"Expected alpha_song.txt from FolderA: {raw_a!r}"

                # Step A: Switch folder from FolderA -> FolderB via visual folder browser modal
                page.locator("#browseFolderModalBtn").click()
                page.locator("#folderModal:not([hidden])").wait_for(timeout=5000)
                page.locator("#dirPathInput").fill(str(folder_b))
                page.locator("#dirGoBtn").click()
                page.wait_for_function(
                    f"() => document.getElementById('modalSelectedPreview')?.innerText.includes({json.dumps(folder_b.name)})",
                    timeout=5000,
                )
                page.locator("#confirmFolderModalBtn").click()
                page.wait_for_function(
                    f"() => document.getElementById('activeFolderPath')?.innerText.includes({json.dumps(folder_b.name)})",
                    timeout=10000,
                )

                deadline = time.monotonic() + 8.0
                while time.monotonic() < deadline:
                    st_b, raw_b = http_req(f"{media_base}/list/")
                    if st_b == 200 and b"bravo_movie.txt" in raw_b:
                        break
                    time.sleep(0.15)
                assert b"bravo_movie.txt" in raw_b and b"alpha_song.txt" not in raw_b, f"Folder switch did not hot-swap catalog: {raw_b!r}"

                # Verify PID did not change and zero child silo processes spawned
                st_st, raw_st = http_req(
                    f"{rec['controlUrl']}/api/desktop/status",
                    headers={"Cookie": f"silo_desktop_session={ctx.cookies()[0]['value']}"},
                )
                status_obj = json.loads(raw_st.decode("utf-8"))
                assert status_obj["pid"] == app_pid and status_obj["inProcess"] is True and status_obj["nativeWebView"] is True
                print(f"  [OK] FolderA -> FolderB switched hot in same PID {app_pid}")

                # Step B: Flip capability switches live and verify media port protocols toggle dynamically
                assert http_req(f"{media_base}/webdav/", method="OPTIONS")[0] == 404
                assert http_req(f"{media_base}/rest/ping.view?u=silo&p=x&v=1.16.1&c=e2e&f=json")[0] == 404
                assert http_req(f"{media_base}/dlna/device.xml")[0] == 404

                for sel in ("#capWebDAV", "#capSubsonic", "#capDLNA", "#capReadOnly", "#capInbox"):
                    page.locator(sel).check()
                    page.wait_for_function("() => document.getElementById('applyStatePill')?.hidden === true", timeout=8000)

                # Wait briefly for in-process listener reload to settle
                deadline = time.monotonic() + 8.0
                while time.monotonic() < deadline:
                    if (
                        http_req(f"{media_base}/webdav/", method="OPTIONS")[0] == 200
                        and http_req(f"{media_base}/rest/ping.view?u=silo&p=x&v=1.16.1&c=e2e&f=json")[0] == 200
                        and http_req(f"{media_base}/dlna/device.xml")[0] == 200
                    ):
                        break
                    time.sleep(0.15)
                assert http_req(f"{media_base}/webdav/", method="OPTIONS")[0] == 200, "WebDAV toggle did not enable /webdav/"
                assert http_req(f"{media_base}/rest/ping.view?u=silo&p=x&v=1.16.1&c=e2e&f=json")[0] == 200, "Subsonic toggle did not enable /rest/"
                assert http_req(f"{media_base}/dlna/device.xml")[0] == 200, "DLNA toggle did not enable /dlna/device.xml"

                mp_ro, ct_ro = build_multipart("blocked.txt", b"no")
                assert http_req(f"{media_base}/upload/", method="POST", headers={"Content-Type": ct_ro}, body=mp_ro)[0] == 403
                mp_in, ct_in = build_multipart("guest.txt", b"welcome")
                assert http_req(f"{media_base}/inbox/?user=guest", method="POST", headers={"Content-Type": ct_in}, body=mp_in)[0] == 201
                print("  [OK] Live capability switches (WebDAV, Subsonic, DLNA, Read-Only, Inbox) verified")

                # Step C: Enable Wi-Fi / LAN, enlarge QR modal, rasterize to PNG, and optically decode via zbarimg
                page.locator("#capAllowLAN").check()
                page.wait_for_function("() => document.getElementById('applyStatePill')?.hidden === true", timeout=8000)
                page.locator("#showQrModalBtn").click()
                page.locator("#qrModal:not([hidden])").wait_for(timeout=5000)
                page.wait_for_function(
                    "() => { const img = document.getElementById('qrModalImg'); return img && img.complete && img.naturalWidth > 64; }",
                    timeout=8000,
                )
                qr_png = root / "qr.png"
                page.locator("#qrModalImg").screenshot(path=str(qr_png))
                zb = subprocess.run(["zbarimg", "--quiet", "--raw", str(qr_png)], capture_output=True, text=True, check=True)
                decoded_url = zb.stdout.strip()
                assert decoded_url.startswith("http://") and f":{media_port}/" in decoded_url, f"Unexpected QR payload: {decoded_url!r}"
                st_qr, _ = http_req(decoded_url)
                assert st_qr == 200, f"Decoded QR URL {decoded_url} returned HTTP {st_qr}"
                page.locator("#closeQrModalBtn").click()
                print(f"  [OK] QR Code optically decoded via zbarimg -> {decoded_url} (HTTP 200)")

                # Step D: Quit confirmation modal (Cancel keeps alive, Confirm shuts down cleanly with exit 0)
                page.locator("#quitAppBtn").click()
                page.locator("#quitModal:not([hidden])").wait_for(timeout=5000)
                page.locator("#cancelQuitModalBtn").click()
                assert http_req(f"{media_base}/health")[0] == 200, "Server stopped after Cancel Quit!"

                assert not errs, f"Desktop UI Playwright errors: {errs}"

                page.locator("#quitAppBtn").click()
                page.locator("#quitModal:not([hidden])").wait_for(timeout=5000)
                page.locator("#confirmQuitModalBtn").click()

                exit_code = proc.wait(timeout=10)
                assert exit_code == 0, f"Expected exit code 0 on Quit Silo, got {exit_code}"
                assert not instance_file.exists(), "desktop-instance.json was not cleaned up on quit!"
                browser.close()
                print("  [OK] Styled Quit modal Cancel/Confirm lifecycle verified (clean exit 0)")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait(timeout=3)
            if proc.stdout:
                proc.stdout.close()
            xvfb.terminate()
            xvfb.wait(timeout=3)


def verify_appimage_fuse_free(appimage_path: pathlib.Path, expected_version: str) -> None:
    step(f"Verifying FUSE-free Type-2 AppImage runtime ({appimage_path.name})")
    raw_hdr = appimage_path.read_bytes()[:16]
    assert raw_hdr[:4] == b"\x7fELF" and raw_hdr[8:11] == b"AI\x02", f"Missing Type-2 AI\\x02 ELF magic: {raw_hdr!r}"

    ver_out = subprocess.run([str(appimage_path), "--appimage-version"], capture_output=True, text=True, check=True).stdout.strip()
    off_out = subprocess.run([str(appimage_path), "--appimage-offset"], capture_output=True, text=True, check=True).stdout.strip()
    assert ver_out == "type2-memfd-silo" and int(off_out) > 4096, f"Bad AppImage flags: ver={ver_out!r} off={off_out!r}"

    with tempfile.TemporaryDirectory(prefix="silo-appimg-ext-") as ext_tmp:
        subprocess.run([str(appimage_path), "--appimage-extract"], cwd=ext_tmp, check=True)
        sq_root = pathlib.Path(ext_tmp) / "squashfs-root"
        assert (sq_root / "AppRun").is_file() and (sq_root / "usr" / "bin" / "silo-desktop").is_file()

    # Boot both direct (memfd_create + fexecve) and with --appimage-extract-and-run under Xvfb without FUSE
    display = ":98"
    xvfb = subprocess.Popen(["Xvfb", display, "-screen", "0", "1280x800x24", "-nolisten", "tcp"])
    time.sleep(0.4)
    try:
        for extra_args in ([], ["--appimage-extract-and-run"]):
            with tempfile.TemporaryDirectory(prefix="silo-appimg-run-") as run_tmp:
                root = pathlib.Path(run_tmp)
                cfg_dir = root / "cfg"
                share_dir = root / "share"
                cfg_dir.mkdir()
                share_dir.mkdir()
                (share_dir / "hello.txt").write_text("appimage-ok", encoding="utf-8")
                port = free_port()
                (cfg_dir / "desktop.json").write_text(
                    json.dumps({"baseDir": str(share_dir), "port": port, "autoStart": True}),
                    encoding="utf-8",
                )
                env = os.environ.copy()
                env["DISPLAY"] = display
                env["SILO_DESKTOP_CONFIG_DIR"] = str(cfg_dir)
                env["WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS"] = "1"
                env["WEBKIT_DISABLE_COMPOSITING_MODE"] = "1"
                env["NO_AT_BRIDGE"] = "1"

                proc = subprocess.Popen(
                    [str(appimage_path), *extra_args],
                    env=env,
                    cwd=tempfile.gettempdir(),
                    stdout=subprocess.PIPE,
                    stderr=subprocess.STDOUT,
                )
                try:
                    rec = wait_for_instance_file(cfg_dir / "desktop-instance.json", proc)
                    wait_for_x11_window(display, "Silo")
                    token = rec["launchUrl"].split("token=", 1)[1]
                    st_s, raw_s = http_req(
                        f"{rec['controlUrl']}/api/desktop/status",
                        headers={"X-Silo-Desktop-Token": token},
                    )
                    assert st_s == 200
                    st_obj = json.loads(raw_s.decode("utf-8"))
                    assert st_obj["version"] == expected_version and st_obj["running"] is True, f"Bad AppImage status: {st_obj}"
                    st_q, _ = http_req(
                        f"{rec['controlUrl']}/api/desktop/quit",
                        method="POST",
                        headers={"X-Silo-Desktop-Token": token},
                    )
                    assert st_q == 200
                    assert proc.wait(timeout=10) == 0
                finally:
                    if proc.poll() is None:
                        proc.kill()
                        proc.wait(timeout=3)
                    if proc.stdout:
                        proc.stdout.close()
        print("  [OK] AppImage direct + --appimage-extract-and-run booted and quit cleanly without FUSE")
    finally:
        xvfb.terminate()
        xvfb.wait(timeout=3)


def main() -> None:
    parser = argparse.ArgumentParser(description="Run Linux Native Desktop .deb + .AppImage CUJ 1 E2E")
    parser.add_argument("--dist-dir", required=True, help="Directory containing built desktop packages")
    parser.add_argument("--version", required=True, help="Expected version string (without leading v)")
    args = parser.parse_args()

    dist = pathlib.Path(args.dist_dir).resolve()
    ver = args.version.lstrip("v")
    machine = platform.machine().lower()
    if machine in ("x86_64", "amd64"):
        deb_arch, app_arch = "amd64", "x86_64"
    elif machine in ("aarch64", "arm64"):
        deb_arch, app_arch = "arm64", "aarch64"
    else:
        raise RuntimeError(f"Unsupported architecture for desktop_e2e.py: {machine}")

    assert_zero_libfuse()
    run_cuj1_on_installed_deb(dist / f"silo-desktop_{ver}_{deb_arch}.deb", ver)
    verify_appimage_fuse_free(dist / f"Silo-{ver}-Linux-{app_arch}.AppImage", ver)
    print("\n==================================================================")
    print(f"ALL NATIVE DESKTOP (.deb + FUSE-FREE .AppImage) CUJ 1 GATES PASSED (v{ver})!")
    print("==================================================================", flush=True)


if __name__ == "__main__":
    main()
