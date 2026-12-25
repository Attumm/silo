/* ==========================================================================
   Silo Website & Documentation Interactive Scripts (Zero Dependencies)
   Source of truth: design/DESIGN.md §1 & §5 + scripts/e2e_artifacts.py A19 parity
   ========================================================================== */
(function () {
  "use strict";

  var body = document.body;
  var repo = (body && body.getAttribute("data-repo")) || "Attumm/silo";
  var fallbackVer = ((body && body.getAttribute("data-version")) || "1.2.1").replace(/^v/, "");
  var downloadsUrl = (body && body.getAttribute("data-downloads-url")) || "/silo/downloads/";

  // -------------------------------------------------------------------------
  // 1. Light / Dark Theme Toggle (persisted in localStorage)
  // -------------------------------------------------------------------------
  function isDarkActive() {
    var cur = document.documentElement.getAttribute("data-theme");
    if (cur === "dark") return true;
    if (cur === "light") return false;
    return Boolean(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
  }

  function toggleTheme() {
    var next = isDarkActive() ? "light" : "dark";
    document.documentElement.setAttribute("data-theme", next);
    try { localStorage.setItem("silo-docs-theme", next); } catch (e) {}
  }

  var themeBtn = document.getElementById("themeToggle");
  var mobileThemeBtn = document.getElementById("mobileThemeBtn");
  if (themeBtn) themeBtn.addEventListener("click", toggleTheme);
  if (mobileThemeBtn) mobileThemeBtn.addEventListener("click", toggleTheme);

  // -------------------------------------------------------------------------
  // 2. Phone Full-Height Nav Sheet & Docs Sidebar Drawer
  // -------------------------------------------------------------------------
  var mobileMenuBtn = document.getElementById("mobileMenuBtn");
  var mobileMenuCloseBtn = document.getElementById("mobileMenuCloseBtn");
  var mobileNavSheet = document.getElementById("mobileNavSheet");

  function setMobileSheetOpen(open) {
    if (!mobileNavSheet) return;
    mobileNavSheet.hidden = !open;
    if (mobileMenuBtn) mobileMenuBtn.setAttribute("aria-expanded", open ? "true" : "false");
  }
  if (mobileMenuBtn) mobileMenuBtn.addEventListener("click", function () { setMobileSheetOpen(true); });
  if (mobileMenuCloseBtn) mobileMenuCloseBtn.addEventListener("click", function () { setMobileSheetOpen(false); });

  var docsMenuBtn = document.getElementById("docsMenuBtn");
  var docsDrawerClose = document.getElementById("docsDrawerClose");
  var docsSidebar = document.getElementById("docsSidebar");
  var docsDrawerScrim = document.getElementById("docsDrawerScrim");

  function setDocsDrawerOpen(open) {
    if (!docsSidebar) return;
    docsSidebar.classList.toggle("is-open", open);
    if (docsDrawerScrim) docsDrawerScrim.hidden = !open;
    if (docsMenuBtn) docsMenuBtn.setAttribute("aria-expanded", open ? "true" : "false");
  }
  if (docsMenuBtn) docsMenuBtn.addEventListener("click", function () { setDocsDrawerOpen(!docsSidebar.classList.contains("is-open")); });
  if (docsDrawerClose) docsDrawerClose.addEventListener("click", function () { setDocsDrawerOpen(false); });
  if (docsDrawerScrim) docsDrawerScrim.addEventListener("click", function () { setDocsDrawerOpen(false); });

  // -------------------------------------------------------------------------
  // 3. Prose Enhancements: Anchored H2s, Tip/Warning Callouts & Copy Buttons
  // -------------------------------------------------------------------------
  document.querySelectorAll(".prose h2[id]").forEach(function (h2) {
    if (h2.querySelector(".heading-anchor")) return;
    var a = document.createElement("a");
    a.className = "heading-anchor";
    a.href = "#" + h2.id;
    a.setAttribute("aria-label", "Link to section " + h2.textContent);
    a.textContent = "#";
    h2.appendChild(a);
  });

  document.querySelectorAll(".prose blockquote").forEach(function (bq) {
    var txt = (bq.textContent || "").trim();
    if (/^(warning|caution|important)\b/i.test(txt)) {
      bq.classList.add("callout-warning");
    }
  });

  // Token-color prose shell code blocks & attach accessible Copy buttons
  // Note: Hugo Chroma wraps lines in <span class="line"><span class="cl">, so guard on data-hl="1", not generic <span>.
  function highlightShellCode(codeEl) {
    if (!codeEl || codeEl.getAttribute("data-hl") === "1") return;
    var raw = (codeEl.textContent || "").replace(/\n$/, "");
    var lines = raw.split("\n");
    var htmlLines = lines.map(function (ln) {
      var trimmed = ln.trim();
      if (trimmed.indexOf("#") === 0) {
        return '<span class="tok-comment">' + escapeHtml(ln) + "</span>";
      }
      var tokens = [];
      function stash(cls, text) {
        var idx = tokens.length;
        tokens.push('<span class="' + cls + '">' + escapeHtml(text) + "</span>");
        return "\u0000" + idx + "\u0000";
      }
      var work = ln;
      // 1. Trailing inline comments (`  # ...`)
      var trailingComment = "";
      var cm = work.match(/(\s+#.*)$/);
      if (cm) {
        trailingComment = stash("tok-comment", cm[1]);
        work = work.slice(0, work.length - cm[1].length);
      }
      // 2. Quoted strings ("..." or '...')
      work = work.replace(/"[^"\n]*"|'[^'\n]*'/g, function (m) {
        return stash("tok-str", m);
      });
      // 3. Leading command or ENV=val prefix + command (including piped `| sh`)
      work = work.replace(/^(\s*(?:[A-Z_][A-Z0-9_]*=[^\s]+\s+)*)(silo-desktop|silo|docker\s+run|docker|curl|brew|scoop|go\s+install|vlc|mpv|xattr|sh)\b/, function (_, pre, cmd) {
        return pre + stash("tok-cmd", cmd);
      });
      work = work.replace(/(\|\s*)(sh)\b/g, function (_, pipe, cmd) {
        return pipe + stash("tok-cmd", cmd);
      });
      // 4. Flags (`-base`, `--cask`, `-readonly=true`, etc.)
      work = work.replace(/(^|\s)(--?[a-zA-Z0-9_-]+(?:=[^\s\\\u0000]+)?)/g, function (_, sp, flg) {
        return sp + stash("tok-flag", flg);
      });
      // 5. Bare URLs, paths, and host:port tokens
      work = work.replace(/(^|\s)((?:https?:\/\/|~\/|\/|\.\.?\/)[^\s\\\u0000]+|\d+\.\d+\.\d+\.\d+(?::\d+)?[^\s\\\u0000]*)/g, function (_, sp, pth) {
        return sp + stash("tok-str", pth);
      });
      var escaped = escapeHtml(work + trailingComment);
      return escaped.replace(/\u0000(\d+)\u0000/g, function (_, n) {
        return tokens[Number(n)] || "";
      });
    });
    codeEl.innerHTML = htmlLines.join("\n");
    codeEl.setAttribute("data-hl", "1");
  }

  function escapeHtml(s) {
    return String(s || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function copyWithFeedback(btn, text) {
    var done = function () {
      btn.textContent = "Copied ✓";
      btn.classList.add("is-copied");
      clearTimeout(btn._copyTimer);
      btn._copyTimer = setTimeout(function () {
        btn.textContent = "Copy";
        btn.classList.remove("is-copied");
      }, 2000);
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(done).catch(function () {});
      return;
    }
    var ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); done(); } catch (e) {}
    document.body.removeChild(ta);
  }

  document.querySelectorAll(".prose pre").forEach(function (pre) {
    var code = pre.querySelector("code");
    if (code) {
      var cls = code.className || "";
      if (!cls || /bash|sh|shell|zsh|powershell/i.test(cls)) {
        highlightShellCode(code);
      }
    }
    if (pre.querySelector(".copy-btn")) return;
    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "copy-btn";
    btn.setAttribute("aria-live", "polite");
    btn.textContent = "Copy";
    btn.addEventListener("click", function () {
      var txt = (code ? code.innerText : pre.innerText).trim();
      copyWithFeedback(btn, txt);
    });
    pre.appendChild(btn);
  });

  document.querySelectorAll("[data-copy-cmd]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      copyWithFeedback(btn, btn.getAttribute("data-copy-cmd") || "");
    });
  });

  // -------------------------------------------------------------------------
  // 4. Docs "On this page" Scroll-Spy TOC
  // -------------------------------------------------------------------------
  var tocNav = document.querySelector("#docsToc nav");
  if (tocNav) {
    var tocLinks = Array.prototype.slice.call(tocNav.querySelectorAll('a[href^="#"]'));
    var headings = tocLinks.map(function (a) {
      var id = decodeURIComponent(a.getAttribute("href").slice(1));
      return document.getElementById(id);
    }).filter(Boolean);

    function updateScrollSpy() {
      if (!headings.length) return;
      var scrollY = window.scrollY + 110;
      var activeId = headings[0].id;
      for (var i = 0; i < headings.length; i++) {
        if (headings[i].offsetTop <= scrollY) {
          activeId = headings[i].id;
        }
      }
      tocLinks.forEach(function (a) {
        var isMatch = decodeURIComponent(a.getAttribute("href").slice(1)) === activeId;
        a.classList.toggle("is-active", isMatch);
      });
    }
    window.addEventListener("scroll", updateScrollSpy, { passive: true });
    updateScrollSpy();
  }

  // -------------------------------------------------------------------------
  // 5. OS & Architecture Auto-Detector + 10-Minute sessionStorage Release Cache
  //    NOTE: Keep exact 1-to-1 release filename templates verified by scripts/e2e_artifacts.py A19!
  // -------------------------------------------------------------------------
  var platforms = [
    { id: "darwin_arm64",  osGroup: "macos",   osName: "macOS",   archLabel: "Apple Silicon", ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-macOS-arm64.dmg"; } },
    { id: "darwin_amd64",  osGroup: "macos",   osName: "macOS",   archLabel: "Intel",         ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-macOS-amd64.dmg"; } },
    { id: "windows_amd64", osGroup: "windows", osName: "Windows", archLabel: "x64",           ext: "zip",    desktopFile: function (v) { return "Silo-" + v + "-Windows-x64.exe"; } },
    { id: "windows_arm64", osGroup: "windows", osName: "Windows", archLabel: "ARM64",         ext: "zip",    desktopFile: function (v) { return "Silo-" + v + "-Windows-arm64.exe"; } },
    { id: "linux_amd64",   osGroup: "linux",   osName: "Linux",   archLabel: "AppImage",      ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-Linux-x86_64.AppImage"; } },
    { id: "linux_arm64",   osGroup: "linux",   osName: "Linux",   archLabel: "ARM64 AppImage",ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-Linux-aarch64.AppImage"; } },
    { id: "linux_armv7",   osGroup: "linux",   osName: "Linux",   archLabel: "ARMv7",         ext: "tar.gz", desktopFile: null }
  ];

  var desktopInstallers = [
    { key: "macos-arm64",          fn: function (v) { return "Silo-" + v + "-macOS-arm64.dmg"; } },
    { key: "macos-amd64",          fn: function (v) { return "Silo-" + v + "-macOS-amd64.dmg"; } },
    { key: "windows-x64",          fn: function (v) { return "Silo-" + v + "-Windows-x64.exe"; } },
    { key: "windows-arm64",        fn: function (v) { return "Silo-" + v + "-Windows-arm64.exe"; } },
    { key: "linux-appimage",       fn: function (v) { return "Silo-" + v + "-Linux-x86_64.AppImage"; } },
    { key: "linux-deb",            fn: function (v) { return "silo-desktop_" + v + "_amd64.deb"; } },
    { key: "linux-arm64-appimage", fn: function (v) { return "Silo-" + v + "-Linux-aarch64.AppImage"; } },
    { key: "linux-arm64-deb",      fn: function (v) { return "silo-desktop_" + v + "_arm64.deb"; } }
  ];

  function findPlatform(id) {
    for (var i = 0; i < platforms.length; i++) {
      if (platforms[i].id === id) return platforms[i];
    }
    return platforms[0];
  }

  function isMobileVisitor() {
    if (window.innerWidth < 600) return true;
    var ua = String(navigator.userAgent || "");
    return /iphone|ipod|android.*mobile|windows phone/i.test(ua);
  }

  function isIntelMacGPU() {
    try {
      var canvas = document.createElement("canvas");
      var gl = canvas.getContext("webgl") || canvas.getContext("experimental-webgl");
      if (!gl) return false;
      var dbg = gl.getExtension("WEBGL_debug_renderer_info");
      if (!dbg) return false;
      var renderer = String(gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL) || "");
      if (/Intel|AMD|Radeon/i.test(renderer) && !/Apple M/i.test(renderer)) {
        return true;
      }
    } catch (e) {}
    return false;
  }

  function detectPlatformSync() {
    var ua = String(navigator.userAgent || "");
    var plat = String((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "");
    var combined = (plat + " " + ua).toLowerCase();

    if (combined.indexOf("win") !== -1) {
      if (/arm64|aarch64|woa/i.test(combined)) return "windows_arm64";
      return "windows_amd64";
    }
    if (combined.indexOf("mac") !== -1 && !(navigator.maxTouchPoints > 1 && /ipad|mobile/i.test(ua))) {
      return isIntelMacGPU() ? "darwin_amd64" : "darwin_arm64";
    }
    if (combined.indexOf("linux") !== -1 || combined.indexOf("x11") !== -1) {
      if (/aarch64|arm64/i.test(combined)) return "linux_arm64";
      if (/armv7|armhf/i.test(combined)) return "linux_armv7";
      return "linux_amd64";
    }
    return "darwin_arm64";
  }

  var currentTargetId = detectPlatformSync();
  var releaseState = {
    tag: "v" + fallbackVer,
    ver: fallbackVer,
    publishedLabel: "",
    assetsByName: {}
  };

  function urlForFile(fname) {
    if (releaseState.assetsByName[fname]) {
      return releaseState.assetsByName[fname];
    }
    return "https://github.com/" + repo + "/releases/download/" + releaseState.tag + "/" + fname;
  }

  function cliUrlFor(platObj) {
    return urlForFile("silo_" + releaseState.ver + "_" + platObj.id + "." + platObj.ext);
  }

  function osIconSvg(osGroup) {
    if (osGroup === "windows") {
      return '<svg viewBox="0 0 20 20" width="18" height="18" fill="currentColor"><path d="M2.5 4.2L9.2 3.3v6.2H2.5V4.2Zm7.6-1L17.5 2.2v7.3h-7.4V3.2ZM2.5 10.4h6.7v6.3L2.5 15.8v-5.4Zm7.6 0h7.4v7.4l-7.4-1v-6.4Z"/></svg>';
    }
    if (osGroup === "linux") {
      return '<svg viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M10 3.5v9m0 0l-3.5-3.5M10 12.5l3.5-3.5M3.5 15.5h13"/></svg>';
    }
    return '<svg viewBox="0 0 20 20" width="18" height="18" fill="currentColor"><path d="M13.6 10.6c0-2 1.6-3 1.7-3.1-.9-1.4-2.4-1.6-2.9-1.6-1.2-.1-2.4.7-3 .7-.6 0-1.6-.7-2.6-.7-1.4 0-2.6.8-3.3 2-1.4 2.5-.4 6.1 1 8.1.7 1 1.5 2.1 2.6 2 1 0 1.4-.7 2.7-.7 1.2 0 1.6.7 2.7.7 1.1 0 1.8-1 2.5-2 .8-1.1 1.1-2.2 1.1-2.3-.1 0-2.5-1-2.5-3.1ZM11.6 4.6c.6-.7 1-1.7.9-2.6-.9 0-1.9.6-2.5 1.3-.5.6-1 1.6-.9 2.5 1 .1 2-.5 2.5-1.2Z"/></svg>';
  }

  function renderDownloadSurfaces() {
    var active = findPlatform(currentTargetId);
    var desktopPlat = active.desktopFile ? active : findPlatform("linux_arm64");
    var desktopFilename = desktopPlat.desktopFile(releaseState.ver);

    // Update live version badges across nav, hero, and downloads page
    document.querySelectorAll("[data-live-version]").forEach(function (el) {
      el.textContent = "v" + releaseState.ver;
    });

    // A. Landing Page Hero CTA
    var heroBtn = document.getElementById("heroDownloadBtn");
    var heroLabel = document.getElementById("heroDownloadLabel");
    var heroIcon = document.getElementById("heroDownloadIcon");
    var heroArch = document.getElementById("heroArchText");

    if (heroBtn && heroLabel) {
      if (isMobileVisitor()) {
        heroBtn.href = downloadsUrl;
        heroLabel.textContent = "Get it for your computer →";
        if (heroIcon) heroIcon.hidden = true;
        if (heroArch) heroArch.textContent = "macOS · Windows · Linux";
      } else {
        heroBtn.href = urlForFile(desktopFilename);
        heroLabel.textContent = "Download for " + desktopPlat.osName;
        if (heroIcon) {
          heroIcon.hidden = false;
          heroIcon.innerHTML = osIconSvg(desktopPlat.osGroup);
        }
        if (heroArch) heroArch.textContent = desktopPlat.archLabel;
      }
    }

    // B. Dedicated Downloads Page (/downloads/)
    var dlPage = document.getElementById("downloadsPage");
    if (dlPage) {
      // Wire all 8 desktop installer buttons to live/fallback URLs
      var installerMap = {};
      desktopInstallers.forEach(function (inst) {
        var fn = inst.fn(releaseState.ver);
        installerMap[inst.key] = urlForFile(fn);
      });

      dlPage.querySelectorAll("[data-dl-asset]").forEach(function (a) {
        var k = a.getAttribute("data-dl-asset");
        if (installerMap[k]) a.href = installerMap[k];
        // Reset all buttons to outline first so strictly ONE button gets .btn-amber-cta!
        a.classList.remove("btn-amber-cta");
        a.classList.add("btn-outline-site");
      });

      // Wire all CLI archive links
      platforms.forEach(function (p) {
        var u = cliUrlFor(p);
        dlPage.querySelectorAll('[data-dl-cli="' + p.id + '"]').forEach(function (a) {
          a.href = u;
        });
      });

      // Highlight the detected OS card & make its primary build the single amber CTA on the page
      var primaryKeyByTarget = {
        darwin_arm64:  "macos-arm64",
        darwin_amd64:  "macos-amd64",
        windows_amd64: "windows-x64",
        windows_arm64: "windows-arm64",
        linux_amd64:   "linux-appimage",
        linux_arm64:   "linux-arm64-appimage",
        linux_armv7:   "linux-arm64-appimage"
      };
      var chosenAssetKey = primaryKeyByTarget[currentTargetId] || "macos-arm64";
      var chosenOsGroup = desktopPlat.osGroup || "macos";

      dlPage.querySelectorAll("[data-os-card]").forEach(function (card) {
        var isDet = card.getAttribute("data-os-card") === chosenOsGroup;
        card.classList.toggle("is-detected", isDet);
        var badge = card.querySelector("[data-detected-badge]");
        if (badge) badge.hidden = !isDet;
      });

      var primaryBtn = dlPage.querySelector('[data-dl-asset="' + chosenAssetKey + '"]');
      if (primaryBtn) {
        primaryBtn.classList.remove("btn-outline-site");
        primaryBtn.classList.add("btn-amber-cta");
      }

      var relNotes = document.getElementById("releaseNotesLink");
      if (relNotes) relNotes.href = "https://github.com/" + repo + "/releases/tag/" + releaseState.tag;
      var relDate = document.getElementById("releaseDateText");
      if (relDate && releaseState.publishedLabel) relDate.textContent = "Released " + releaseState.publishedLabel;
      var srcTar = document.getElementById("sourceTarballLink");
      if (srcTar) srcTar.href = "https://github.com/" + repo + "/archive/refs/tags/" + releaseState.tag + ".tar.gz";
      var goInst = document.getElementById("goInstallSnippet");
      if (goInst) goInst.textContent = "go install github.com/Attumm/silo/cmd/silo@" + releaseState.tag;
      var sumsLink = document.getElementById("checksumsFooterLink");
      if (sumsLink) sumsLink.href = urlForFile("SHA256SUMS");
    }
  }

  renderDownloadSurfaces();
  window.addEventListener("resize", renderDownloadSurfaces);

  if (navigator.userAgentData && typeof navigator.userAgentData.getHighEntropyValues === "function") {
    navigator.userAgentData.getHighEntropyValues(["platform", "architecture"]).then(function (vals) {
      var p = String(vals.platform || "").toLowerCase();
      var arch = String(vals.architecture || "").toLowerCase();
      if (p.indexOf("mac") !== -1) {
        currentTargetId = arch.indexOf("x86") !== -1 ? "darwin_amd64" : "darwin_arm64";
      } else if (p.indexOf("win") !== -1) {
        currentTargetId = arch.indexOf("arm") !== -1 ? "windows_arm64" : "windows_amd64";
      } else if (p.indexOf("linux") !== -1) {
        currentTargetId = arch.indexOf("arm") !== -1 ? "linux_arm64" : "linux_amd64";
      }
      renderDownloadSurfaces();
    }).catch(function () {});
  }

  function applyReleasesList(list) {
    if (!Array.isArray(list) || !list.length) return;
    var chosen = null;
    for (var i = 0; i < list.length; i++) {
      if (!list[i].draft && !list[i].prerelease && list[i].assets && list[i].assets.length) {
        chosen = list[i];
        break;
      }
    }
    if (!chosen) return;
    var tag = String(chosen.tag_name || ("v" + fallbackVer));
    var ver = tag.indexOf("v") === 0 ? tag.slice(1) : tag;
    var map = {};
    (chosen.assets || []).forEach(function (a) {
      if (a && a.name && a.browser_download_url) {
        map[a.name] = a.browser_download_url;
      }
    });
    var pubLabel = "";
    if (chosen.published_at) {
      var pd = new Date(chosen.published_at);
      if (!isNaN(pd.getTime())) {
        pubLabel = pd.toLocaleDateString("en-US", { month: "short", year: "numeric" });
      }
    }
    releaseState = { tag: tag, ver: ver, publishedLabel: pubLabel, assetsByName: map };
    renderDownloadSurfaces();
  }

  // 10-minute TTL on sessionStorage cache key `silo-gh-releases-v4` so new releases never stay stale
  var CACHE_KEY = "silo-gh-releases-v4";
  var CACHE_TTL_MS = 10 * 60 * 1000;
  if (document.getElementById("heroDownloadWidget") || document.getElementById("downloadsPage")) {
    var usedFreshCache = false;
    try {
      var rawCached = sessionStorage.getItem(CACHE_KEY);
      if (rawCached) {
        var parsed = JSON.parse(rawCached);
        if (parsed && typeof parsed.ts === "number" && (Date.now() - parsed.ts) < CACHE_TTL_MS && Array.isArray(parsed.data)) {
          usedFreshCache = true;
          applyReleasesList(parsed.data);
        }
      }
    } catch (e) {}

    if (!usedFreshCache) {
      fetch("https://api.github.com/repos/" + repo + "/releases?per_page=8")
        .then(function (r) { return r.ok ? r.json() : null; })
        .then(function (data) {
          if (Array.isArray(data) && data.length) {
            try {
              sessionStorage.setItem(CACHE_KEY, JSON.stringify({ ts: Date.now(), data: data }));
            } catch (e) {}
            applyReleasesList(data);
          }
        })
        .catch(function () {});
    }
  }

  // -------------------------------------------------------------------------
  // 6. Interactive Use-Case Command Builder (Landing Page)
  // -------------------------------------------------------------------------
  var builderCmd = document.getElementById("builderCmd");
  var builderFolder = document.getElementById("builderFolder");
  var builderPort = document.getElementById("builderPort");
  var builderCopyBtn = document.getElementById("builderCopyBtn");
  var builderChips = document.querySelectorAll("#builderControls .builder-chip[data-flag]");

  function renderBuilder() {
    if (!builderCmd) return;
    var folder = (builderFolder && builderFolder.value.trim()) || "~/Media";
    var port = (builderPort && builderPort.value.trim().replace(/[^0-9]/g, "")) || "8000";

    var activeFlags = [];
    builderChips.forEach(function (chip) {
      if (chip.classList.contains("is-selected")) {
        activeFlags.push(chip.getAttribute("data-flag"));
      }
    });

    var plainLines = [
      "silo -base " + (folder.indexOf(" ") !== -1 ? ('"' + folder + '"') : folder) + " -host 0.0.0.0:" + port + (activeFlags.length ? " \\" : "")
    ];
    if (activeFlags.length) {
      plainLines.push("  " + activeFlags.join(" "));
    }
    builderCmd.setAttribute("data-plain-cmd", plainLines.join("\n"));

    var folderDisp = folder.indexOf(" ") !== -1 ? ('"' + folder + '"') : folder;
    var html = '<span class="tok-cmd">silo</span> ' +
      '<span class="tok-flag">-base</span> <span class="tok-str">' + escapeHtml(folderDisp) + "</span> " +
      '<span class="tok-flag">-host</span> <span class="tok-str">0.0.0.0:' + escapeHtml(port) + "</span>";
    if (activeFlags.length) {
      html += " \\\n  " + activeFlags.map(function (f) {
        return '<span class="tok-flag">' + escapeHtml(f) + "</span>";
      }).join(" ");
    }
    builderCmd.innerHTML = html;
  }

  if (builderCmd) {
    builderChips.forEach(function (chip) {
      chip.addEventListener("click", function () {
        var next = !chip.classList.contains("is-selected");
        chip.classList.toggle("is-selected", next);
        chip.setAttribute("aria-pressed", next ? "true" : "false");
        renderBuilder();
      });
    });
    if (builderFolder) builderFolder.addEventListener("input", renderBuilder);
    if (builderPort) builderPort.addEventListener("input", renderBuilder);
    if (builderCopyBtn) {
      builderCopyBtn.addEventListener("click", function () {
        var txt = builderCmd.getAttribute("data-plain-cmd") || builderCmd.innerText.trim();
        copyWithFeedback(builderCopyBtn, txt);
      });
    }
    renderBuilder();
  }

  // -------------------------------------------------------------------------
  // 7. Instant Client-Side Search Modal (⌘K / Ctrl+K)
  // -------------------------------------------------------------------------
  var modal = document.getElementById("searchModal");
  var trigger = document.getElementById("searchTrigger");
  var mobileSearchBtn = document.getElementById("mobileSearchBtn");
  var closeBtn = document.getElementById("searchClose");
  var input = document.getElementById("searchInput");
  var resultsEl = document.getElementById("searchResults");
  var searchData = null;

  function loadIndex() {
    if (searchData) return Promise.resolve(searchData);
    var url = (body && body.getAttribute("data-search-index")) || "index.json";
    return fetch(url).then(function (r) { return r.json(); }).then(function (d) {
      searchData = d || [];
      return searchData;
    }).catch(function () { return []; });
  }

  function openSearch() {
    if (!modal) return;
    modal.hidden = false;
    loadIndex().then(function () { runSearch(input ? input.value : ""); });
    setTimeout(function () { if (input) input.focus(); }, 10);
  }

  function closeSearch() {
    if (modal) modal.hidden = true;
  }

  function runSearch(q) {
    if (!resultsEl || !searchData) return;
    var term = (q || "").trim().toLowerCase();
    var hits = searchData.filter(function (item) {
      if (!term) return true;
      return (item.title + " " + item.description + " " + item.body).toLowerCase().indexOf(term) !== -1;
    }).slice(0, 10);

    if (!hits.length) {
      resultsEl.innerHTML = '<div class="search-hit"><div class="search-hit-desc">No matching guides found.</div></div>';
      return;
    }
    resultsEl.innerHTML = hits.map(function (h) {
      return '<a class="search-hit" href="' + escapeHtml(h.url) + '">' +
        '<div class="search-hit-title">' + escapeHtml(h.title) + "</div>" +
        '<div class="search-hit-desc">' + escapeHtml(h.description || "") + "</div></a>";
    }).join("");
  }

  if (trigger) trigger.addEventListener("click", openSearch);
  if (mobileSearchBtn) mobileSearchBtn.addEventListener("click", openSearch);
  if (closeBtn) closeBtn.addEventListener("click", closeSearch);
  if (modal) {
    modal.addEventListener("click", function (e) {
      if (e.target === modal) closeSearch();
    });
  }
  if (input) {
    input.addEventListener("input", function () { runSearch(input.value); });
  }
  document.addEventListener("keydown", function (e) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      if (modal && modal.hidden) openSearch(); else closeSearch();
    } else if (e.key === "Escape") {
      if (modal && !modal.hidden) closeSearch();
      if (mobileNavSheet && !mobileNavSheet.hidden) setMobileSheetOpen(false);
      if (docsSidebar && docsSidebar.classList.contains("is-open")) setDocsDrawerOpen(false);
    }
  });
})();
