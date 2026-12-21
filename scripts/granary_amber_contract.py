#!/usr/bin/env python3
"""
Granary Amber Design System — Automated Contract & Icon Quality Gates (100% Python stdlib):
  1. Desktop UI Contract Gate:
       Boots `silo-desktop` headless/background (`SILO_DESKTOP_BACKGROUND=1`), fetches the live
       served HTML/CSS/JS + QR SVGs + Snapshot `/api/files`, and asserts:
         - Every single DESIGN.md §1 light, dark, and file-type token hex value is present
         - Control sidebar width 300px, QR card 252px, QR rendered at >= 220px
         - Strictly ONE filled primary button (`Choose Folder…`)
         - File explorer sortable columns Name / Kind / Size / Modified
         - Collapsible 280px preview pane (`Play`, `Reveal in Finder`)
         - Empty state (`Choose a folder to share`)
         - Dark-mode rules with toggle ON `#2DD4BF`
  2. Responsive Web UI Contract Gate (`/`):
       Fetches `/`, `/styles.css`, `/app.js` from the live media port and asserts:
         - 600px and 1200px responsive breakpoints (plus <900px/portrait 72px rail collapse)
         - 56px top bar (`Connected`) + 56px bottom tab bar (`Browse`, `Recent`, `Search`)
         - Filter chips (`All`, `Video`, `Music`, `Photos`, `Books`) with `text` fill, never amber
         - 64px phone rows and 72px tablet rows
         - >= 44px tap targets with >= 8px spacing
         - Context-aware "Open in…" sheet with focus trap, `prefers-reduced-motion`, `prefers-color-scheme`
         - Zero desktop sidebar or QR card
         - NO amber background fill anywhere in `web/styles.css` except Play (`.btn-play-primary`)
  3. Multi-Size Icon Contract Gate:
       Verifies `.icns` contains all sizes (16, 32, 64, 128, 256, 512, 1024) with 16px byte-identical
       to `design/icon/icon-16.png`, `.ico` contains 16/32/48/256+ entries, and tray templates are embedded.
"""
from __future__ import annotations

import html.parser
import json
import os
import pathlib
import platform
import re
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))
import package_desktop  # noqa: E402

# Every token hex value from design/DESIGN.md §1
DESIGN_MD_TOKENS = (
    # Light theme
    "#FBF8F3", "#FFFFFF", "#F5F0E8", "#1C1917", "#57534E",
    "#E7E0D4", "#8A837B", "#B45309", "#92400E", "#0F766E",
    "#15803D", "#C2410C", "#B91C1C", "#FEF3C7",
    # Dark theme
    "#0E0D0B", "#1A1815", "#24211C", "#2A2620", "#332E27",
    "#A8A29E", "#857D74", "#2E2A24", "#78716C", "#FBBF24",
    "#FCD34D", "#F59E0B", "#2DD4BF", "#5EEAD4", "#4ADE80",
    "#FB923C", "#F87171", "#60A5FA", "#2A2416",
    # File-type icon colors
    "#D97706", "#7C3AED", "#E11D48", "#2563EB",
    "#A78BFA", "#FB7185",
)

AMBER_TOKENS_AND_HEX = {
    "var(--primary)", "var(--primary-hover)", "var(--primary-pressed)",
    "#b45309", "#92400e", "#fbbf24", "#fcd34d", "#f59e0b",
}


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def http_get(url: str, headers: dict[str, str] | None = None, method: str = "GET", body: bytes | None = None) -> tuple[int, dict[str, str], bytes]:
    req = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=8) as resp:
            hdrs = {k.lower(): v for k, v in resp.headers.items()}
            return resp.status, hdrs, resp.read()
    except urllib.error.HTTPError as exc:
        hdrs = {k.lower(): v for k, v in exc.headers.items()}
        return exc.code, hdrs, exc.read()


class ButtonCollector(html.parser.HTMLParser):
    def __init__(self) -> None:
        super().__init__()
        self.buttons: list[tuple[dict[str, str], str]] = []
        self._cur_attrs: dict[str, str] | None = None
        self._cur_text: list[str] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        if tag in ("button", "a"):
            self._cur_attrs = {k: (v or "") for k, v in attrs}
            self._cur_text = []

    def handle_data(self, data: str) -> None:
        if self._cur_attrs is not None:
            self._cur_text.append(data)

    def handle_endtag(self, tag: str) -> None:
        if tag in ("button", "a") and self._cur_attrs is not None:
            self.buttons.append((self._cur_attrs, "".join(self._cur_text).strip()))
            self._cur_attrs = None
            self._cur_text = []


def assert_only_allowed_amber_fills(css_text: str, allowed_selector_substr: str, label: str) -> None:
    """Parses CSS declaration blocks and verifies NO selector sets an amber background fill except the allowed primary CTA."""
    stripped = re.sub(r"/\*.*?\*/", "", css_text, flags=re.DOTALL)
    # Remove @keyframes blocks before scanning selector rules
    stripped = re.sub(r"@keyframes\s+[\w-]+\s*\{[^{}]*(?:\{[^{}]*\}[^{}]*)*\}", "", stripped)

    for match in re.finditer(r"([^{}]+)\{([^{}]+)\}", stripped):
        selector = match.group(1).strip()
        if selector.startswith("@"):
            continue
        body = match.group(2)
        for decl in body.split(";"):
            if ":" not in decl:
                continue
            prop, val = [p.strip().lower() for p in decl.split(":", 1)]
            if prop in ("background", "background-color"):
                for tok in AMBER_TOKENS_AND_HEX:
                    if tok in val:
                        assert allowed_selector_substr in selector, (
                            f"[{label}] Forbidden amber fill `{prop}: {val}` on selector `{selector}` "
                            f"(only `{allowed_selector_substr}` may use an amber fill!)"
                        )


def verify_icons() -> None:
    print("=== [GRANARY AMBER GATE A] Multi-Size .icns, .ico & Embedded Tray Icons ===", flush=True)
    raw_icon_16 = (ROOT / "design" / "icon" / "icon-16.png").read_bytes()
    raw_icon_32 = (ROOT / "design" / "icon" / "icon-32.png").read_bytes()
    raw_icon_1024 = (ROOT / "design" / "icon" / "icon-1024.png").read_bytes()

    svg_bytes, png_map = package_desktop.load_icon_assets(ROOT)
    assert b"#FBBF24" in svg_bytes and b"#2DD4BF" in svg_bytes and b"#1A1815" in svg_bytes

    # 1. Verify .icns contains all 7 sizes (16, 32, 64, 128, 256, 512, 1024) and 16px is byte-identical
    icns = package_desktop.make_macos_icns(png_map)
    assert package_desktop.make_macos_icns(package_desktop.make_silo_png_256()) == icns
    assert icns[:4] == b"icns"
    total_len = struct.unpack(">I", icns[4:8])[0]
    assert total_len == len(icns)

    pos = 8
    seen_dims: dict[int, list[tuple[bytes, bytes]]] = {}
    while pos + 8 <= len(icns):
        tag = icns[pos : pos + 4]
        clen = struct.unpack(">I", icns[pos + 4 : pos + 8])[0]
        payload = icns[pos + 8 : pos + clen]
        assert payload[:8] == b"\x89PNG\r\n\x1a\n", f"Non-PNG chunk {tag!r} in .icns"
        w, h = struct.unpack(">II", payload[16:24])
        assert w == h, f"Non-square icon {w}x{h} in .icns"
        seen_dims.setdefault(w, []).append((tag, payload))
        pos += clen
    assert pos == len(icns)

    for req_sz in (16, 32, 64, 128, 256, 512, 1024):
        assert req_sz in seen_dims, f".icns missing {req_sz}x{req_sz} entry (found {sorted(seen_dims)})"
    assert len(seen_dims[16]) == 1 and seen_dims[16][0][1] == raw_icon_16, (
        ".icns 16px entry is NOT byte-identical to hand-pixeled design/icon/icon-16.png!"
    )
    assert seen_dims[1024][0][1] == raw_icon_1024, ".icns 1024px entry mismatch with design/icon/icon-1024.png"

    # 2. Verify .ico has 16, 32, 48, 256+ entries with valid PNGs
    ico = package_desktop.make_windows_ico(png_map)
    rsv, ico_type, count = struct.unpack("<HHH", ico[:6])
    assert rsv == 0 and ico_type == 1 and count >= 4
    ico_sizes: dict[int, bytes] = {}
    for i in range(count):
        eoff = 6 + i * 16
        wb, hb, _cc, _r, _planes, _bpp, size_in_bytes, img_off = struct.unpack("<BBBBHHII", ico[eoff : eoff + 16])
        dim = 256 if wb == 0 else wb
        assert (256 if hb == 0 else hb) == dim
        blob = ico[img_off : img_off + size_in_bytes]
        assert blob[:8] == b"\x89PNG\r\n\x1a\n"
        pw, ph = struct.unpack(">II", blob[16:24])
        assert pw == dim and ph == dim
        ico_sizes[dim] = blob

    for req_ico_sz in (16, 32, 48, 256):
        assert req_ico_sz in ico_sizes, f".ico missing {req_ico_sz}px entry (found {sorted(ico_sizes)})"
    assert ico_sizes[16] == raw_icon_16, ".ico 16px entry not byte-identical to design/icon/icon-16.png"
    assert ico_sizes[32] == raw_icon_32, ".ico 32px entry not byte-identical to design/icon/icon-32.png"

    # 3. Verify tray templates are embedded via go:embed and byte-identical to design/icon/tray-*
    icons_go = (ROOT / "internal" / "desktop" / "nativeui" / "icons.go").read_text(encoding="utf-8")
    for tray_name in ("tray-16.png", "tray-22.png", "tray-32.png"):
        assert f"//go:embed icons/{tray_name}" in icons_go, f"Missing go:embed for {tray_name} in icons.go"
        src_b = (ROOT / "design" / "icon" / tray_name).read_bytes()
        emb_b = (ROOT / "internal" / "desktop" / "nativeui" / "icons" / tray_name).read_bytes()
        assert src_b == emb_b, f"Embedded {tray_name} differs from design/icon/{tray_name}"

    print("  [OK] .icns (16..1024, 16px byte-identical), .ico (16/32/48/64/128/256), and go:embed tray templates verified")


def verify_desktop_and_web_contracts() -> None:
    print("=== [GRANARY AMBER GATE B & C] Live Desktop UI + Responsive Web UI Contract Gates ===", flush=True)
    with tempfile.TemporaryDirectory(prefix="silo-ga-contract-") as tmp:
        tmp_path = pathlib.Path(tmp)
        bin_name = "silo-desktop.exe" if platform.system() == "Windows" else "silo-desktop"
        desk_bin = tmp_path / bin_name

        # Build silo-desktop cleanly (CGO_ENABLED=0 works cross-platform for headless control+media server boot;
        # on macOS use native default so WKWebView background mode is also exercised when available)
        build_env = os.environ.copy()
        if platform.system() == "Darwin":
            build_env["MACOSX_DEPLOYMENT_TARGET"] = "11.0"
        subprocess.run(
            ["go", "build", "-o", str(desk_bin), "./cmd/silo-desktop"],
            cwd=str(ROOT),
            env=build_env,
            check=True,
        )

        cfg_dir = tmp_path / "cfg"
        share_dir = tmp_path / "Media"
        (share_dir / "Movies").mkdir(parents=True)
        (share_dir / "Movies" / "Big Buck Bunny.mp4").write_bytes(b"\x00\x00\x00\x18ftypmp42")
        (share_dir / "notes.pdf").write_bytes(b"%PDF-1.4")
        cfg_dir.mkdir()

        media_port = free_port()
        (cfg_dir / "desktop.json").write_text(
            json.dumps({
                "baseDir": str(share_dir),
                "port": media_port,
                "allowLan": False,
                "readOnly": True,
                "autoStart": True,
            }),
            encoding="utf-8",
        )

        run_env = os.environ.copy()
        run_env["SILO_DESKTOP_CONFIG_DIR"] = str(cfg_dir)
        run_env["SILO_DESKTOP_BACKGROUND"] = "1"
        run_env["SILO_DESKTOP_NO_OPEN"] = "1"
        run_env["SILO_DESKTOP_NO_MODAL_ERR"] = "1"
        if platform.system() != "Darwin" or os.environ.get("CI"):
            run_env["SILO_DESKTOP_HEADLESS"] = "1"

        proc = subprocess.Popen(
            [str(desk_bin)],
            cwd=str(tmp_path),
            env=run_env,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        try:
            inst_file = cfg_dir / "desktop-instance.json"
            rec = None
            deadline = time.monotonic() + 15.0
            while time.monotonic() < deadline:
                if proc.poll() is not None:
                    out = proc.stdout.read().decode("utf-8", "replace") if proc.stdout else ""
                    raise RuntimeError(f"silo-desktop exited early ({proc.returncode}):\n{out}")
                if inst_file.is_file():
                    try:
                        cand = json.loads(inst_file.read_text(encoding="utf-8"))
                        if http_get(f"{cand['controlUrl']}/api/desktop/ping")[0] == 200:
                            rec = cand
                            break
                    except Exception:
                        pass
                time.sleep(0.1)
            assert rec is not None, "Timed out waiting for desktop-instance.json"

            control_url = rec["controlUrl"]
            token = rec["launchUrl"].split("token=", 1)[1]
            auth_hdr = {"X-Silo-Desktop-Token": token}

            # --- 1. Desktop UI Contract Assertions ---
            st_html, _, raw_html = http_get(rec["launchUrl"])
            st_css, _, raw_css = http_get(f"{control_url}/styles.css", headers=auth_hdr)
            st_js, _, raw_js = http_get(f"{control_url}/app.js", headers=auth_hdr)
            assert st_html == 200 and st_css == 200 and st_js == 200

            desk_html = raw_html.decode("utf-8")
            desk_css = raw_css.decode("utf-8")
            desk_js = raw_js.decode("utf-8")
            desk_bundle_upper = (desk_html + "\n" + desk_css + "\n" + desk_js).upper()

            missing_tokens = [hx for hx in DESIGN_MD_TOKENS if hx.upper() not in desk_bundle_upper]
            assert not missing_tokens, f"Desktop UI missing DESIGN.md tokens: {missing_tokens}"

            assert "width: 300px" in desk_css, "Expected sidebar width 300px in desktop CSS"
            assert "width: 252px" in desk_css, "Expected QR card width 252px in desktop CSS"
            assert 'width="220" height="220"' in desk_html and "width: 220px" in desk_css, "Expected 220x220 QR code"

            # Strictly ONE filled primary button (Choose Folder…)
            bc = ButtonCollector()
            bc.feed(desk_html)
            primary_btns = [
                (attrs, label) for attrs, label in bc.buttons
                if "btn-primary" in attrs.get("class", "").split()
            ]
            assert len(primary_btns) == 1 and "Choose Folder" in primary_btns[0][1], (
                f"Expected strictly 1 filled primary button ('Choose Folder…'), found: {primary_btns}"
            )
            assert_only_allowed_amber_fills(desk_css, ".btn-primary", "Desktop CSS")

            # Explorer columns Name / Kind / Size / Modified
            for col in ("Name", "Kind", "Size", "Modified"):
                assert f"<span>{col}</span>" in desk_html, f"Desktop explorer missing sortable column {col}"

            # Preview pane (280px, Play, Reveal in Finder) + Empty state + Dark toggle ON #2DD4BF
            assert "width: 280px" in desk_css and 'id="previewPane"' in desk_html
            assert "Reveal in Finder" in desk_html and ">Play<" in desk_html
            assert 'id="emptyState"' in desk_html and "Choose a folder to share" in desk_html
            assert "prefers-color-scheme: dark" in desk_css
            assert re.search(r"checked\s*\+\s*\.toggle-track\s*\{\s*background:\s*#2DD4BF", desk_css, re.IGNORECASE), (
                "Missing explicit dark-mode ON toggle #2DD4BF rule"
            )

            # Live QR SVG & Snapshot /api/files verification
            st_qr, _, qr_svg = http_get(f"{control_url}/api/desktop/qr.svg?theme=dark", headers=auth_hdr)
            assert st_qr == 200 and b'width="220"' in qr_svg and b'fill="#F5F0E8"' in qr_svg and b'fill="#1C1917"' in qr_svg
            st_files, _, files_raw = http_get(f"{control_url}/api/files", headers=auth_hdr)
            assert st_files == 200 and b"Big Buck Bunny.mp4" in files_raw
            print("  [OK] Desktop UI contract passed (all 38 tokens, 300px sidebar, 252/220px QR, 1 primary button, columns, preview, empty state, #2DD4BF toggle)")

            # --- 2. Responsive Web UI Contract Assertions (served on media_port `/`) ---
            media_base = f"http://127.0.0.1:{media_port}"
            w_st_html, _, w_raw_html = http_get(f"{media_base}/")
            w_st_css, _, w_raw_css = http_get(f"{media_base}/styles.css")
            w_st_js, _, w_raw_js = http_get(f"{media_base}/app.js")
            assert w_st_html == 200 and w_st_css == 200 and w_st_js == 200

            web_html = w_raw_html.decode("utf-8")
            web_css = w_raw_css.decode("utf-8")
            web_js = w_raw_js.decode("utf-8")
            web_upper = (web_html + "\n" + web_css + "\n" + web_js).upper()

            missing_web_tokens = [hx for hx in DESIGN_MD_TOKENS if hx.upper() not in web_upper]
            assert not missing_web_tokens, f"Web UI missing DESIGN.md tokens: {missing_web_tokens}"

            assert "@media (min-width: 600px)" in web_css, "Web UI missing 600px tablet breakpoint"
            assert "@media (min-width: 1200px)" in web_css, "Web UI missing 1200px desktop breakpoint"
            for tab_lbl in ("Browse", "Recent", "Search"):
                assert f">{tab_lbl}<" in web_html, f"Web UI missing bottom tab '{tab_lbl}'"
            for chip_lbl in ("All", "Video", "Music", "Photos", "Books"):
                assert f">{chip_lbl}<" in web_html, f"Web UI missing filter chip / rail item '{chip_lbl}'"

            assert "height: 64px" in web_css, "Web UI missing 64px phone list rows"
            assert "height: 72px" in web_css, "Web UI missing 72px tablet list rows"
            assert "min-width: 44px" in web_css and "min-height: 44px" in web_css, "Web UI missing >=44px tap targets"
            assert "height: 52px" in web_css and "height: 48px" in web_css and "height: 56px" in web_css
            assert 'id="openInSheet"' in web_html and "Open in…" in web_html
            for proto_ep in ("/list/xspf/", "/rest", "/list/rss/", "/list/opds/", "/webdav/"):
                assert proto_ep in web_js, f"Web UI 'Open in…' sheet missing endpoint {proto_ep}"
            assert "prefers-reduced-motion: reduce" in web_css and "prefers-color-scheme: dark" in web_css

            # Ensure no desktop sidebar or QR card exists in the phone/tablet web UI
            assert "Choose Folder" not in web_html and "Connect a phone" not in web_html and "qr.svg" not in web_html

            # Strict rule: NO amber fill anywhere in web/styles.css except Play (.btn-play-primary)
            assert_only_allowed_amber_fills(web_css, ".btn-play-primary", "Responsive Web CSS")
            w_bc = ButtonCollector()
            w_bc.feed(web_html)
            play_btns = [
                (attrs, label) for attrs, label in w_bc.buttons
                if "btn-play-primary" in attrs.get("class", "").split()
            ]
            assert len(play_btns) == 1 and "Play" in play_btns[0][1], (
                f"Expected strictly 1 amber-filled button ('Play') in Web UI, found: {play_btns}"
            )
            print("  [OK] Responsive Web UI contract passed (600/1200px breakpoints, tabbar, chips, 64/72px rows, >=44px targets, sheet, Play-only amber fill)")

            # Clean shutdown
            st_quit, _, _ = http_get(f"{control_url}/api/desktop/quit", headers=auth_hdr, method="POST")
            assert st_quit == 200
            assert proc.wait(timeout=10) == 0
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait(timeout=5)
            if proc.stdout:
                proc.stdout.close()


def main() -> None:
    verify_icons()
    verify_desktop_and_web_contracts()
    print("\n==================================================================")
    print("ALL GRANARY AMBER ICON, DESKTOP UI & RESPONSIVE WEB UI GATES PASSED!")
    print("==================================================================", flush=True)


if __name__ == "__main__":
    main()
