(function () {
  // 1. Light / Dark Theme Toggle
  var themeBtn = document.getElementById("themeToggle");
  if (themeBtn) {
    themeBtn.addEventListener("click", function () {
      var cur = document.documentElement.getAttribute("data-theme") === "light" ? "dark" : "light";
      document.documentElement.setAttribute("data-theme", cur);
      try { localStorage.setItem("silo-docs-theme", cur); } catch (e) {}
    });
  }

  // 2. Mobile Navigation Drawer
  var menuBtn = document.getElementById("mobileMenuBtn");
  var sidebar = document.getElementById("sidebar");
  if (menuBtn && sidebar) {
    menuBtn.addEventListener("click", function () {
      sidebar.classList.toggle("open");
    });
  }

  // 3. One-Click Copy Buttons on Code Blocks
  document.querySelectorAll("pre").forEach(function (pre) {
    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "copy-btn";
    btn.textContent = "Copy";
    btn.addEventListener("click", function () {
      var code = pre.querySelector("code");
      var txt = (code ? code.innerText : pre.innerText).trim();
      navigator.clipboard.writeText(txt).then(function () {
        btn.textContent = "Copied!";
        setTimeout(function () { btn.textContent = "Copy"; }, 1400);
      });
    });
    pre.appendChild(btn);
  });

  // 4. OS & CPU Auto-Detected One-Click GitHub Downloader (Native Desktop App + CLI Binary)
  var dlBox = document.getElementById("osDownloadBox");
  if (dlBox) {
    var repo = dlBox.getAttribute("data-repo") || "Attumm/silo";
    var badgeEl = document.getElementById("osDetectedBadge");
    var desktopBtn = document.getElementById("osDesktopDownloadBtn");
    var desktopLabelEl = document.getElementById("osDesktopDownloadLabel");
    var desktopSubEl = document.getElementById("osDesktopDownloadSub");
    var desktopPlatRow = document.getElementById("osDesktopPlatformLinks");
    var primaryBtn = document.getElementById("osDownloadBtn");
    var labelEl = document.getElementById("osDownloadLabel");
    var subEl = document.getElementById("osDownloadSub");
    var platRow = document.getElementById("osPlatformLinks");

    var platforms = [
      { id: "darwin_arm64",  label: "macOS (Apple Silicon)", short: "macOS Apple Silicon", ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-macOS-arm64.dmg"; },         desktopHint: "macOS .dmg · WKWebView + Menu Bar" },
      { id: "darwin_amd64",  label: "macOS (Intel)",         short: "macOS Intel",         ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-macOS-amd64.dmg"; },         desktopHint: "macOS .dmg · WKWebView + Menu Bar" },
      { id: "windows_amd64", label: "Windows (64-bit)",      short: "Windows x64 (.zip)",  ext: "zip",    desktopFile: function (v) { return "Silo-" + v + "-Windows-x64.exe"; },         desktopHint: "Windows .exe · WebView2 + System Tray" },
      { id: "windows_arm64", label: "Windows (ARM64)",       short: "Windows ARM64 (.zip)",ext: "zip",    desktopFile: function (v) { return "Silo-" + v + "-Windows-arm64.exe"; },       desktopHint: "Windows .exe · WebView2 + System Tray" },
      { id: "linux_amd64",   label: "Linux (x86_64)",        short: "Linux x86_64",        ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-Linux-x86_64.AppImage"; },   desktopHint: "Linux .AppImage · WebKit2GTK + Tray" },
      { id: "linux_arm64",   label: "Linux (ARM64 / Pi)",    short: "Linux ARM64",         ext: "tar.gz", desktopFile: function (v) { return "Silo-" + v + "-Linux-aarch64.AppImage"; },  desktopHint: "Linux .AppImage · WebKit2GTK + Tray" },
      { id: "linux_armv7",   label: "Linux (ARMv7)",         short: "Linux ARMv7",         ext: "tar.gz", desktopFile: null, desktopHint: "" }
    ];

    var desktopExtraLinks = [
      { id: "darwin_arm64",  label: "macOS Apple Silicon (.dmg)", fn: function (v) { return "Silo-" + v + "-macOS-arm64.dmg"; } },
      { id: "darwin_amd64",  label: "macOS Intel (.dmg)",         fn: function (v) { return "Silo-" + v + "-macOS-amd64.dmg"; } },
      { id: "windows_amd64", label: "Windows x64 (.exe)",         fn: function (v) { return "Silo-" + v + "-Windows-x64.exe"; } },
      { id: "windows_arm64", label: "Windows ARM64 (.exe)",       fn: function (v) { return "Silo-" + v + "-Windows-arm64.exe"; } },
      { id: "linux_amd64",   label: "Linux x86_64 (.AppImage)",   fn: function (v) { return "Silo-" + v + "-Linux-x86_64.AppImage"; } },
      { id: "linux_amd64",   label: "Ubuntu/Debian x64 (.deb)",   fn: function (v) { return "silo-desktop_" + v + "_amd64.deb"; } },
      { id: "linux_arm64",   label: "Linux ARM64 (.AppImage)",    fn: function (v) { return "Silo-" + v + "-Linux-aarch64.AppImage"; } },
      { id: "linux_arm64",   label: "Ubuntu/Debian ARM64 (.deb)", fn: function (v) { return "silo-desktop_" + v + "_arm64.deb"; } }
    ];

    function findPlatform(id) {
      for (var i = 0; i < platforms.length; i++) {
        if (platforms[i].id === id) return platforms[i];
      }
      return platforms[0];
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
      tag: "nightly",
      ver: "nightly",
      assetsByName: {}
    };

    function urlForFile(fname) {
      if (releaseState.assetsByName[fname]) {
        return releaseState.assetsByName[fname];
      }
      return "https://github.com/" + repo + "/releases/download/" + releaseState.tag + "/" + fname;
    }

    function assetUrlFor(p) {
      return urlForFile("silo_" + releaseState.ver + "_" + p.id + "." + p.ext);
    }

    function checksumUrl() {
      return urlForFile("SHA256SUMS");
    }

    function renderDownloader() {
      var active = findPlatform(currentTargetId);
      var cliName = "silo_" + releaseState.ver + "_" + active.id + "." + active.ext;
      var desktopTarget = active.desktopFile ? active : findPlatform("linux_arm64");
      var desktopName = desktopTarget.desktopFile(releaseState.ver);
      var tagBadge = releaseState.tag === "nightly" ? "latest master build" : releaseState.tag;

      if (badgeEl) badgeEl.textContent = "Detected OS: " + active.label + " · " + tagBadge;
      if (desktopBtn) desktopBtn.href = urlForFile(desktopName);
      if (desktopLabelEl) desktopLabelEl.textContent = "Desktop App for " + desktopTarget.label;
      if (desktopSubEl) desktopSubEl.textContent = desktopName + " · " + desktopTarget.desktopHint;

      if (primaryBtn) primaryBtn.href = assetUrlFor(active);
      if (labelEl) labelEl.textContent = "CLI Binary for " + active.label;
      if (subEl) subEl.textContent = cliName + " · Headless / NAS / Docker";

      if (desktopPlatRow) {
        var dHtml = '<span class="dl-plat-label">Desktop Installers:</span>';
        desktopExtraLinks.forEach(function (item) {
          var fn = item.fn(releaseState.ver);
          var cls = "dl-plat-pill" + (fn === desktopName ? " detected" : "");
          dHtml += '<a class="' + cls + '" href="' + urlForFile(fn) + '">' + item.label + "</a>";
        });
        desktopPlatRow.innerHTML = dHtml;
      }

      if (platRow) {
        var html = '<span class="dl-plat-label">CLI Binaries:</span>';
        platforms.forEach(function (p) {
          var cls = "dl-plat-pill" + (p.id === active.id ? " detected" : "");
          html += '<a class="' + cls + '" href="' + assetUrlFor(p) + '">' + p.short + "</a>";
        });
        html += '<a class="dl-plat-pill" href="' + checksumUrl() + '">SHA256SUMS</a>';
        platRow.innerHTML = html;
      }
    }

    renderDownloader();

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
        renderDownloader();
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
      if (!chosen) {
        for (var j = 0; j < list.length; j++) {
          if (!list[j].draft && list[j].assets && list[j].assets.length) {
            chosen = list[j];
            break;
          }
        }
      }
      if (!chosen) return;
      var tag = String(chosen.tag_name || "nightly");
      var ver = tag.indexOf("v") === 0 ? tag.slice(1) : tag;
      var map = {};
      (chosen.assets || []).forEach(function (a) {
        if (a && a.name && a.browser_download_url) {
          map[a.name] = a.browser_download_url;
        }
      });
      releaseState = { tag: tag, ver: ver, assetsByName: map };
      renderDownloader();
    }

    var cacheKey = "silo-gh-releases-v3";
    var cached = null;
    try { cached = sessionStorage.getItem(cacheKey); } catch (e) {}
    if (cached) {
      try { applyReleasesList(JSON.parse(cached)); } catch (e) {}
    } else {
      fetch("https://api.github.com/repos/" + repo + "/releases?per_page=5")
        .then(function (r) { return r.ok ? r.json() : null; })
        .then(function (data) {
          if (Array.isArray(data) && data.length) {
            try { sessionStorage.setItem(cacheKey, JSON.stringify(data)); } catch (e) {}
            applyReleasesList(data);
          }
        })
        .catch(function () {});
    }
  }

  // 5. Interactive Use-Case CLI Command Builder (Home Page)
  var builderCmd = document.getElementById("builderCmd");
  var builderFolder = document.getElementById("builderFolder");
  var builderEndpoints = document.getElementById("builderEndpoints");
  var toggles = document.querySelectorAll(".builder-controls input[data-flag]");

  var endpointCatalog = {
    always: [
      { label: "Modern Web UI", url: "http://127.0.0.1:8000/modern/" },
      { label: "Podcast RSS 2.0", url: "http://127.0.0.1:8000/list/rss/?type=audio" },
      { label: "KOReader OPDS", url: "http://127.0.0.1:8000/list/opds/" },
      { label: "VLC XSPF Playlist", url: "http://127.0.0.1:8000/list/xspf/?type=video" }
    ],
    dlna: { label: "Smart TVs (DLNA/UPnP)", url: "Auto-discovered on LAN + /dlna/device.xml" },
    subsonic: { label: "Music Apps (OpenSubsonic)", url: "http://127.0.0.1:8000 (/rest/*)" },
    webdav: { label: "Finder / Explorer (WebDAV)", url: "http://127.0.0.1:8000/webdav/" },
    remux: { label: "Browser .mkv Remuxing", url: "Enabled automatically on /remux/<key>" },
    inbox: { label: "Write-Only Drop-Box", url: "POST http://127.0.0.1:8000/inbox/?user=alice" },
    s3api: { label: "S3-Compatible Endpoint", url: "http://127.0.0.1:8000/s3" }
  };

  function renderBuilder() {
    if (!builderCmd) return;
    var folder = (builderFolder && builderFolder.value.trim()) || "$HOME/Downloads";
    var lines = ["silo \\", '  -base "' + folder + '" \\', "  -host 0.0.0.0:8000"];
    var activeEps = endpointCatalog.always.slice();

    toggles.forEach(function (cb) {
      if (cb.checked) {
        lines[lines.length - 1] += " \\";
        lines.push("  " + cb.getAttribute("data-flag"));
        var epKey = cb.getAttribute("data-ep");
        if (epKey && endpointCatalog[epKey]) {
          activeEps.push(endpointCatalog[epKey]);
        }
      }
    });
    builderCmd.textContent = lines.join("\n");

    if (builderEndpoints) {
      builderEndpoints.innerHTML = activeEps.map(function (ep) {
        return '<div class="ep-pill"><strong>' + ep.label + "</strong><code>" + ep.url + "</code></div>";
      }).join("");
    }
  }

  if (builderCmd) {
    toggles.forEach(function (cb) { cb.addEventListener("change", renderBuilder); });
    if (builderFolder) builderFolder.addEventListener("input", renderBuilder);
    renderBuilder();
  }

  // 6. Instant Client-Side Search (Cmd+K / Ctrl+K / /)
  var modal = document.getElementById("searchModal");
  var trigger = document.getElementById("searchTrigger");
  var closeBtn = document.getElementById("searchClose");
  var input = document.getElementById("searchInput");
  var resultsEl = document.getElementById("searchResults");
  var searchData = null;

  function loadIndex() {
    if (searchData) return Promise.resolve(searchData);
    var url = document.body.getAttribute("data-search-index") || "index.json";
    return fetch(url).then(function (r) { return r.json(); }).then(function (d) {
      searchData = d || [];
      return searchData;
    }).catch(function () { return []; });
  }

  function openSearch() {
    if (!modal) return;
    modal.hidden = false;
    loadIndex().then(function () { runSearch(input.value); });
    setTimeout(function () { input.focus(); }, 10);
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
      return '<a class="search-hit" href="' + h.url + '">' +
        '<div class="search-hit-title">' + h.title + "</div>" +
        '<div class="search-hit-desc">' + (h.description || "") + "</div></a>";
    }).join("");
  }

  if (trigger) trigger.addEventListener("click", openSearch);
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
    } else if (e.key === "Escape" && modal && !modal.hidden) {
      closeSearch();
    }
  });
})();
