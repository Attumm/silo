#!/usr/bin/env python3
"""
Headless Chromium Playwright E2E Quality Gate across ALL 6 bundled Silo Web UIs:
  - /             (Chooser landing page)
  - /modern/      (Featured full workspace: folders, sizes, dates, ShadowMeta ffprobe tags, <video> + WebVTT <track>, deep-link)
  - /themeforest/ (SaaS cloud drive: verifies real KB/MB sizes — never '—', real dates — never '1970', and playable <video>)
  - /codrops/     (Editorial index/gallery: verifies real sizes — never '—', real dates — never '1970', theater <video>)
  - /classic/     (Minimal grid/list: folder drill-down, sizes, <video> dialog)
  - /legacy/      (Embedded Vue 2 UI: zero JS TypeErrors, renders indexed items in Docker)

Fails immediately on ANY uncaught pageerror, console.error, HTTP >= 400 asset/API response,
leaked sidecar (.meta.json / .cover.jpg), '—' file size, '1970' date, or broken HTML5 <video>.
"""
import os
import sys
from playwright.sync_api import sync_playwright

SILO_URL = os.environ.get("SILO_URL", "http://silo:8000")


def attach_strict_guards(page, route_label: str, errors: list[str]) -> None:
    page.on("pageerror", lambda exc: errors.append(f"[{route_label}] uncaught pageerror: {exc}"))

    def on_console(msg):
        if msg.type == "error":
            errors.append(f"[{route_label}] console.error: {msg.text}")

    def on_response(resp):
        # Ignore external CDN font/icon failures if offline, enforce strict <400 on Silo origin
        if resp.url.startswith(SILO_URL) and resp.status >= 400:
            errors.append(f"[{route_label}] HTTP {resp.status} on {resp.url}")

    page.on("console", on_console)
    page.on("response", on_response)


def assert_no_sidecar_leak(text: str, route_label: str) -> None:
    assert ".meta.json" not in text, f"[{route_label}] leaked .meta.json in DOM!"
    assert ".cover.jpg" not in text, f"[{route_label}] leaked .cover.jpg sidecar in DOM!"


def run_ui_e2e() -> None:
    print("\n=== [GATE 3] Headless Chromium Playwright E2E Across All 6 Web Frontends ===", flush=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(headless=True)

        # 1. Root Responsive Granary Amber Web UI (/) — Phone (390x844) & Tablet (1180x820)
        ctx = browser.new_context(viewport={"width": 390, "height": 844})
        page = ctx.new_page()
        errs: list[str] = []
        attach_strict_guards(page, "/ (phone)", errs)
        page.goto(f"{SILO_URL}/", wait_until="networkidle")
        page.locator(".file-item", has_text="Movies").wait_for(timeout=10000)
        assert "Connected" in page.locator("#phoneConnLabel").inner_text()
        assert_no_sidecar_leak(page.locator("#fileList").inner_text(), "/ (phone)")
        page.locator(".file-item", has_text="Movies").click()
        page.locator(".file-item", has_text="SciFi").wait_for(timeout=10000)
        page.locator(".file-item", has_text="SciFi").click()
        p_vid = page.locator(".file-item", has_text="preview.webm")
        p_vid.wait_for(timeout=10000)
        p_vid.click()
        page.wait_for_function(
            "() => { const v = document.querySelector('#mediaStage video'); return v && v.readyState >= 2 && v.videoWidth === 1280; }",
            timeout=10000,
        )
        page.locator("#playerMoreBtn").click()
        page.locator("#openInSheet:not([hidden])").wait_for(timeout=5000)
        assert "VLC" in page.locator("#openInList").inner_text()
        page.locator("#cancelSheetBtn").click()
        assert not errs, f"Errors on / (phone): {errs}"
        ctx.close()

        ctx_tab = browser.new_context(viewport={"width": 1180, "height": 820})
        page_tab = ctx_tab.new_page()
        errs_tab: list[str] = []
        attach_strict_guards(page_tab, "/ (tablet)", errs_tab)
        page_tab.goto(f"{SILO_URL}/", wait_until="networkidle")
        page_tab.locator("#categoryRail").wait_for(timeout=10000)
        page_tab.locator(".file-item", has_text="Movies").wait_for(timeout=10000)
        assert not errs_tab, f"Errors on / (tablet): {errs_tab}"
        ctx_tab.close()
        print("  [OK] / (Granary Amber Phone 390x844 + Tablet 1180x820, 1280x720 <video> decoded, Open in… sheet, 0 errors)")

        # 2. /modern/ (Full 360 UI + Deep-link into Movies/SciFi + preview.webm player + WebVTT + enriched ShadowMeta)
        ctx = browser.new_context()
        page = ctx.new_page()
        errs = []
        attach_strict_guards(page, "/modern/", errs)
        deep_url = f"{SILO_URL}/modern/?dirs=Movies&dirs=SciFi&open=%2Fdetail%2F%252FMovies%252FSciFi%252Fpreview.webm"
        page.goto(deep_url, wait_until="networkidle")
        page.wait_for_selector("#previewModal[open]", timeout=10000)
        body_txt = page.locator("body").inner_text()
        file_grid_txt = page.locator("#fileContainer").inner_text()
        assert_no_sidecar_leak(file_grid_txt, "/modern/")
        assert ".cover.jpg" not in body_txt, "[/modern/] leaked .cover.jpg in DOM!"
        assert "1970" not in body_txt, f"[/modern/] rendered 1970 epoch bug: {body_txt}"
        # Verify ffprobe-enriched ShadowMeta chips render in /modern/ modal sidebar!
        shadow_visible = page.locator("#previewShadowSection").is_visible()
        shadow_txt = page.locator("#previewShadowContent").inner_text()
        assert shadow_visible and "1280×720" in shadow_txt, f"[/modern/] missing enriched ShadowMeta chips: visible={shadow_visible} txt={shadow_txt}"
        # Verify HTML5 <video> actually decodes 1280x720 frames (readyState >= 2) and has <track> subtitle
        page.wait_for_function(
            "() => { const v = document.querySelector('#previewStage video'); return v && v.readyState >= 2 && v.videoWidth === 1280; }",
            timeout=10000,
        )
        assert page.locator("#previewStage video track").count() == 1, "[/modern/] missing WebVTT <track>"
        assert not errs, f"Errors on /modern/: {errs}"
        ctx.close()
        print("  [OK] /modern/ (Deep-link, 1280x720 <video> decoded, WebVTT <track>, ffprobe ShadowMeta chips, 0 errors)")

        # 3. /themeforest/ (Previously broken: sizes were '—', dates were 'Jan 21, 1970', <video> loaded HTML /video/!)
        ctx = browser.new_context()
        page = ctx.new_page()
        errs = []
        attach_strict_guards(page, "/themeforest/", errs)
        page.goto(f"{SILO_URL}/themeforest/", wait_until="networkidle")
        page.wait_for_selector(".file-card", timeout=10000)
        # Drill into Movies -> SciFi
        page.locator(".file-card", has_text="Movies").click()
        page.locator(".file-card", has_text="SciFi").wait_for(timeout=10000)
        page.locator(".file-card", has_text="SciFi").click()
        vid_card = page.locator(".file-card", has_text="preview.webm")
        vid_card.wait_for(timeout=10000)
        card_meta = vid_card.locator(".card-meta").inner_text()
        assert "KB" in card_meta or "MB" in card_meta, f"[/themeforest/] broken file size (expected KB/MB): {card_meta}"
        assert "1970" not in card_meta and "—" not in card_meta, f"[/themeforest/] broken date/size: {card_meta}"
        view_size = page.locator("#viewSize").inner_text()
        assert "KB" in view_size or "MB" in view_size, f"[/themeforest/] broken #viewSize total: {view_size}"
        assert_no_sidecar_leak(page.locator("#fileContainer").inner_text(), "/themeforest/")
        # Click preview.webm and prove <video> actually decodes 1280x720 video bytes (not /video/ HTML!)
        vid_card.click()
        page.wait_for_selector("#previewModal[open] video", timeout=10000)
        page.wait_for_function(
            "() => { const v = document.querySelector('#previewModal video'); return v && v.readyState >= 2 && v.videoWidth === 1280 && v.currentSrc.includes('/content/'); }",
            timeout=10000,
        )
        assert not errs, f"Errors on /themeforest/: {errs}"
        ctx.close()
        print("  [OK] /themeforest/ (Real KB/MB sizes, real dates, #viewSize sum, 1280x720 <video> decoded, 0 errors)")

        # 4. /codrops/ (Previously broken: sizes were '—' and dates were '1970-01-21')
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        page = ctx.new_page()
        errs = []
        attach_strict_guards(page, "/codrops/", errs)
        page.goto(f"{SILO_URL}/codrops/", wait_until="networkidle")
        page.wait_for_selector(".index-row", timeout=10000)
        page.locator(".index-row", has_text="Movies").click()
        page.locator(".index-row", has_text="SciFi").wait_for(timeout=10000)
        page.locator(".index-row", has_text="SciFi").click()
        vid_row = page.locator(".index-row", has_text="preview.webm")
        vid_row.wait_for(timeout=10000)
        vid_row.scroll_into_view_if_needed()
        row_size = vid_row.locator(".index-row__size").inner_text()
        row_date = vid_row.locator(".index-row__date").inner_text()
        assert ("KB" in row_size or "MB" in row_size) and "—" not in row_size, f"[/codrops/] broken size: {row_size}"
        assert "1970" not in row_date and len(row_date) == 10, f"[/codrops/] broken date: {row_date}"
        assert_no_sidecar_leak(page.locator("#index-list").inner_text(), "/codrops/")
        vid_row.click()
        page.wait_for_function(
            "() => { const v = document.querySelector('#theater-stage video'); return v && v.readyState >= 2 && v.videoWidth === 1280; }",
            timeout=10000,
        )
        assert not errs, f"Errors on /codrops/: {errs}"
        ctx.close()
        print("  [OK] /codrops/ (Real KB/MB sizes, ISO dates != 1970, theater 1280x720 <video> decoded, 0 errors)")

        # 5. /classic/
        ctx = browser.new_context()
        page = ctx.new_page()
        errs = []
        attach_strict_guards(page, "/classic/", errs)
        page.goto(f"{SILO_URL}/classic/", wait_until="networkidle")
        page.wait_for_selector(".card", timeout=10000)
        page.locator(".card", has_text="Movies").click()
        page.locator(".card", has_text="SciFi").wait_for(timeout=10000)
        page.locator(".card", has_text="SciFi").click()
        c_card = page.locator(".card", has_text="preview.webm")
        c_card.wait_for(timeout=10000)
        assert "KB" in c_card.inner_text(), f"[/classic/] missing KB size: {c_card.inner_text()}"
        assert_no_sidecar_leak(page.locator("#file-list").inner_text(), "/classic/")
        c_card.click()
        page.wait_for_function(
            "() => { const v = document.querySelector('#preview-body video'); return v && v.readyState >= 2 && v.videoWidth === 1280; }",
            timeout=10000,
        )
        assert not errs, f"Errors on /classic/: {errs}"
        ctx.close()
        print("  [OK] /classic/ (Folder drill-down, KB sizes, 1280x720 <video> decoded, 0 errors)")

        # 6. /legacy/ (Previously 404 in Docker + 4 fatal Vue/setInterval TypeErrors!)
        ctx = browser.new_context()
        page = ctx.new_page()
        errs = []
        attach_strict_guards(page, "/legacy/", errs)
        resp = page.goto(f"{SILO_URL}/legacy/", wait_until="networkidle")
        assert resp is not None and resp.status == 200, f"[/legacy/] HTTP status {resp.status if resp else None}"
        page.wait_for_function(
            "() => document.querySelectorAll('.box4 li').length > 0",
            timeout=10000,
        )
        assert not errs, f"Errors on /legacy/: {errs}"
        ctx.close()
        print("  [OK] /legacy/ (HTTP 200 embedded in Docker, Vue mounted items, 0 JS errors)")

        browser.close()


if __name__ == "__main__":
    run_ui_e2e()
