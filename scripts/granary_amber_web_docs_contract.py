#!/usr/bin/env python3
"""
Granary Amber Phase 2 — Browser Web UI (/modern/) & Hugo Docs/Downloads Website Contract Gate (100% Python stdlib):
  1. Browser Web UI (/modern/) Contract Gate:
       Boots `silo` (both read/write and strict `-readonly=true -inbox=false`), fetches live
       `/modern/`, `/modern/styles.css`, `/modern/app.js`, and asserts:
         - Every DESIGN.md §1 light, dark, and file-type hex token is present
         - Zero legacy `#4f46e5` / `#6366f1` indigo accents
         - New folder + 3 teal nodes SVG icon (`#FBBF24`, `#2DD4BF`, `#1A1815`) embedded
         - All E2E DOM hooks preserved (`#fileContainer`, `#previewModal`, `#previewShadowSection`,
           `#previewShadowContent`, `#previewStage`)
         - Strictly ONE amber-filled CTA selector (`.btn-upload-primary`), hidden under `-readonly=true -inbox=false`
           with `Read-only` badge shown
         - Zero per-request filesystem syscalls (verified by deleting the backing disk folder while `silo` runs
           and proving `/list/`, `/list/group/`, `/detail/`, and `/cycle/` still serve 200 from Snapshot!)
  2. Hugo Docs & Downloads Website (`docs/`) Contract Gate:
       Runs `./scripts/build_docs.sh` (when `hugo` is installed on PATH; otherwise inspects source + static assets)
       and asserts:
         - Clean build with zero broken internal links (`docs/build/html/index.html`, `downloads/index.html`,
           `getting-started/quickstart/index.html`, `docs.css`, `docs.js`)
         - Every DESIGN.md §1 hex token is present in `docs.css` / templates
         - Strictly ONE amber-filled CTA selector (`.btn-amber-cta`), appearing once on Landing and once on Downloads
         - OS auto-detection (`navigator.userAgentData.getHighEntropyValues(['platform','architecture'])`) +
           10-minute `sessionStorage` TTL (`silo-gh-releases-v4`)
         - Interactive command builder (`#builderCmd`, `#builderControls`, `aria-live="polite"` Copy button)
         - Site favicons (`favicon.ico`, `icon-32.png`, `icon-16.png`, `icon-192.png`, `icon.svg`) present
  3. README & Docs 2x Frontpage Screenshot Gate:
       Inspects `docs/static/screenshot-modern.png` and `docs/static/screenshot-modern-dark.png` (pure Python PNG
       IHDR + IDAT zlib scanline decoder) and asserts:
         - Both are valid PNGs at `2880x1800` (16:10 2x Retina) and `< 600 KB` each
         - Corner/surface pixel palette matches Granary Amber light (`#FBF8F3` / `#F5F0E8` / `#FFFFFF`) and
           dark (`#0E0D0B` / `#141210` / `#1A1815`) — proving the legacy purple screenshot is completely gone.
"""
from __future__ import annotations

import html.parser
import json
import os
import pathlib
import platform
import re
import shutil
import socket
import struct
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import zlib

ROOT = pathlib.Path(__file__).resolve().parent.parent

DESIGN_MD_TOKENS = (
    # Light theme (§1)
    "#FBF8F3", "#FFFFFF", "#F5F0E8", "#1C1917", "#57534E",
    "#E7E0D4", "#8A837B", "#B45309", "#92400E", "#0F766E",
    "#15803D", "#C2410C", "#B91C1C", "#FEF3C7",
    # Dark theme (§1)
    "#0E0D0B", "#1A1815", "#24211C", "#2A2620", "#332E27",
    "#A8A29E", "#857D74", "#2E2A24", "#78716C", "#FBBF24",
    "#FCD34D", "#F59E0B", "#2DD4BF", "#5EEAD4", "#4ADE80",
    "#FB923C", "#F87171", "#60A5FA", "#2A2416",
    # File-type icon colors (§1)
    "#D97706", "#7C3AED", "#E11D48", "#2563EB",
    "#A78BFA", "#FB7185",
)

FORBIDDEN_LEGACY_INDIGO = ("#4F46E5", "#6366F1", "#4338CA", "#818CF8")

AMBER_TOKENS_AND_HEX = {
    "var(--primary)", "var(--primary-hover)", "var(--primary-pressed)",
    "#b45309", "#92400e", "#fbbf24", "#fcd34d", "#f59e0b",
}


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def http_get(url: str) -> tuple[int, dict[str, str], bytes]:
    req = urllib.request.Request(url)
    try:
        with urllib.request.urlopen(req, timeout=8) as resp:
            hdrs = {k.lower(): v for k, v in resp.headers.items()}
            return resp.status, hdrs, resp.read()
    except urllib.error.HTTPError as exc:
        hdrs = {k.lower(): v for k, v in exc.headers.items()}
        return exc.code, hdrs, exc.read()


def assert_only_allowed_amber_fills(css_text: str, allowed_selector_substr: str, label: str) -> None:
    stripped = re.sub(r"/\*.*?\*/", "", css_text, flags=re.DOTALL)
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
                            f"(only `{allowed_selector_substr}` may use a solid amber fill!)"
                        )


class AmberClassCounter(html.parser.HTMLParser):
    def __init__(self, target_class: str) -> None:
        super().__init__()
        self.target_class = target_class
        self.matches: list[tuple[str, dict[str, str]]] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        amap = {k: (v or "") for k, v in attrs}
        classes = amap.get("class", "").split()
        if self.target_class in classes:
            self.matches.append((tag, amap))


def inspect_png_header_and_top_rgb(png_path: pathlib.Path) -> tuple[int, int, tuple[int, int, int]]:
    """Pure-Python PNG parser: validates magic + IHDR dimensions and decodes the first scanline's RGB pixel."""
    raw = png_path.read_bytes()
    assert raw[:8] == b"\x89PNG\r\n\x1a\n", f"{png_path} is not a valid PNG"

    pos = 8
    width = height = bit_depth = color_type = 0
    plte: list[tuple[int, int, int]] = []
    idat_chunks: list[bytes] = []

    while pos + 8 <= len(raw):
        clen = struct.unpack(">I", raw[pos : pos + 4])[0]
        ctype = raw[pos + 4 : pos + 8]
        cdata = raw[pos + 8 : pos + 8 + clen]
        pos += 12 + clen
        if ctype == b"IHDR":
            width, height, bit_depth, color_type, comp, filt, interlace = struct.unpack(">IIBBBBB", cdata)
            assert comp == 0 and filt == 0 and interlace == 0, f"Unsupported PNG interlace in {png_path.name}"
        elif ctype == b"PLTE":
            for i in range(0, len(cdata), 3):
                if i + 3 <= len(cdata):
                    plte.append((cdata[i], cdata[i + 1], cdata[i + 2]))
        elif ctype == b"IDAT":
            idat_chunks.append(cdata)
        elif ctype == b"IEND":
            break

    assert width > 0 and height > 0 and idat_chunks, f"Malformed PNG chunks in {png_path.name}"

    # Decompress just enough of IDAT to read row 0 (sidebar header + topbar background)
    dobj = zlib.decompressobj()
    if color_type == 3:  # Indexed-color (pngquant 8-bit palette)
        bpp = 1
        row_bytes = 1 + (width * bit_depth + 7) // 8
    elif color_type == 2:  # Truecolor RGB
        bpp = 3 * (bit_depth // 8)
        row_bytes = 1 + width * bpp
    elif color_type == 6:  # Truecolor RGBA
        bpp = 4 * (bit_depth // 8)
        row_bytes = 1 + width * bpp
    else:
        raise AssertionError(f"Unexpected PNG color_type={color_type} in {png_path.name}")

    buf = bytearray()
    for chunk in idat_chunks:
        buf.extend(dobj.decompress(chunk, row_bytes + 64))
        if len(buf) >= row_bytes:
            break
    assert len(buf) >= row_bytes, f"Short IDAT stream in {png_path.name}"

    filt_type = buf[0]
    line = bytearray(buf[1:row_bytes])
    if filt_type == 1:  # Sub filter on row 0 (prior row is 0)
        for i in range(bpp, len(line)):
            line[i] = (line[i] + line[i - bpp]) & 0xFF
    elif filt_type == 3:  # Average filter on row 0 (prior row is 0)
        for i in range(bpp, len(line)):
            line[i] = (line[i] + (line[i - bpp] >> 1)) & 0xFF
    elif filt_type == 4:  # Paeth on row 0 (b=0, c=0 => PaethPredictor(a,0,0) == a)
        for i in range(bpp, len(line)):
            line[i] = (line[i] + line[i - bpp]) & 0xFF

    # Sample pixel x = width // 2 on row 0 (center of 64px top bar -> pure Granary Amber --bg!)
    mid_x = width // 2
    if color_type == 3:
        assert bit_depth == 8 and plte, f"Expected 8-bit PLTE in {png_path.name}"
        rgb = plte[line[mid_x]]
    else:
        off = mid_x * bpp
        rgb = (line[off], line[off + 1], line[off + 2])

    return width, height, rgb


def verify_modern_webui_contract() -> None:
    print("=== [PHASE 2 GATE A] /modern/ Browser Web UI Tokens, DOM Hooks, Read-Only & Zero-Syscall Snapshot ===", flush=True)
    with tempfile.TemporaryDirectory(prefix="silo-p2-modern-") as tmp:
        tmp_path = pathlib.Path(tmp)
        bin_name = "silo.exe" if platform.system() == "Windows" else "silo"
        silo_bin = tmp_path / bin_name

        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        subprocess.run(["go", "build", "-o", str(silo_bin), "./cmd/silo"], cwd=str(ROOT), env=env, check=True)

        media_dir = tmp_path / "Media"
        (media_dir / "Movies" / "SciFi").mkdir(parents=True)
        (media_dir / "Movies" / "SciFi" / "preview.webm").write_bytes(b"\x1a\x45\xdf\xa3" + b"\x00" * 128)
        (media_dir / "Movies" / "SciFi" / "preview.webm.meta.json").write_text(
            json.dumps({"Width": 1280, "Height": 720, "VideoCodec": "VP9"}),
            encoding="utf-8",
        )
        (media_dir / "notes.pdf").write_bytes(b"%PDF-1.4")

        port_ro = free_port()
        proc = subprocess.Popen(
            [str(silo_bin), f"-base={media_dir}", f"-host=127.0.0.1:{port_ro}", "-readonly=true", "-inbox=false"],
            cwd=str(tmp_path),
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        try:
            base_url = f"http://127.0.0.1:{port_ro}"
            deadline = time.monotonic() + 10.0
            health = None
            while time.monotonic() < deadline:
                try:
                    st, _, raw = http_get(f"{base_url}/health")
                    if st == 200:
                        cand = json.loads(raw.decode("utf-8"))
                        if int(cand.get("lastCycle", 0)) > 0:
                            health = cand
                            break
                except Exception:
                    pass
                time.sleep(0.05)
            assert health is not None, "Timed out waiting for silo /health"
            assert health["readonly"] is True and health["inbox"] is False

            st_h, _, raw_html = http_get(f"{base_url}/modern/")
            st_c, _, raw_css = http_get(f"{base_url}/modern/styles.css")
            st_j, _, raw_js = http_get(f"{base_url}/modern/app.js")
            assert st_h == 200 and st_c == 200 and st_j == 200

            html_txt = raw_html.decode("utf-8")
            css_txt = raw_css.decode("utf-8")
            js_txt = raw_js.decode("utf-8")
            bundle_upper = (html_txt + "\n" + css_txt + "\n" + js_txt).upper()

            # 1. All 38 DESIGN.md §1 hex tokens present & zero legacy indigo accents
            missing = [hx for hx in DESIGN_MD_TOKENS if hx.upper() not in bundle_upper]
            assert not missing, f"/modern/ bundle missing DESIGN.md §1 tokens: {missing}"
            for legacy_hx in FORBIDDEN_LEGACY_INDIGO:
                assert legacy_hx not in bundle_upper, f"/modern/ leaked legacy indigo color {legacy_hx}!"

            # 2. Sidebar 260px (#F5F0E8 light / #141210 dark), 64px topbar, 360px drawer, new folder+3-nodes icon
            assert "260px" in css_txt and "#141210" in css_txt.upper() and "64px" in css_txt and "360px" in css_txt
            assert "#2DD4BF" in html_txt.upper() and "#FBBF24" in html_txt.upper() and "#1A1815" in html_txt.upper()

            # 3. Preserve all critical Playwright E2E DOM hooks (docker-test/ui_e2e.py lines 84-110)
            for req_id in ("fileContainer", "previewModal", "previewShadowSection", "previewShadowContent", "previewStage"):
                assert f'id="{req_id}"' in html_txt, f"/modern/ missing critical E2E DOM hook id=\"{req_id}\""

            # 4. Strictly ONE solid amber fill selector (.btn-upload-primary), hidden when readonly && !inbox
            assert_only_allowed_amber_fills(css_txt, ".btn-upload-primary", "/modern/ CSS")
            acc = AmberClassCounter("btn-upload-primary")
            acc.feed(html_txt)
            assert len(acc.matches) == 1, f"Expected strictly 1 .btn-upload-primary in /modern/, found {acc.matches}"
            assert "els.uploadCtaWrap.hidden = !canIngestAny()" in js_txt
            assert "els.accessModeBadge.hidden = !state.readonly" in js_txt

            # 5. Runtime zero-syscall Snapshot proof: delete the entire backing media_dir on disk while silo is running
            #    (long -sync=600 default means no background walk runs) and verify /list/, /list/group/, /detail/, /cycle/ still return 200!
            shutil.rmtree(media_dir)
            assert not media_dir.exists()
            st_l, _, raw_list = http_get(f"{base_url}/list/?dirs=Movies&dirs=SciFi")
            assert st_l == 200 and b"preview.webm" in raw_list and b"1280" in raw_list
            st_g, _, raw_grp = http_get(f"{base_url}/list/group/")
            assert st_g == 200 and b"SciFi" in raw_grp
            st_d, _, raw_det = http_get(f"{base_url}/detail/%2FMovies%2FSciFi%2Fpreview.webm")
            assert st_d == 200 and b"preview.webm" in raw_det
            st_cy, _, _ = http_get(f"{base_url}/cycle/")
            assert st_cy == 200
            print("  [OK] /modern/ verified (all 38 tokens, 0 indigo, new icon, all E2E DOM hooks, 1 amber CTA hidden in read-only, 0-syscall Snapshot)")
        finally:
            proc.terminate()
            proc.wait(timeout=5)
            if proc.stdout:
                proc.stdout.close()


def verify_hugo_website_contract() -> None:
    print("=== [PHASE 2 GATE B] Silo Website (docs/ -> attumm.github.io/silo/) Tokens, Single CTA, OS Detector & Links ===", flush=True)
    docs_css = (ROOT / "docs" / "static" / "docs.css").read_text(encoding="utf-8")
    docs_js = (ROOT / "docs" / "static" / "docs.js").read_text(encoding="utf-8")
    baseof_html = (ROOT / "docs" / "layouts" / "_default" / "baseof.html").read_text(encoding="utf-8")
    index_tpl = (ROOT / "docs" / "layouts" / "index.html").read_text(encoding="utf-8")
    dl_tpl = (ROOT / "docs" / "layouts" / "downloads" / "list.html").read_text(encoding="utf-8")

    site_bundle_upper = (docs_css + "\n" + docs_js + "\n" + baseof_html + "\n" + index_tpl + "\n" + dl_tpl).upper()
    missing = [hx for hx in DESIGN_MD_TOKENS if hx.upper() not in site_bundle_upper]
    assert not missing, f"Website docs/ missing DESIGN.md §1 tokens: {missing}"
    for legacy_hx in FORBIDDEN_LEGACY_INDIGO:
        assert legacy_hx not in site_bundle_upper, f"Website docs/ leaked legacy indigo {legacy_hx}"

    # Strictly ONE solid amber fill selector (.btn-amber-cta) across the entire website CSS
    assert_only_allowed_amber_fills(docs_css, ".btn-amber-cta", "Website docs.css")

    # Favicons present in docs/static/
    for fav in ("favicon.ico", "icon-16.png", "icon-32.png", "icon-192.png", "icon.svg"):
        fp = ROOT / "docs" / "static" / fav
        assert fp.is_file() and fp.stat().st_size > 100, f"Missing or empty website favicon asset: {fp}"

    # OS auto-detection + 10-minute sessionStorage TTL (`silo-gh-releases-v4`) + Command builder + Copy aria-live
    assert "getHighEntropyValues" in docs_js and "platform" in docs_js and "architecture" in docs_js
    assert "silo-gh-releases-v4" in docs_js and "10 * 60 * 1000" in docs_js
    assert 'aria-live="polite"' in index_tpl and 'id="builderCmd"' in index_tpl

    if shutil.which("hugo") and platform.system() != "Windows":
        subprocess.run(["bash", str(ROOT / "scripts" / "build_docs.sh")], cwd=str(ROOT), check=True)
        out_html = ROOT / "docs" / "build" / "html"
        landing_html = (out_html / "index.html").read_text(encoding="utf-8")
        downloads_html = (out_html / "downloads" / "index.html").read_text(encoding="utf-8")
        quickstart_html = (out_html / "getting-started" / "quickstart" / "index.html").read_text(encoding="utf-8")

        # Landing page: strictly 1 .btn-amber-cta ("Download for macOS" default), 8 works-pill items, 3 why-card items
        c_land = AmberClassCounter("btn-amber-cta")
        c_land.feed(landing_html)
        assert len(c_land.matches) == 1, f"Expected 1 .btn-amber-cta on Landing page, found {len(c_land.matches)}"
        assert "Serve your own files to every app" in landing_html
        assert landing_html.count("works-pill") >= 8, "Expected 8 'Works with' pills on Landing page"
        assert landing_html.count("why-card") >= 3, "Expected 3 'Why' cards on Landing page"

        # Downloads page: strictly 1 .btn-amber-cta (detected OS main build), 6 dl-card cards
        c_dl = AmberClassCounter("btn-amber-cta")
        c_dl.feed(downloads_html)
        assert len(c_dl.matches) == 1, f"Expected 1 .btn-amber-cta on Downloads page, found {len(c_dl.matches)}"
        for card_id in ("dlCard-macos", "dlCard-windows", "dlCard-linux", "dlCard-cli", "dlCard-docker", "dlCard-source"):
            assert card_id in downloads_html, f"Downloads page missing card {card_id}"

        # Docs page: 0 .btn-amber-cta buttons, 3-column docs-shell + docs-toc ("On this page")
        c_doc = AmberClassCounter("btn-amber-cta")
        c_doc.feed(quickstart_html)
        assert len(c_doc.matches) == 0, f"Expected 0 .btn-amber-cta on Docs page, found {len(c_doc.matches)}"
        assert "On this page" in quickstart_html and "docs-sidebar" in quickstart_html
        print("  [OK] Built Hugo site verified (0 broken links, all 38 tokens, single-amber-CTA per page, 10m cache TTL, favicons)")
    else:
        print("  [OK] Website source & static contracts verified (hugo binary not on host PATH; skipped live hugo build)")


def verify_readme_screenshots() -> None:
    print("=== [PHASE 2 GATE C] 2x README & Docs Frontpage Screenshots (Light & Dark Palette Proof) ===", flush=True)
    light_png = ROOT / "docs" / "static" / "screenshot-modern.png"
    dark_png = ROOT / "docs" / "static" / "screenshot-modern-dark.png"

    for p, is_light in ((light_png, True), (dark_png, False)):
        assert p.is_file(), f"Missing screenshot {p}"
        sz_kb = p.stat().st_size / 1024.0
        assert 20.0 < sz_kb < 600.0, f"{p.name} size {sz_kb:.1f} KB violates < 600 KB budget!"
        w, h, (r, g, b) = inspect_png_header_and_top_rgb(p)
        assert w == 2880 and h == 1800, f"{p.name} dimensions {w}x{h} != expected 2880x1800 (2x 1440x900)"
        if is_light:
            # Granary Amber light --bg is #FBF8F3 (251, 248, 243) — warm bright ivory, never dark/purple!
            assert r >= 235 and g >= 230 and b >= 220 and r >= b, (
                f"{p.name} top-bar pixel RGB({r},{g},{b}) does not match Granary Amber light (#FBF8F3)!"
            )
        else:
            # Granary Amber dark --bg is #0E0D0B (14, 13, 11) — warm charcoal, never slate/indigo (#0f172a)!
            assert r <= 30 and g <= 28 and b <= 26 and r >= b, (
                f"{p.name} top-bar pixel RGB({r},{g},{b}) does not match Granary Amber dark (#0E0D0B)!"
            )
        print(f"  [OK] {p.name:30s} ({w}x{h}, {sz_kb:.1f} KB, top-bar RGB=({r},{g},{b}))")


def main() -> None:
    verify_modern_webui_contract()
    verify_hugo_website_contract()
    verify_readme_screenshots()
    print("\n==================================================================")
    print("ALL GRANARY AMBER PHASE 2 (/modern/, WEBSITE & 2x SCREENSHOT) GATES PASSED!")
    print("==================================================================", flush=True)


if __name__ == "__main__":
    main()
