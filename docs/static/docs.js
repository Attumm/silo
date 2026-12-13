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

  // 4. Interactive Use-Case CLI Command Builder (Home Page)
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

  // 5. Instant Client-Side Search (Cmd+K / Ctrl+K / /)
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
