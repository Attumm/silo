(function () {
  "use strict";

  var state = {
    allItems: [],
    currentDirs: [],
    category: "all",
    activeTab: "browse",
    searchQuery: "",
    sortAsc: true,
    selectedKey: "",
    sheetTargetEntry: null,
    sheetReturnFocus: null,
    connected: true,
    lastCycle: "",
    hasRemux: false
  };

  function $(id) {
    return document.getElementById(id);
  }

  // Optional ?theme=light|dark URL override + localStorage manual override
  (function initTheme() {
    var params = new URLSearchParams(window.location.search);
    var urlTheme = params.get("theme");
    if (urlTheme === "light" || urlTheme === "dark") {
      document.documentElement.setAttribute("data-theme", urlTheme);
      return;
    }
    try {
      var saved = localStorage.getItem("silo-web-theme");
      if (saved === "light" || saved === "dark") {
        document.documentElement.setAttribute("data-theme", saved);
      }
    } catch (e) {}
  })();

  function isDarkActive() {
    var attr = document.documentElement.getAttribute("data-theme");
    if (attr === "dark") return true;
    if (attr === "light") return false;
    return Boolean(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
  }

  function showToast(text) {
    var t = $("toastMsg");
    t.textContent = text;
    t.hidden = false;
    clearTimeout(showToast._timer);
    showToast._timer = setTimeout(function () {
      t.hidden = true;
    }, 2000);
  }

  function classifyItem(item) {
    if (item.IsDir) return { type: "folder", kind: "Folder" };
    var ct = String(item.ContentType || "").toLowerCase();
    var lower = String(item.Name || "").toLowerCase();
    if (ct.indexOf("video/") === 0 || /\.(mp4|mkv|webm|mov|avi|m4v)$/.test(lower)) {
      return { type: "video", kind: "Video" };
    }
    if (ct.indexOf("audio/") === 0 || /\.(mp3|flac|m4a|ogg|opus|wav|aac)$/.test(lower)) {
      return { type: "music", kind: "Music" };
    }
    if (ct.indexOf("image/") === 0 || /\.(jpg|jpeg|png|gif|webp|avif|bmp|heic)$/.test(lower)) {
      return { type: "photo", kind: "Photo" };
    }
    return { type: "book", kind: /\.(epub|pdf|cbz|cbr|mobi)$/.test(lower) ? "Book" : "Document" };
  }

  function iconSVG(type) {
    switch (type) {
      case "folder":
        return '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M3 6.5A2.5 2.5 0 0 1 5.5 4h3.9c.66 0 1.3.26 1.77.73l1.34 1.34c.47.47 1.1.73 1.77.73h4.22A2.5 2.5 0 0 1 21 9.3v8.2a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5v-11Z"/></svg>';
      case "video":
        return '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="2.5" y="5" width="14" height="14" rx="2.6"/><path d="M18 9.8l4-2.5v9.4l-4-2.5V9.8Z"/></svg>';
      case "music":
        return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18V6l11-2v12"/><circle cx="6.5" cy="18" r="2.5" fill="currentColor"/><circle cx="17.5" cy="16" r="2.5" fill="currentColor"/></svg>';
      case "photo":
        return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="2.4"/><circle cx="8.5" cy="9" r="1.7" fill="currentColor" stroke="none"/><path d="M3.5 17.2l5-5 3.8 3.6 3-2.8 5.2 4.4" stroke-linecap="round"/></svg>';
      default:
        return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round" aria-hidden="true"><path d="M6 3.5h8.5L19 8v12.5H6A1.5 1.5 0 0 1 4.5 19V5A1.5 1.5 0 0 1 6 3.5Z"/><path d="M14 3.5V8h4.5"/><path d="M8 12h8M8 15.5h5.5" stroke-linecap="round"/></svg>';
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

  function formatDate(unixSec) {
    var sec = Number(unixSec || 0);
    if (!sec || sec <= 86400) return "—";
    var d = new Date(sec * 1000);
    var diffDays = Math.floor((Date.now() - d.getTime()) / 86400000);
    if (diffDays === 0) return "Today";
    if (diffDays === 1) return "Yesterday";
    if (diffDays > 1 && diffDays < 7) return diffDays + " days ago";
    return d.toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });
  }

  function itemRelKey(it) {
    var dirs = Array.isArray(it.Directories) ? it.Directories : [];
    return "/" + (dirs.length ? dirs.join("/") + "/" : "") + it.Name;
  }

  function dirsEqual(a, b) {
    if (a.length !== b.length) return false;
    for (var i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
    return true;
  }

  function dirsStartsWith(full, prefix) {
    if (full.length < prefix.length) return false;
    for (var i = 0; i < prefix.length; i++) if (full[i] !== prefix[i]) return false;
    return true;
  }

  function isPhoneViewport() {
    return window.innerWidth < 600;
  }

  function setConnectionUI(online) {
    state.connected = online;
    var label = online ? "Connected" : "Disconnected";
    $("phoneConnLabel").textContent = label;
    $("railConnLabel").textContent = label;
    $("phoneConnBadge").classList.toggle("is-offline", !online);
    $("phoneConnDot").classList.toggle("is-offline", !online);
    $("railConnDot").classList.toggle("is-offline", !online);
  }

  function visibleEntries() {
    var cur = state.currentDirs;
    var childCounts = {};
    state.allItems.forEach(function (it) {
      var dirs = Array.isArray(it.Directories) ? it.Directories : [];
      if (dirs.length > 0) {
        var pk = "/" + dirs.join("/");
        childCounts[pk] = (childCounts[pk] || 0) + 1;
      }
    });

    var pool = [];
    var haveDir = {};
    var flattenAll = state.activeTab === "recent" || state.category !== "all" || state.searchQuery.trim() !== "";

    if (flattenAll) {
      state.allItems.forEach(function (it) {
        var dirs = Array.isArray(it.Directories) ? it.Directories : [];
        if (!dirsStartsWith(dirs, cur)) return;
        if (it.IsDir) return;
        pool.push(it);
      });
    } else {
      state.allItems.forEach(function (it) {
        var dirs = Array.isArray(it.Directories) ? it.Directories : [];
        if (dirsEqual(dirs, cur)) {
          if (it.IsDir) haveDir[it.Name] = true;
          pool.push(it);
        }
      });
      state.allItems.forEach(function (it) {
        var dirs = Array.isArray(it.Directories) ? it.Directories : [];
        if (dirs.length > cur.length && dirsStartsWith(dirs, cur)) {
          var sub = dirs[cur.length];
          if (!haveDir[sub]) {
            haveDir[sub] = true;
            pool.push({
              Name: sub,
              IsDir: true,
              ModDate: it.ModDate || 0,
              SizeBytes: "0",
              ContentType: "",
              Directories: cur.slice()
            });
          }
        }
      });
    }

    var q = state.searchQuery.trim().toLowerCase();
    var mapped = pool.map(function (it) {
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
        sizeNum: it.IsDir ? 0 : (parseInt(String(it.SizeBytes || "0"), 10) || 0),
        modDate: Number(it.ModDate || 0),
        childCount: it.IsDir ? explicitCount : 0
      };
    }).filter(function (e) {
      if (state.category !== "all" && e.type !== state.category) return false;
      if (q && e.name.toLowerCase().indexOf(q) === -1) return false;
      return true;
    });

    if (state.activeTab === "recent") {
      mapped.sort(function (a, b) { return b.modDate - a.modDate; });
    } else {
      var mul = state.sortAsc ? 1 : -1;
      mapped.sort(function (a, b) {
        if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
        return a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" }) * mul;
      });
    }
    return mapped;
  }

  // Breadcrumb: on phone, collapse middle segments into "…" so current folder is always visible; 44px tap targets
  function renderBreadcrumbs() {
    var nav = $("breadcrumbNav");
    nav.innerHTML = "";
    var segs = state.currentDirs;
    var phone = isPhoneViewport();

    function addCrumb(label, targetDirs, isCurrent) {
      var btn = document.createElement("button");
      btn.type = "button";
      btn.className = "crumb-btn" + (isCurrent ? " is-current" : "");
      btn.textContent = label;
      btn.addEventListener("click", function () {
        if (isCurrent) return;
        state.currentDirs = targetDirs;
        state.selectedKey = "";
        loadSnapshotFiles();
      });
      nav.appendChild(btn);
    }

    function addSep() {
      var s = document.createElement("span");
      s.className = "crumb-sep";
      s.setAttribute("aria-hidden", "true");
      s.textContent = "›";
      nav.appendChild(s);
    }

    addCrumb("Media", [], segs.length === 0);
    if (segs.length > 0) {
      if (phone && segs.length > 2) {
        addSep();
        addCrumb("…", segs.slice(0, segs.length - 1), false);
        addSep();
        addCrumb(segs[segs.length - 1], segs.slice(), true);
      } else {
        segs.forEach(function (seg, i) {
          addSep();
          addCrumb(seg, segs.slice(0, i + 1), i === segs.length - 1);
        });
      }
    }

    var pbc = $("playerBreadcrumb");
    if (segs.length === 0) {
      pbc.innerHTML = "<strong>Media</strong>";
    } else if (segs.length === 1) {
      pbc.innerHTML = "Media › <strong></strong>";
      pbc.querySelector("strong").textContent = segs[0];
    } else {
      pbc.innerHTML = "Media › … › <strong></strong>";
      pbc.querySelector("strong").textContent = segs[segs.length - 1];
    }
  }

  function renderList(entries) {
    var ul = $("fileList");
    var empty = $("emptyListState");
    ul.innerHTML = "";
    empty.hidden = entries.length > 0;

    entries.forEach(function (entry) {
      var li = document.createElement("li");
      var isSel = entry.relKey === state.selectedKey;
      li.className = "file-item" + (isSel ? " is-selected" : "");
      li.tabIndex = 0;
      li.setAttribute("role", "option");
      li.setAttribute("aria-selected", isSel ? "true" : "false");

      var lead = document.createElement("div");
      lead.className = "file-lead";
      lead.style.display = "flex";
      lead.style.alignItems = "center";
      lead.style.gap = "14px";
      lead.style.flex = "1 1 auto";
      lead.style.minWidth = "0";

      var tile = document.createElement("span");
      tile.className = "file-tile type-" + entry.type;
      tile.innerHTML = iconSVG(entry.type);

      var main = document.createElement("div");
      main.className = "file-main";
      var nm = document.createElement("div");
      nm.className = "file-name";
      nm.textContent = entry.name;
      var sub = document.createElement("div");
      sub.className = "file-sub";
      if (entry.isDir) {
        sub.textContent = "Folder · " + entry.childCount + (entry.childCount === 1 ? " item" : " items");
      } else {
        sub.textContent = (!isPhoneViewport() ? (entry.kind + " · ") : "") + formatBytes(entry.sizeNum);
      }
      main.appendChild(nm);
      main.appendChild(sub);
      lead.appendChild(tile);
      lead.appendChild(main);

      var colKind = document.createElement("div");
      colKind.className = "file-desktop-col";
      colKind.textContent = entry.kind;

      var colSize = document.createElement("div");
      colSize.className = "file-desktop-col";
      colSize.textContent = entry.isDir ? "—" : formatBytes(entry.sizeNum);

      var colMod = document.createElement("div");
      colMod.className = "file-desktop-col";
      colMod.textContent = formatDate(entry.modDate);

      var moreBtn = document.createElement("button");
      moreBtn.type = "button";
      moreBtn.className = "tap-icon-btn file-more-btn";
      moreBtn.setAttribute("aria-label", "Open " + entry.name + " in external app");
      moreBtn.innerHTML = '<svg viewBox="0 0 24 24" fill="currentColor"><circle cx="6" cy="12" r="1.6"/><circle cx="12" cy="12" r="1.6"/><circle cx="18" cy="12" r="1.6"/></svg>';
      moreBtn.addEventListener("click", function (ev) {
        ev.stopPropagation();
        openSheet(entry, moreBtn);
      });

      li.appendChild(lead);
      li.appendChild(colKind);
      li.appendChild(colSize);
      li.appendChild(colMod);
      li.appendChild(moreBtn);

      // Long-press (500ms) opens "Open in…" sheet on touch devices
      var pressTimer = null;
      var longPressed = false;
      li.addEventListener("touchstart", function () {
        longPressed = false;
        pressTimer = setTimeout(function () {
          longPressed = true;
          openSheet(entry, li);
        }, 500);
      }, { passive: true });
      li.addEventListener("touchmove", function () { clearTimeout(pressTimer); }, { passive: true });
      li.addEventListener("touchend", function () { clearTimeout(pressTimer); });

      li.addEventListener("click", function () {
        if (longPressed) {
          longPressed = false;
          return;
        }
        if (entry.isDir) {
          state.currentDirs = (Array.isArray(entry.raw.Directories) ? entry.raw.Directories : []).concat([entry.name]);
          state.selectedKey = "";
          loadSnapshotFiles();
          return;
        }
        state.selectedKey = entry.relKey;
        renderAll();
        if (isPhoneViewport()) {
          $("webApp").classList.add("mobile-player-open");
        }
      });

      li.addEventListener("keydown", function (ev) {
        if (ev.key === "Enter" || ev.key === " ") {
          ev.preventDefault();
          li.click();
        }
      });

      ul.appendChild(li);
    });
  }

  function bindScrubToMedia(mediaEl) {
    var wrap = $("scrubWrap");
    var scrub = $("mediaScrub");
    var curEl = $("scrubCurrent");
    var totEl = $("scrubTotal");
    wrap.hidden = false;
    scrub.value = "0";
    curEl.textContent = "0:00";
    totEl.textContent = "0:00";

    var playLbl = $("playActionLabel");
    mediaEl.addEventListener("play", function () {
      if (playLbl) playLbl.textContent = "Pause";
    });
    mediaEl.addEventListener("pause", function () {
      if (playLbl) playLbl.textContent = "Play";
    });
    mediaEl.addEventListener("ended", function () {
      if (playLbl) playLbl.textContent = "Play";
    });
    mediaEl.addEventListener("loadedmetadata", function () {
      if (isFinite(mediaEl.duration) && mediaEl.duration > 0) {
        totEl.textContent = formatDuration(mediaEl.duration);
      }
    });
    mediaEl.addEventListener("timeupdate", function () {
      if (isFinite(mediaEl.duration) && mediaEl.duration > 0) {
        scrub.value = String(Math.round((mediaEl.currentTime / mediaEl.duration) * 1000));
        curEl.textContent = formatDuration(mediaEl.currentTime);
      }
    });
    scrub.oninput = function () {
      if (isFinite(mediaEl.duration) && mediaEl.duration > 0) {
        mediaEl.currentTime = (Number(scrub.value) / 1000) * mediaEl.duration;
      }
    };
  }

  function renderPlayer(entry) {
    var stage = $("mediaStage");
    var scrubWrap = $("scrubWrap");
    var titleEl = $("playerTitle");
    var metaEl = $("playerMeta");
    var cardEl = $("detailsCard");
    var actionsEl = $("playerActions");
    var dlBtn = $("downloadActionBtn");
    var playLbl = $("playActionLabel");

    stage.innerHTML = "";
    stage.classList.remove("is-music");
    scrubWrap.hidden = true;
    cardEl.innerHTML = "";

    if (!entry || entry.isDir) {
      var ph = document.createElement("div");
      ph.className = "stage-placeholder-icon type-folder";
      ph.style.color = "var(--type-folder)";
      ph.innerHTML = iconSVG("folder");
      stage.appendChild(ph);
      titleEl.textContent = entry ? entry.name : "No file selected";
      metaEl.textContent = entry
        ? ("Folder · " + entry.childCount + (entry.childCount === 1 ? " item" : " items"))
        : "Choose a file from the list to stream or download";
      cardEl.hidden = true;
      actionsEl.hidden = true;
      return;
    }

    var it = entry.raw;
    titleEl.textContent = entry.name;

    var metaParts = [entry.kind, formatBytes(entry.sizeNum)];
    if (it.Meta && it.Meta.DurationSec) {
      var dStr = formatDuration(it.Meta.DurationSec);
      if (dStr) metaParts.push(dStr);
    }
    if (it.Meta && it.Meta.Width && it.Meta.Height) {
      metaParts.push(it.Meta.Width + "×" + it.Meta.Height);
    }
    metaEl.textContent = metaParts.join(" · ");

    if (entry.type === "video" && it.ContentURL) {
      var vid = document.createElement("video");
      vid.id = "activeMediaEl";
      vid.controls = false;
      vid.playsInline = true;
      vid.preload = "auto";
      vid.style.cursor = "pointer";
      vid.addEventListener("click", function () {
        if (vid.paused) vid.play().catch(function () {});
        else vid.pause();
      });
      vid.addEventListener("dblclick", function () {
        if (vid.requestFullscreen) vid.requestFullscreen().catch(function () {});
      });
      var isMkv = entry.name.toLowerCase().slice(-4) === ".mkv";
      vid.src = (isMkv && state.hasRemux) ? ("/remux/" + encodeURIComponent(entry.relKey)) : it.ContentURL;
      if (it.SubtitleURL) {
        var tr = document.createElement("track");
        tr.kind = "subtitles";
        tr.label = "Subtitles";
        tr.src = it.SubtitleURL;
        tr.default = true;
        vid.appendChild(tr);
      }
      stage.appendChild(vid);
      bindScrubToMedia(vid);
      playLbl.textContent = "Play";
    } else if (entry.type === "music" && it.ContentURL) {
      stage.classList.add("is-music");
      var mWrap = document.createElement("div");
      mWrap.style.display = "flex";
      mWrap.style.flexDirection = "column";
      mWrap.style.alignItems = "center";
      mWrap.style.gap = "16px";
      mWrap.style.padding = "24px";
      var mIcon = document.createElement("div");
      mIcon.className = "stage-placeholder-icon";
      mIcon.style.color = "var(--type-music)";
      mIcon.innerHTML = iconSVG("music");
      var aud = document.createElement("audio");
      aud.id = "activeMediaEl";
      aud.controls = false;
      aud.preload = "auto";
      aud.src = it.ContentURL;
      mWrap.appendChild(mIcon);
      mWrap.appendChild(aud);
      stage.appendChild(mWrap);
      bindScrubToMedia(aud);
      playLbl.textContent = "Play";
    } else if (entry.type === "photo" && it.ContentURL) {
      var img = document.createElement("img");
      img.src = it.ContentURL;
      img.alt = entry.name;
      stage.appendChild(img);
      playLbl.textContent = "Open";
    } else {
      var bIcon = document.createElement("div");
      bIcon.className = "stage-placeholder-icon";
      bIcon.style.color = "var(--type-" + entry.type + ")";
      bIcon.innerHTML = iconSVG(entry.type);
      stage.appendChild(bIcon);
      playLbl.textContent = "Open";
    }

    var details = [];
    var ext = entry.name.indexOf(".") !== -1 ? entry.name.split(".").pop().toUpperCase() : entry.kind;
    if (it.Meta && it.Meta.VideoCodec) {
      details.push(["Format", it.Meta.VideoCodec.toUpperCase()]);
    } else {
      details.push(["Format", ext]);
    }
    if (it.Meta && it.Meta.Width && it.Meta.Height) {
      details.push(["Resolution", it.Meta.Height + "p (" + it.Meta.Width + "×" + it.Meta.Height + ")"]);
    } else if (it.Meta && it.Meta.Artist) {
      details.push(["Artist", it.Meta.Artist]);
    }
    if (entry.modDate > 86400) {
      details.push(["Date added", formatDate(entry.modDate)]);
    }

    details.forEach(function (pair) {
      var row = document.createElement("div");
      row.className = "details-row";
      var dt = document.createElement("dt");
      dt.textContent = pair[0];
      var dd = document.createElement("dd");
      dd.textContent = pair[1];
      row.appendChild(dt);
      row.appendChild(dd);
      cardEl.appendChild(row);
    });
    cardEl.hidden = details.length === 0;

    dlBtn.href = it.ContentURL || "#";
    dlBtn.setAttribute("download", entry.name);
    actionsEl.hidden = false;
  }

  function renderAll() {
    renderBreadcrumbs();
    var entries = visibleEntries();

    var selected = null;
    entries.forEach(function (e) {
      if (e.relKey === state.selectedKey) selected = e;
    });
    if (!selected && !isPhoneViewport()) {
      for (var i = 0; i < entries.length; i++) {
        if (!entries[i].isDir) {
          selected = entries[i];
          break;
        }
      }
      if (!selected && entries.length > 0) selected = entries[0];
      if (selected) state.selectedKey = selected.relKey;
    }

    renderList(entries);
    renderPlayer(selected);
  }

  // Context-aware "Open in…" sheet / popover (DESIGN.md §4)
  function buildOpenInOptions(entry) {
    var origin = window.location.origin;
    var dirQuery = state.currentDirs.map(function (d) { return "dirs=" + encodeURIComponent(d); }).join("&");
    var qSuffix = dirQuery ? ("?" + dirQuery) : "";
    var davPath = "/webdav/" + (state.currentDirs.length ? state.currentDirs.map(encodeURIComponent).join("/") + "/" : "");

    var xspfHref = (entry && !entry.isDir && entry.raw && entry.raw.VlcURL)
      ? entry.raw.VlcURL
      : ("/list/xspf/" + qSuffix);
    var copyHref = (entry && !entry.isDir && entry.raw && entry.raw.ContentURL)
      ? (origin + entry.raw.ContentURL)
      : (origin + "/" + qSuffix);

    var apps = {
      vlc: {
        id: "vlc",
        label: "VLC (.xspf)",
        href: xspfHref,
        icon: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M9.5 4.5h5l3.2 12.5H6.3L9.5 4.5Z" fill="#EA580C"/><path d="M7.6 12h8.8l-.8-3H8.4l-.8 3Z" fill="#FFFFFF" opacity="0.85"/><rect x="4" y="17" width="16" height="2.8" rx="1.2" fill="#EA580C"/></svg>'
      },
      subsonic: {
        id: "subsonic",
        label: "Music app (Subsonic)",
        href: "/rest/ping.view",
        copyText: origin + "/rest",
        icon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18V6l11-2v12"/><circle cx="6.5" cy="18" r="2.4"/><circle cx="17.5" cy="16" r="2.4"/></svg>'
      },
      rss: {
        id: "rss",
        label: "Podcast (RSS)",
        href: "/list/rss/" + qSuffix,
        icon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="6" cy="18" r="1.6" fill="currentColor"/><path d="M4.5 11.5a8 8 0 0 1 8 8M4.5 5.5a14 14 0 0 1 14 14"/></svg>'
      },
      opds: {
        id: "opds",
        label: "E-reader (OPDS)",
        href: "/list/opds/" + qSuffix,
        icon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M3.5 5.5h6a2.5 2.5 0 0 1 2.5 2.5v11a2 2 0 0 0-2-2h-6.5v-11.5Zm17 0h-6a2.5 2.5 0 0 0-2.5 2.5v11a2 2 0 0 1 2-2h6.5v-11.5Z"/></svg>'
      },
      webdav: {
        id: "webdav",
        label: "Files (WebDAV)",
        href: davPath,
        copyText: origin + davPath,
        icon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M3.5 7A2 2 0 0 1 5.5 5h4l2 2h7a2 2 0 0 1 2 2v8.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V7Z"/></svg>'
      },
      copy: {
        id: "copy",
        label: "Copy link",
        copyOnly: copyHref,
        icon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><path d="M10 14a4.5 4.5 0 0 0 6.36 0l2.83-2.83a4.5 4.5 0 0 0-6.36-6.36L11.2 6.4"/><path d="M14 10a4.5 4.5 0 0 0-6.36 0L4.8 12.83a4.5 4.5 0 1 0 6.36 6.36l1.6-1.6"/></svg>'
      }
    };

    var type = entry ? entry.type : "folder";
    var order;
    if (type === "music") {
      order = ["subsonic", "rss", "vlc", "opds", "webdav", "copy"];
    } else if (type === "book") {
      order = ["opds", "webdav", "vlc", "subsonic", "rss", "copy"];
    } else if (type === "photo" || type === "folder") {
      order = ["webdav", "vlc", "subsonic", "rss", "opds", "copy"];
    } else {
      order = ["vlc", "subsonic", "rss", "opds", "webdav", "copy"];
    }
    return order.map(function (k) { return apps[k]; });
  }

  function copyToClipboard(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text).then(function () {
        showToast("Link copied");
      }).catch(function () {});
    }
    var ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); showToast("Link copied"); } catch (e) {}
    document.body.removeChild(ta);
    return Promise.resolve();
  }

  function openSheet(entry, triggerEl) {
    state.sheetTargetEntry = entry || currentSelectedEntry();
    state.sheetReturnFocus = triggerEl || document.activeElement;

    var listEl = $("openInList");
    listEl.innerHTML = "";
    var options = buildOpenInOptions(state.sheetTargetEntry);

    options.forEach(function (opt) {
      if (opt.copyOnly) {
        var btn = document.createElement("button");
        btn.type = "button";
        btn.className = "sheet-row";
        btn.setAttribute("role", "menuitem");
        btn.innerHTML = '<span class="sheet-row-icon">' + opt.icon + "</span><span></span>";
        btn.lastChild.textContent = opt.label;
        btn.addEventListener("click", function () {
          copyToClipboard(opt.copyOnly);
          closeSheet();
        });
        listEl.appendChild(btn);
      } else {
        var a = document.createElement("a");
        a.className = "sheet-row";
        a.setAttribute("role", "menuitem");
        a.href = opt.href;
        a.innerHTML = '<span class="sheet-row-icon">' + opt.icon + "</span><span></span>";
        a.lastChild.textContent = opt.label;
        a.addEventListener("click", function (ev) {
          if (opt.copyText) {
            ev.preventDefault();
            copyToClipboard(opt.copyText);
          }
          closeSheet();
        });
        listEl.appendChild(a);
      }
    });

    var sheetEl = $("openInSheet");
    sheetEl.style.top = "";
    sheetEl.style.bottom = "";
    sheetEl.style.right = "";

    $("openInScrim").hidden = false;
    sheetEl.hidden = false;
    $("openInPopoverBtn").setAttribute("aria-expanded", "true");

    if (!isPhoneViewport() && triggerEl && typeof triggerEl.getBoundingClientRect === "function") {
      var rect = triggerEl.getBoundingClientRect();
      var sheetHeight = sheetEl.offsetHeight || 396;
      var rightOffset = Math.max(16, Math.round(window.innerWidth - rect.right));
      sheetEl.style.right = rightOffset + "px";
      if (rect.top >= sheetHeight + 16) {
        sheetEl.style.bottom = Math.round(window.innerHeight - rect.top + 8) + "px";
      } else {
        sheetEl.style.bottom = "auto";
        sheetEl.style.top = Math.min(window.innerHeight - sheetHeight - 12, Math.round(rect.bottom + 8)) + "px";
      }
    }

    var firstFocusable = listEl.querySelector("a, button") || $("closeSheetBtn");
    if (firstFocusable) firstFocusable.focus();
  }

  function closeSheet() {
    $("openInScrim").hidden = true;
    $("openInSheet").hidden = true;
    $("openInPopoverBtn").setAttribute("aria-expanded", "false");
    if (state.sheetReturnFocus && typeof state.sheetReturnFocus.focus === "function") {
      state.sheetReturnFocus.focus();
    }
    state.sheetReturnFocus = null;
  }

  function currentSelectedEntry() {
    var entries = visibleEntries();
    for (var i = 0; i < entries.length; i++) {
      if (entries[i].relKey === state.selectedKey) return entries[i];
    }
    return entries[0] || null;
  }

  function setCategory(cat) {
    state.category = cat;
    document.querySelectorAll(".chip-hit[data-category]").forEach(function (btn) {
      var active = btn.getAttribute("data-category") === cat;
      btn.classList.toggle("is-selected", active);
      btn.setAttribute("aria-selected", active ? "true" : "false");
    });
    document.querySelectorAll(".rail-item[data-category]").forEach(function (btn) {
      btn.classList.toggle("is-selected", btn.getAttribute("data-category") === cat);
    });
    loadSnapshotFiles();
  }

  // Event bindings
  document.querySelectorAll(".chip-hit[data-category], .rail-item[data-category]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      setCategory(btn.getAttribute("data-category"));
    });
  });

  document.querySelectorAll(".tabbar-btn[data-tab]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var tab = btn.getAttribute("data-tab");
      state.activeTab = tab === "search" ? "browse" : tab;
      document.querySelectorAll(".tabbar-btn[data-tab]").forEach(function (b) {
        var isCur = b.getAttribute("data-tab") === tab;
        b.classList.toggle("is-active", isCur);
        if (isCur) b.setAttribute("aria-current", "page");
        else b.removeAttribute("aria-current");
      });
      $("webApp").classList.remove("mobile-player-open");
      loadSnapshotFiles();
      if (tab === "search") {
        $("searchInput").focus();
      }
    });
  });

  var webSearchTimer = null;
  $("searchInput").addEventListener("input", function (e) {
    state.searchQuery = e.target.value || "";
    clearTimeout(webSearchTimer);
    webSearchTimer = setTimeout(function () {
      loadSnapshotFiles();
    }, 100);
  });

  $("sortOrderBtn").addEventListener("click", function () {
    state.sortAsc = !state.sortAsc;
    renderAll();
  });

  // Desktop (>=1200px) Grid / Table switch & Connect links
  (function initDesktopControls() {
    var gridBtn = $("desktopGridBtn");
    var tblBtn = $("desktopTableBtn");
    var appEl = $("webApp");
    function setDesktopView(mode) {
      if (!appEl || !gridBtn || !tblBtn) return;
      var isGrid = mode === "grid";
      appEl.classList.toggle("desktop-grid-mode", isGrid);
      gridBtn.classList.toggle("is-active", isGrid);
      tblBtn.classList.toggle("is-active", !isGrid);
      try { localStorage.setItem("silo-web-dview", mode); } catch (e) {}
    }
    try {
      var savedView = localStorage.getItem("silo-web-dview");
      if (savedView === "grid" || savedView === "table") setDesktopView(savedView);
    } catch (e) {}
    if (gridBtn) gridBtn.addEventListener("click", function () { setDesktopView("grid"); });
    if (tblBtn) tblBtn.addEventListener("click", function () { setDesktopView("table"); });

    var connList = $("desktopConnectList");
    if (connList) {
      connList.addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-connect-proto]");
        if (!btn) return;
        var proto = btn.getAttribute("data-connect-proto");
        var origin = window.location.origin;
        var dirQuery = state.currentDirs.map(function (d) { return "dirs=" + encodeURIComponent(d); }).join("&");
        var qSuffix = dirQuery ? ("?" + dirQuery) : "";
        var davPath = "/webdav/" + (state.currentDirs.length ? state.currentDirs.map(encodeURIComponent).join("/") + "/" : "");
        if (proto === "vlc") window.open("/list/xspf/" + qSuffix, "_blank", "noopener");
        else if (proto === "rss") window.open("/list/rss/" + qSuffix, "_blank", "noopener");
        else if (proto === "opds") window.open("/list/opds/" + qSuffix, "_blank", "noopener");
        else if (proto === "subsonic") copyToClipboard(origin + "/rest");
        else if (proto === "webdav") copyToClipboard(origin + davPath);
        else if (proto === "s3") copyToClipboard(origin + "/s3/silo");
        else if (proto === "dlna") copyToClipboard(origin + "/dlna/device.xml");
      });
    }
  })();

  $("themeSwitchBtn").addEventListener("click", function () {
    var next = isDarkActive() ? "light" : "dark";
    document.documentElement.setAttribute("data-theme", next);
    try { localStorage.setItem("silo-web-theme", next); } catch (e) {}
  });

  $("playerBackBtn").addEventListener("click", function () {
    var media = $("activeMediaEl");
    if (media && typeof media.pause === "function") media.pause();
    $("webApp").classList.remove("mobile-player-open");
  });

  $("playActionBtn").addEventListener("click", function () {
    var media = $("activeMediaEl");
    if (media && typeof media.play === "function") {
      if (media.paused) media.play().catch(function () {});
      else media.pause();
      return;
    }
    var entry = currentSelectedEntry();
    if (entry && entry.raw && entry.raw.ContentURL) {
      window.open(entry.raw.ContentURL, "_blank", "noopener");
    }
  });

  $("shareActionBtn").addEventListener("click", function () {
    var entry = currentSelectedEntry();
    if (navigator.share && entry && entry.raw && entry.raw.ContentURL) {
      navigator.share({
        title: entry.name,
        url: window.location.origin + entry.raw.ContentURL
      }).catch(function () {});
      return;
    }
    openSheet(entry, $("shareActionBtn"));
  });

  $("openInPopoverBtn").addEventListener("click", function () {
    if (!$("openInSheet").hidden) closeSheet();
    else openSheet(currentSelectedEntry(), $("openInPopoverBtn"));
  });
  $("playerMoreBtn").addEventListener("click", function () {
    openSheet(currentSelectedEntry(), $("playerMoreBtn"));
  });
  $("phoneOpenInTopBtn").addEventListener("click", function () {
    openSheet(null, $("phoneOpenInTopBtn"));
  });

  $("openInScrim").addEventListener("click", closeSheet);
  $("closeSheetBtn").addEventListener("click", closeSheet);
  $("cancelSheetBtn").addEventListener("click", closeSheet);

  // Swipe-down gesture to close bottom sheet
  var touchStartY = 0;
  $("openInSheet").addEventListener("touchstart", function (ev) {
    if (ev.touches && ev.touches.length === 1) {
      touchStartY = ev.touches[0].clientY;
    }
  }, { passive: true });
  $("openInSheet").addEventListener("touchend", function (ev) {
    if (ev.changedTouches && ev.changedTouches.length === 1) {
      var dy = ev.changedTouches[0].clientY - touchStartY;
      if (dy > 60) closeSheet();
    }
  });

  // Focus trap inside "Open in…" sheet while open + Escape close
  document.addEventListener("keydown", function (ev) {
    var sheet = $("openInSheet");
    if (sheet.hidden) return;
    if (ev.key === "Escape") {
      ev.preventDefault();
      closeSheet();
      return;
    }
    if (ev.key === "Tab") {
      var focusables = Array.prototype.slice.call(
        sheet.querySelectorAll('a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])')
      ).filter(function (el) {
        return el.offsetParent !== null;
      });
      if (!focusables.length) return;
      var first = focusables[0];
      var last = focusables[focusables.length - 1];
      if (ev.shiftKey && document.activeElement === first) {
        ev.preventDefault();
        last.focus();
      } else if (!ev.shiftKey && document.activeElement === last) {
        ev.preventDefault();
        first.focus();
      }
    }
  });

  window.addEventListener("resize", function () {
    renderBreadcrumbs();
  });

  function buildFilesQueryUrl() {
    var params = new URLSearchParams();
    var flatten = state.activeTab === "recent" || state.category !== "all" || state.searchQuery.trim() !== "";
    params.set("orderby", state.activeTab === "recent" ? "date" : "name");
    params.set("page", "1");
    params.set("pagesize", flatten ? "300" : "500");
    state.currentDirs.forEach(function (seg) {
      params.append("dirs", seg);
    });
    var q = state.searchQuery.trim();
    if (q) {
      params.set("q", q);
    }
    if (!flatten) {
      params.set("direct", "1");
    }
    return "/api/files?" + params.toString();
  }

  function loadSnapshotFiles() {
    return Promise.all([
      fetch("/health").then(function (r) { return r.ok ? r.json() : null; }).catch(function () { return null; }),
      fetch(buildFilesQueryUrl()).then(function (r) {
        if (!r.ok) throw new Error("HTTP " + r.status);
        return r.json();
      })
    ]).then(function (pair) {
      var health = pair[0];
      var files = pair[1];
      setConnectionUI(true);
      if (health) {
        state.hasRemux = Boolean(health.remux);
        state.lastCycle = String(health.lastCycle || "");
      }
      state.allItems = Array.isArray(files) ? files : [];
      renderAll();
    }).catch(function () {
      setConnectionUI(false);
    });
  }

  function pollCycle() {
    fetch("/cycle/").then(function (r) {
      if (!r.ok) throw new Error("offline");
      return r.json();
    }).then(function (cy) {
      setConnectionUI(true);
      var s = String(cy || "");
      if (s && s !== state.lastCycle) {
        state.lastCycle = s;
        loadSnapshotFiles();
      }
    }).catch(function () {
      setConnectionUI(false);
    });
  }

  loadSnapshotFiles();
  setInterval(pollCycle, 8000);
})();
