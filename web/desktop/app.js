(function () {
  "use strict";

  // Scrub one-time ?token= launch parameter from URL history cleanly
  if (window.location.search.indexOf("token=") !== -1 && window.history && window.history.replaceState) {
    window.history.replaceState(null, "", "/");
  }

  var state = {
    status: null,
    starting: false,
    allItems: [],
    lastCatalogKey: "",
    currentDirs: [],
    searchQuery: "",
    viewMode: "list",
    sortCol: "name",
    sortAsc: true,
    selectedKey: "",
    previewCollapsed: false,
    applyTimer: null,
    fastSyncPollTimer: null,
    lastQrSrc: "",
    mediaDarkQuery: window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null
  };

  function $(id) {
    return document.getElementById(id);
  }

  function apiFetch(path, opts) {
    var options = opts || {};
    options.credentials = "same-origin";
    options.cache = "no-store";
    options.headers = Object.assign({ "Content-Type": "application/json" }, options.headers || {});
    return fetch(path, options).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) {
          throw new Error((data && (data.error || data.Reason)) || ("Request failed (" + resp.status + ")"));
        }
        return data;
      });
    });
  }

  function basename(p) {
    if (!p) return "Silo";
    var trimmed = String(p).replace(/[\\/]+$/, "");
    if (!trimmed) return String(p);
    var parts = trimmed.split(/[\\/]/);
    return parts[parts.length - 1] || trimmed;
  }

  function prettyHomePath(p) {
    if (!p) return "";
    var s = String(p);
    var m = s.match(/^\/(?:Users|home)\/[^/]+(\/.*)?$/);
    if (m) return "~" + (m[1] || "");
    return s;
  }

  function truncateMiddle(str, maxLen) {
    if (!str || str.length <= maxLen) return str || "";
    var keep = Math.max(6, Math.floor((maxLen - 1) / 2));
    return str.slice(0, keep) + "…" + str.slice(str.length - keep);
  }

  function isDarkActive() {
    var explicit = document.documentElement.getAttribute("data-theme");
    if (explicit === "dark") return true;
    if (explicit === "light") return false;
    return Boolean(state.mediaDarkQuery && state.mediaDarkQuery.matches);
  }

  function applyThemeAttr(themePref) {
    if (themePref === "light" || themePref === "dark") {
      document.documentElement.setAttribute("data-theme", themePref);
    } else {
      document.documentElement.removeAttribute("data-theme");
    }
    if (state.status) {
      updateQRImages(state.status);
    }
  }

  if (state.mediaDarkQuery && state.mediaDarkQuery.addEventListener) {
    state.mediaDarkQuery.addEventListener("change", function () {
      if (state.status) updateQRImages(state.status);
    });
  }

  // Classify file into DESIGN.md §1 categories: folder | video | music | photo | book
  function classifyItem(item) {
    if (item.IsDir) {
      return { type: "folder", kind: "Folder" };
    }
    var ct = String(item.ContentType || "").toLowerCase();
    var lower = String(item.Name || "").toLowerCase();
    if (ct.indexOf("video/") === 0 || /\.(mp4|mkv|webm|mov|avi|m4v)$/.test(lower)) {
      return { type: "video", kind: "Video" };
    }
    if (ct.indexOf("audio/") === 0 || /\.(mp3|flac|m4a|ogg|opus|wav|aac)$/.test(lower)) {
      return { type: "music", kind: "Music" };
    }
    if (ct.indexOf("image/") === 0 || /\.(jpg|jpeg|png|gif|webp|avif|bmp|heic)$/.test(lower)) {
      return { type: "photo", kind: "Image" };
    }
    if (/\.(epub|pdf|cbz|cbr|mobi|azw3)$/.test(lower) || ct.indexOf("pdf") !== -1 || ct.indexOf("epub") !== -1 || ct.indexOf("comicbook") !== -1) {
      return { type: "book", kind: "Book" };
    }
    return { type: "book", kind: "Document" };
  }

  function iconSVGForType(type) {
    switch (type) {
      case "folder":
        return '<svg viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M2.5 5.25A1.75 1.75 0 0 1 4.25 3.5h3.4c.46 0 .9.18 1.23.51l1.06 1.06c.33.33.77.51 1.23.51h4.58a1.75 1.75 0 0 1 1.75 1.75v7.42a1.75 1.75 0 0 1-1.75 1.75H4.25a1.75 1.75 0 0 1-1.75-1.75V5.25Z"/></svg>';
      case "video":
        return '<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" aria-hidden="true"><rect x="2.25" y="4" width="15.5" height="12" rx="2"/><path d="M5.5 4v12M14.5 4v12M2.25 8h3.25M2.25 12h3.25M14.5 8h3.25M14.5 12h3.25"/><polygon points="8.6,7.6 12.6,10 8.6,12.4" fill="currentColor" stroke="none"/></svg>';
      case "music":
        return '<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M7.5 14.5V5.25l8-1.5v9.25"/><circle cx="5.5" cy="14.75" r="2" fill="currentColor"/><circle cx="13.5" cy="13.25" r="2" fill="currentColor"/></svg>';
      case "photo":
        return '<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" aria-hidden="true"><rect x="2.5" y="3.5" width="15" height="13" rx="2"/><circle cx="7" cy="7.75" r="1.4" fill="currentColor" stroke="none"/><path d="M3 14.5l4.2-4.1 3.1 3 2.5-2.3 4.7 3.9" stroke-linecap="round"/></svg>';
      default:
        return '<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" aria-hidden="true"><path d="M5 2.75h6.5L15.5 6.75v10.5H5a1.25 1.25 0 0 1-1.25-1.25V4A1.25 1.25 0 0 1 5 2.75Z"/><path d="M11.25 2.75V7h4.25"/><path d="M6.75 10.25h6.5M6.75 13.25h4.5" stroke-linecap="round"/></svg>';
    }
  }

  function formatBytes(raw) {
    var n = typeof raw === "number" ? raw : parseInt(String(raw || "0"), 10);
    if (!isFinite(n) || n < 0) return "0 B";
    if (n < 1024) return n + " B";
    var units = ["KB", "MB", "GB", "TB"];
    var val = n / 1024;
    var u = 0;
    while (val >= 1024 && u < units.length - 1) {
      val /= 1024;
      u++;
    }
    return (val >= 100 ? val.toFixed(0) : val.toFixed(1).replace(/\.0$/, "")) + " " + units[u];
  }

  function formatModified(unixSec) {
    var sec = Number(unixSec || 0);
    if (!sec || sec <= 86400) return "—";
    var d = new Date(sec * 1000);
    var now = Date.now();
    var diffDays = Math.floor((now - d.getTime()) / 86400000);
    if (diffDays === 0) return "Today";
    if (diffDays === 1) return "Yesterday";
    if (diffDays > 1 && diffDays < 7) return diffDays + " days ago";
    return d.toLocaleDateString("en-US", { month: "short", day: "2-digit", year: "numeric" });
  }

  function formatDuration(sec) {
    var s = Math.round(Number(sec || 0));
    if (!s || s <= 0) return "";
    var h = Math.floor(s / 3600);
    var m = Math.floor((s % 3600) / 60);
    var rem = s % 60;
    var pad = function (v) { return v < 10 ? "0" + v : String(v); };
    if (h > 0) return h + ":" + pad(m) + ":" + pad(rem);
    return m + ":" + pad(rem);
  }

  function itemRelKey(item) {
    var dirs = Array.isArray(item.Directories) ? item.Directories : [];
    return "/" + (dirs.length ? dirs.join("/") + "/" : "") + item.Name;
  }

  function dirsEqual(a, b) {
    if (a.length !== b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (a[i] !== b[i]) return false;
    }
    return true;
  }

  function dirsStartsWith(full, prefix) {
    if (full.length < prefix.length) return false;
    for (var i = 0; i < prefix.length; i++) {
      if (full[i] !== prefix[i]) return false;
    }
    return true;
  }

  // Compute direct children of state.currentDirs purely from in-memory Snapshot items
  function currentFolderEntries() {
    var cur = state.currentDirs;
    var direct = [];
    var haveDir = {};
    var childCounts = {};

    // Pass 1: collect direct entries and record explicit folders so nested children don't duplicate them
    state.allItems.forEach(function (it) {
      var dirs = Array.isArray(it.Directories) ? it.Directories : [];
      if (dirs.length > 0) {
        var parentKey = "/" + dirs.join("/");
        childCounts[parentKey] = (childCounts[parentKey] || 0) + 1;
      }
      if (dirsEqual(dirs, cur)) {
        if (it.IsDir) haveDir[it.Name] = true;
        direct.push(it);
      }
    });

    // Pass 2: synthesize any implicit intermediate folders from nested items
    state.allItems.forEach(function (it) {
      var dirs = Array.isArray(it.Directories) ? it.Directories : [];
      if (dirs.length > cur.length && dirsStartsWith(dirs, cur)) {
        var subName = dirs[cur.length];
        if (!haveDir[subName]) {
          haveDir[subName] = true;
          direct.push({
            Name: subName,
            IsDir: true,
            ModDate: it.ModDate || 0,
            SizeBytes: "0",
            ContentType: "",
            Directories: cur.slice()
          });
        }
      }
    });

    var q = state.searchQuery.trim().toLowerCase();
    if (q) {
      direct = direct.filter(function (it) {
        return String(it.Name || "").toLowerCase().indexOf(q) !== -1;
      });
    }

    var enriched = direct.map(function (it) {
      var cls = classifyItem(it);
      var key = itemRelKey(it);
      var explicitCount = typeof it.ChildCount === "number" && it.ChildCount > 0 ? it.ChildCount : (childCounts[key] || 0);
      return {
        raw: it,
        relKey: key,
        name: it.Name,
        isDir: Boolean(it.IsDir),
        type: cls.type,
        kind: cls.kind,
        sizeNum: it.IsDir ? -1 : parseInt(String(it.SizeBytes || "0"), 10) || 0,
        modDate: Number(it.ModDate || 0),
        childCount: it.IsDir ? explicitCount : 0
      };
    });

    var col = state.sortCol;
    var dirMul = state.sortAsc ? 1 : -1;
    enriched.sort(function (a, b) {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      var cmp = 0;
      if (col === "kind") {
        cmp = a.kind.localeCompare(b.kind);
      } else if (col === "size") {
        cmp = a.sizeNum - b.sizeNum;
      } else if (col === "modified") {
        cmp = a.modDate - b.modDate;
      }
      if (cmp === 0) {
        cmp = a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" });
      }
      return cmp * dirMul;
    });

    return enriched;
  }

  function renderBreadcrumb() {
    var nav = $("breadcrumb");
    nav.innerHTML = "";
    var hasFolder = Boolean(state.status && state.status.config && state.status.config.baseDir);
    var rootLabel = hasFolder ? basename(state.status.config.baseDir) : "Silo";

    var rootBtn = document.createElement("button");
    rootBtn.type = "button";
    rootBtn.className = "breadcrumb-btn" + (state.currentDirs.length === 0 ? " is-current" : "");
    rootBtn.textContent = rootLabel;
    rootBtn.addEventListener("click", function () {
      if (state.currentDirs.length === 0) return;
      state.currentDirs = [];
      state.selectedKey = "";
      fetchCatalogFromSnapshot();
    });
    nav.appendChild(rootBtn);

    state.currentDirs.forEach(function (seg, idx) {
      var sep = document.createElement("span");
      sep.className = "breadcrumb-sep";
      sep.setAttribute("aria-hidden", "true");
      sep.textContent = "›";
      nav.appendChild(sep);

      var btn = document.createElement("button");
      btn.type = "button";
      var isLast = idx === state.currentDirs.length - 1;
      btn.className = "breadcrumb-btn" + (isLast ? " is-current" : "");
      btn.textContent = seg;
      btn.addEventListener("click", function () {
        if (isLast) return;
        state.currentDirs = state.currentDirs.slice(0, idx + 1);
        state.selectedKey = "";
        fetchCatalogFromSnapshot();
      });
      nav.appendChild(btn);
    });
  }

  function updateSortHeaders() {
    document.querySelectorAll("#explorerTable thead th").forEach(function (th) {
      var btn = th.querySelector(".col-sort-btn");
      if (!btn) return;
      var col = btn.getAttribute("data-sort");
      var arrow = btn.querySelector(".sort-arrow");
      if (col === state.sortCol) {
        btn.classList.add("is-sorted");
        th.setAttribute("aria-sort", state.sortAsc ? "ascending" : "descending");
        arrow.textContent = state.sortAsc ? "↑" : "↓";
      } else {
        btn.classList.remove("is-sorted");
        th.setAttribute("aria-sort", "none");
        arrow.textContent = "";
      }
    });
  }

  function openPreviewPane() {
    state.previewCollapsed = false;
    $("desktopShell").classList.remove("preview-collapsed");
    $("togglePreviewBtn").setAttribute("aria-pressed", "true");
  }

  function togglePreviewPane() {
    state.previewCollapsed = !state.previewCollapsed;
    $("desktopShell").classList.toggle("preview-collapsed", state.previewCollapsed);
    $("togglePreviewBtn").setAttribute("aria-pressed", state.previewCollapsed ? "false" : "true");
  }

  function openFolderEntry(entry) {
    state.currentDirs = state.currentDirs.concat([entry.name]);
    state.selectedKey = "";
    fetchCatalogFromSnapshot();
  }

  function selectEntry(entry, focusPreview) {
    state.selectedKey = entry ? entry.relKey : "";
    document.querySelectorAll("[data-relkey]").forEach(function (el) {
      var match = el.getAttribute("data-relkey") === state.selectedKey;
      el.classList.toggle("is-selected", match);
      el.setAttribute("aria-selected", match ? "true" : "false");
    });
    renderPreview(entry);
    if (focusPreview) {
      openPreviewPane();
    }
  }

  function renderPreview(entry) {
    var stage = $("previewStage");
    var nameEl = $("previewName");
    var kindSizeEl = $("previewKindSize");
    var metaEl = $("previewMeta");
    var actionsEl = $("previewActions");
    var playBtn = $("previewPlayBtn");

    stage.innerHTML = "";
    metaEl.innerHTML = "";

    if (!entry) {
      var placeholder = document.createElement("div");
      placeholder.className = "preview-large-icon type-folder";
      placeholder.innerHTML = iconSVGForType("folder");
      stage.appendChild(placeholder);
      nameEl.textContent = "No item selected";
      kindSizeEl.textContent = "Select a file or folder to inspect";
      actionsEl.hidden = true;
      return;
    }

    var it = entry.raw;
    nameEl.textContent = entry.name;
    if (entry.isDir) {
      kindSizeEl.textContent = "Folder • " + entry.childCount + (entry.childCount === 1 ? " item" : " items");
    } else {
      kindSizeEl.textContent = entry.kind + " • " + formatBytes(entry.sizeNum);
    }

    if (!entry.isDir && entry.type === "photo" && it.ContentURL) {
      var img = document.createElement("img");
      img.src = it.ContentURL;
      img.alt = entry.name;
      stage.appendChild(img);
    } else if (!entry.isDir && entry.type === "video" && it.ContentURL) {
      var vid = document.createElement("video");
      vid.id = "previewMediaPlayer";
      vid.controls = true;
      vid.preload = "metadata";
      var lowerName = entry.name.toLowerCase();
      var useRemux = lowerName.slice(-4) === ".mkv" && state.status && state.status.hasFfmpeg && state.status.config && state.status.config.remux;
      vid.src = useRemux ? ("/remux/" + encodeURIComponent(entry.relKey)) : it.ContentURL;
      if (it.SubtitleURL) {
        var trk = document.createElement("track");
        trk.kind = "subtitles";
        trk.label = "Subtitles";
        trk.src = it.SubtitleURL;
        trk.default = true;
        vid.appendChild(trk);
      }
      stage.appendChild(vid);
    } else if (!entry.isDir && entry.type === "music" && it.ContentURL) {
      var wrap = document.createElement("div");
      wrap.className = "preview-stage-audio";
      var ic = document.createElement("div");
      ic.className = "preview-large-icon type-music";
      ic.innerHTML = iconSVGForType("music");
      var aud = document.createElement("audio");
      aud.id = "previewMediaPlayer";
      aud.controls = true;
      aud.preload = "metadata";
      aud.src = it.ContentURL;
      wrap.appendChild(ic);
      wrap.appendChild(aud);
      stage.appendChild(wrap);
    } else {
      var lg = document.createElement("div");
      lg.className = "preview-large-icon type-" + entry.type;
      lg.innerHTML = iconSVGForType(entry.type);
      stage.appendChild(lg);
    }

    var metaRows = [];
    if (it.Meta) {
      if (it.Meta.DurationSec) {
        var dur = formatDuration(it.Meta.DurationSec);
        if (dur) metaRows.push(["Duration:", dur]);
      }
      if (it.Meta.Width && it.Meta.Height) {
        metaRows.push(["Resolution:", it.Meta.Width + "×" + it.Meta.Height]);
      }
      if (it.Meta.Artist) {
        metaRows.push(["Artist:", it.Meta.Artist]);
      }
      if (it.Meta.Album) {
        metaRows.push(["Album:", it.Meta.Album]);
      }
    }
    if (entry.modDate > 86400) {
      metaRows.push(["Modified:", formatModified(entry.modDate)]);
    }

    metaRows.forEach(function (pair) {
      var row = document.createElement("div");
      row.className = "preview-meta-row";
      var dt = document.createElement("dt");
      dt.textContent = pair[0];
      var dd = document.createElement("dd");
      dd.textContent = pair[1];
      row.appendChild(dt);
      row.appendChild(dd);
      metaEl.appendChild(row);
    });

    actionsEl.hidden = false;
    if (entry.isDir) {
      playBtn.textContent = "Open Folder";
    } else if (entry.type === "video" || entry.type === "music") {
      playBtn.textContent = "Play";
    } else {
      playBtn.textContent = "Open";
    }
  }

  function renderExplorer() {
    renderBreadcrumb();
    updateSortHeaders();

    var hasFolder = Boolean(state.status && state.status.config && state.status.config.baseDir);
    $("emptyState").hidden = hasFolder;
    $("explorerSurface").hidden = !hasFolder;

    if (!hasFolder) {
      renderPreview(null);
      return;
    }

    var entries = currentFolderEntries();
    var tbody = $("explorerTableBody");
    var grid = $("explorerGrid");
    var emptyMsg = $("folderEmptyMsg");

    tbody.innerHTML = "";
    grid.innerHTML = "";

    var isGrid = state.viewMode === "grid";
    $("explorerTable").hidden = isGrid;
    grid.hidden = !isGrid;
    emptyMsg.hidden = entries.length > 0;

    if (!entries.length) {
      renderPreview(null);
      return;
    }

    var selectedEntry = null;
    entries.forEach(function (e) {
      if (e.relKey === state.selectedKey) selectedEntry = e;
    });
    if (!selectedEntry) {
      selectedEntry = entries[0];
      state.selectedKey = selectedEntry.relKey;
    }

    entries.forEach(function (entry, idx) {
      var isSel = entry.relKey === state.selectedKey;
      if (!isGrid) {
        var tr = document.createElement("tr");
        tr.className = "file-row" + (isSel ? " is-selected" : "");
        tr.tabIndex = 0;
        tr.setAttribute("role", "row");
        tr.setAttribute("aria-selected", isSel ? "true" : "false");
        tr.setAttribute("data-relkey", entry.relKey);

        var tdName = document.createElement("td");
        tdName.className = "cell-name";
        var inner = document.createElement("div");
        inner.className = "name-cell-inner";
        var ic = document.createElement("span");
        ic.className = "type-icon type-" + entry.type;
        ic.innerHTML = iconSVGForType(entry.type);
        var nm = document.createElement("span");
        nm.className = "name-text";
        nm.textContent = entry.name;
        nm.title = entry.name;
        inner.appendChild(ic);
        inner.appendChild(nm);
        tdName.appendChild(inner);

        var tdKind = document.createElement("td");
        tdKind.textContent = entry.kind;

        var tdSize = document.createElement("td");
        tdSize.textContent = entry.isDir ? "—" : formatBytes(entry.sizeNum);

        var tdMod = document.createElement("td");
        tdMod.textContent = formatModified(entry.modDate);

        tr.appendChild(tdName);
        tr.appendChild(tdKind);
        tr.appendChild(tdSize);
        tr.appendChild(tdMod);

        bindEntryEvents(tr, entry, entries, idx);
        tbody.appendChild(tr);
      } else {
        var tile = document.createElement("div");
        tile.className = "grid-tile" + (isSel ? " is-selected" : "");
        tile.tabIndex = 0;
        tile.setAttribute("role", "option");
        tile.setAttribute("aria-selected", isSel ? "true" : "false");
        tile.setAttribute("data-relkey", entry.relKey);

        var tic = document.createElement("div");
        tic.className = "grid-tile-icon type-" + entry.type;
        tic.innerHTML = iconSVGForType(entry.type);

        var tnm = document.createElement("div");
        tnm.className = "grid-tile-name";
        tnm.textContent = entry.name;
        tnm.title = entry.name;

        var tmeta = document.createElement("div");
        tmeta.className = "grid-tile-meta";
        tmeta.textContent = entry.isDir ? "Folder" : (entry.kind + " · " + formatBytes(entry.sizeNum));

        tile.appendChild(tic);
        tile.appendChild(tnm);
        tile.appendChild(tmeta);

        bindEntryEvents(tile, entry, entries, idx);
        grid.appendChild(tile);
      }
    });

    renderPreview(selectedEntry);
  }

  function bindEntryEvents(el, entry, entries, idx) {
    el.addEventListener("click", function () {
      selectEntry(entry, false);
    });
    el.addEventListener("dblclick", function () {
      if (entry.isDir) {
        openFolderEntry(entry);
      } else {
        selectEntry(entry, true);
        triggerPlayAction();
      }
    });
    el.addEventListener("keydown", function (ev) {
      if (ev.key === "Enter" || ev.key === " ") {
        ev.preventDefault();
        selectEntry(entry, true);
      } else if (ev.key === "ArrowDown" && idx + 1 < entries.length) {
        ev.preventDefault();
        var next = entries[idx + 1];
        selectEntry(next, false);
        var nextEl = el.parentElement.children[idx + 1];
        if (nextEl) nextEl.focus();
      } else if (ev.key === "ArrowUp" && idx > 0) {
        ev.preventDefault();
        var prev = entries[idx - 1];
        selectEntry(prev, false);
        var prevEl = el.parentElement.children[idx - 1];
        if (prevEl) prevEl.focus();
      }
    });
  }

  function fetchCatalogFromSnapshot() {
    if (!state.status || !state.status.config || !state.status.config.baseDir) {
      state.allItems = [];
      renderExplorer();
      return Promise.resolve();
    }
    var params = new URLSearchParams();
    params.set("orderby", "name");
    params.set("page", "1");
    params.set("pagesize", "500");
    state.currentDirs.forEach(function (seg) {
      params.append("dirs", seg);
    });
    var q = state.searchQuery.trim();
    if (q) {
      params.set("q", q);
    } else {
      params.set("direct", "1");
    }
    return apiFetch("/api/files?" + params.toString()).then(function (items) {
      state.allItems = Array.isArray(items) ? items : [];
      renderExplorer();
    }).catch(function () {});
  }

  function updateQRImages(st) {
    var qrTarget = st.wifiQrUrl || (st.serverUrl + "/");
    $("qrUrlLabel").textContent = qrTarget;
    $("qrUrlLabel").title = qrTarget;
    $("qrPopoverUrl").textContent = qrTarget;
    $("qrPopoverUrl").title = qrTarget;

    var themeParam = isDarkActive() ? "dark" : "light";
    var src = "/api/desktop/qr.svg?text=" + encodeURIComponent(qrTarget) + "&theme=" + themeParam;
    if (state.lastQrSrc !== src) {
      state.lastQrSrc = src;
      $("qrImg").src = src;
      $("qrPopoverImg").src = src;
    }
  }

  function showError(msg) {
    var banner = $("errorBanner");
    if (!msg) {
      banner.hidden = true;
      banner.textContent = "";
      return;
    }
    banner.hidden = false;
    banner.textContent = msg;
  }

  function renderStatus(st, forceCatalogReload) {
    var prevBase = state.status && state.status.config ? state.status.config.baseDir : null;
    state.status = st;
    var cfg = st.config || {};
    var hasFolder = Boolean(cfg.baseDir);

    if (prevBase !== null && prevBase !== cfg.baseDir) {
      state.allItems = [];
      state.currentDirs = [];
      state.selectedKey = "";
      renderExplorer();
    }

    applyThemeAttr(cfg.theme || "");

    // OS-specific file manager labels
    var isWin = st.os === "windows";
    $("mountFinderBtn").textContent = isWin ? "Map in Explorer" : "Mount in Finder";
    $("previewRevealBtn").textContent = isWin ? "Show in Explorer" : "Reveal in Finder";

    // Selected path (monospace, middle-truncated, full path in tooltip)
    var pathEl = $("selectedFolderPath");
    if (hasFolder) {
      pathEl.textContent = truncateMiddle(prettyHomePath(cfg.baseDir), 30);
      pathEl.title = cfg.baseDir;
    } else {
      pathEl.textContent = "No folder selected";
      pathEl.title = "No folder selected";
    }

    // Status pill: Running = success, Starting… = warning, Stopped = error
    var pill = $("statusPill");
    var label = $("statusHeadline");
    if (state.starting) {
      pill.className = "status-pill status-starting";
      label.textContent = "Starting…";
    } else if (st.running && hasFolder) {
      pill.className = "status-pill status-running";
      label.textContent = "Running";
    } else {
      pill.className = "status-pill status-stopped";
      label.textContent = "Stopped";
    }

    showError(st.lastError || "");

    // Sharing toggles (disabled and visually OFF when no folder is chosen)
    var sharingSec = $("sharingSection");
    sharingSec.classList.toggle("is-disabled", !hasFolder);
    document.querySelectorAll(".toggle-input[data-cap]").forEach(function (inp) {
      var key = inp.getAttribute("data-cap");
      var val = cfg[key];
      if (val === undefined || val === null) {
        val = (key === "webUi" || key === "subsonic" || key === "rss" || key === "opds");
      }
      inp.checked = hasFolder ? Boolean(val) : false;
      inp.disabled = !hasFolder;
    });

    $("openBrowserBtn").disabled = !st.running || !hasFolder;
    $("mountFinderBtn").disabled = !st.running || !hasFolder || !cfg.webdav;

    updateQRImages(st);

    var h = st.health || {};
    var cycleVal = String(h.updateId || 0) + ":" + String(h.lastCycleNano || h.lastCycle || 0) + ":" + String(h.items || 0);
    var catKey = String(cfg.baseDir || "") + "|" + String(st.stateSeq || 0) + "|" + cycleVal;
    if (forceCatalogReload || catKey !== state.lastCatalogKey) {
      state.lastCatalogKey = catKey;
      fetchCatalogFromSnapshot();
    } else if (!hasFolder) {
      renderExplorer();
    }
  }

  function collectConfigDraft() {
    var base = (state.status && state.status.config) ? Object.assign({}, state.status.config) : {};
    // Ensure legacy pre-Granary-Amber settings don't block indexing with ffprobe sidecar writes or redirect QR to /modern/
    base.probe = false;
    base.uiStyle = "/";
    document.querySelectorAll(".toggle-input[data-cap]").forEach(function (inp) {
      base[inp.getAttribute("data-cap")] = Boolean(inp.checked);
    });
    return base;
  }

  function applyConfig(nextCfg, shouldRun) {
    var prevBase = (state.status && state.status.config) ? state.status.config.baseDir : "";
    if (nextCfg && typeof nextCfg.baseDir === "string" && nextCfg.baseDir !== prevBase) {
      state.allItems = [];
      state.currentDirs = [];
      state.selectedKey = "";
      state.lastCatalogKey = "";
      renderExplorer();
    }
    state.starting = Boolean(shouldRun && nextCfg.baseDir);
    if (state.status) renderStatus(state.status, false);
    showError("");
    var payload = Object.assign({}, nextCfg);
    if (typeof shouldRun === "boolean") {
      payload.restart = shouldRun;
    }
    return apiFetch("/api/desktop/apply", {
      method: "POST",
      body: JSON.stringify(payload)
    }).then(function (st) {
      state.starting = false;
      renderStatus(st, true);
      // Poll briefly after apply in case a large directory walk finishes asynchronously
      if (state.fastSyncPollTimer) clearTimeout(state.fastSyncPollTimer);
      var checksLeft = 8;
      (function burstPoll() {
        if (checksLeft-- <= 0) return;
        state.fastSyncPollTimer = setTimeout(function () {
          apiFetch("/api/desktop/status").then(function (s2) {
            renderStatus(s2, false);
            burstPoll();
          }).catch(function () {});
        }, 400);
      })();
      return st;
    }).catch(function (err) {
      state.starting = false;
      if (state.status) renderStatus(state.status, false);
      showError(err.message);
    });
  }

  function triggerChooseFolder() {
    apiFetch("/api/desktop/pick-dir", { method: "POST" }).then(function (res) {
      if (!res || res.cancelled || !res.path) return;
      var draft = collectConfigDraft();
      draft.baseDir = res.path;
      applyConfig(draft, true);
    }).catch(function (err) {
      showError(err.message);
    });
  }

  function triggerPlayAction() {
    var entries = currentFolderEntries();
    var entry = null;
    for (var i = 0; i < entries.length; i++) {
      if (entries[i].relKey === state.selectedKey) {
        entry = entries[i];
        break;
      }
    }
    if (!entry) return;
    if (entry.isDir) {
      openFolderEntry(entry);
      return;
    }
    var player = $("previewMediaPlayer");
    if (player && typeof player.play === "function") {
      player.play().catch(function () {});
      return;
    }
    if (entry.relKey) {
      apiFetch("/api/desktop/open-external", {
        method: "POST",
        body: JSON.stringify({ target: "open", relKey: entry.relKey })
      }).catch(function (err) {
        showError(err.message);
      });
    }
  }

  function triggerRevealAction() {
    if (!state.selectedKey) return;
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "reveal", relKey: state.selectedKey })
    }).catch(function (err) {
      showError(err.message);
    });
  }

  // Wire up events
  $("chooseFolderBtn").addEventListener("click", triggerChooseFolder);
  $("emptyChooseFolderBtn").addEventListener("click", triggerChooseFolder);

  $("statusPill").addEventListener("click", function () {
    if (!state.status || !state.status.config || !state.status.config.baseDir) return;
    var ep = state.status.running ? "/api/desktop/stop" : "/api/desktop/start";
    state.starting = !state.status.running;
    renderStatus(state.status, false);
    apiFetch(ep, { method: "POST" }).then(function (st) {
      state.starting = false;
      renderStatus(st, true);
    }).catch(function (err) {
      state.starting = false;
      showError(err.message);
    });
  });

  document.querySelectorAll(".toggle-input[data-cap]").forEach(function (inp) {
    inp.addEventListener("change", function () {
      if (state.applyTimer) clearTimeout(state.applyTimer);
      state.applyTimer = setTimeout(function () {
        var draft = collectConfigDraft();
        var run = state.status ? Boolean(state.status.running) : true;
        applyConfig(draft, run);
      }, 90);
    });
  });

  $("openBrowserBtn").addEventListener("click", function () {
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "web" })
    }).catch(function (err) { showError(err.message); });
  });

  $("mountFinderBtn").addEventListener("click", function () {
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "webdav" })
    }).catch(function (err) { showError(err.message); });
  });

  function toggleQrPopover(forceOpen) {
    var pop = $("qrPopover");
    var nextOpen = typeof forceOpen === "boolean" ? forceOpen : pop.hidden;
    pop.hidden = !nextOpen;
    $("showQrPopoverBtn").setAttribute("aria-expanded", nextOpen ? "true" : "false");
  }

  $("showQrPopoverBtn").addEventListener("click", function () { toggleQrPopover(); });
  $("railQrBtn").addEventListener("click", function () { toggleQrPopover(); });
  $("closeQrPopoverBtn").addEventListener("click", function () { toggleQrPopover(false); });

  var searchFetchTimer = null;
  $("searchInput").addEventListener("input", function (e) {
    state.searchQuery = e.target.value || "";
    clearTimeout(searchFetchTimer);
    searchFetchTimer = setTimeout(function () {
      fetchCatalogFromSnapshot();
    }, 100);
  });

  $("gridViewBtn").addEventListener("click", function () {
    state.viewMode = "grid";
    $("gridViewBtn").classList.add("is-active");
    $("gridViewBtn").setAttribute("aria-pressed", "true");
    $("listViewBtn").classList.remove("is-active");
    $("listViewBtn").setAttribute("aria-pressed", "false");
    renderExplorer();
  });

  $("listViewBtn").addEventListener("click", function () {
    state.viewMode = "list";
    $("listViewBtn").classList.add("is-active");
    $("listViewBtn").setAttribute("aria-pressed", "true");
    $("gridViewBtn").classList.remove("is-active");
    $("gridViewBtn").setAttribute("aria-pressed", "false");
    renderExplorer();
  });

  document.querySelectorAll(".col-sort-btn[data-sort]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var col = btn.getAttribute("data-sort");
      if (state.sortCol === col) {
        state.sortAsc = !state.sortAsc;
      } else {
        state.sortCol = col;
        state.sortAsc = true;
      }
      renderExplorer();
    });
  });

  $("togglePreviewBtn").addEventListener("click", togglePreviewPane);

  $("themeToggleBtn").addEventListener("click", function () {
    var next = isDarkActive() ? "light" : "dark";
    applyThemeAttr(next);
    apiFetch("/api/desktop/theme", {
      method: "POST",
      body: JSON.stringify({ theme: next })
    }).then(function (st) {
      renderStatus(st, false);
    }).catch(function () {});
  });

  $("previewPlayBtn").addEventListener("click", triggerPlayAction);
  $("previewRevealBtn").addEventListener("click", triggerRevealAction);

  // Keyboard shortcuts: ⌘F / Ctrl+F focuses Search; ⌘⌥I / Ctrl+Alt+I toggles Preview; Esc closes QR popover
  document.addEventListener("keydown", function (ev) {
    var mod = ev.metaKey || ev.ctrlKey;
    if (mod && !ev.altKey && !ev.shiftKey && ev.key.toLowerCase() === "f") {
      ev.preventDefault();
      var s = $("searchInput");
      s.focus();
      s.select();
      return;
    }
    if (mod && ev.altKey && ev.key.toLowerCase() === "i") {
      ev.preventDefault();
      togglePreviewPane();
      return;
    }
    if (ev.key === "Escape" && !$("qrPopover").hidden) {
      toggleQrPopover(false);
    }
  });

  // Drag-and-drop of a folder onto the window sets it as BaseDir
  function extractDroppedPath(dt) {
    if (!dt) return "";
    if (dt.files && dt.files.length > 0 && dt.files[0].path) {
      return dt.files[0].path;
    }
    var uriList = dt.getData("text/uri-list") || dt.getData("text/plain") || "";
    var lines = uriList.split(/\r?\n/);
    for (var i = 0; i < lines.length; i++) {
      var ln = lines[i].trim();
      if (!ln || ln.charAt(0) === "#") continue;
      if (ln.indexOf("file://") === 0) {
        var raw = decodeURIComponent(ln.replace(/^file:\/\/(localhost)?/, ""));
        if (/^\/[A-Za-z]:\//.test(raw)) raw = raw.slice(1);
        return raw;
      }
      if (ln.charAt(0) === "/" || /^[A-Za-z]:[\\/]/.test(ln)) {
        return ln;
      }
    }
    return "";
  }

  var shell = $("desktopShell");
  window.addEventListener("dragover", function (ev) {
    ev.preventDefault();
    shell.classList.add("drag-over");
  });
  window.addEventListener("dragleave", function (ev) {
    if (!ev.relatedTarget) shell.classList.remove("drag-over");
  });
  window.addEventListener("drop", function (ev) {
    ev.preventDefault();
    shell.classList.remove("drag-over");
    var droppedPath = extractDroppedPath(ev.dataTransfer);
    if (droppedPath) {
      var draft = collectConfigDraft();
      draft.baseDir = droppedPath;
      applyConfig(draft, true);
    } else {
      triggerChooseFolder();
    }
  });

  function pollStatus() {
    apiFetch("/api/desktop/status").then(function (st) {
      renderStatus(st, false);
    }).catch(function () {});
  }

  pollStatus();
  setInterval(pollStatus, 2000);
  window.addEventListener("focus", pollStatus);
  document.addEventListener("visibilitychange", function () {
    if (!document.hidden) pollStatus();
  });
})();
