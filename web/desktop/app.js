(function () {
  "use strict";

  // Scrub initial ?token= query parameter from location history cleanly
  if (window.location.search.indexOf("token=") !== -1 && window.history && window.history.replaceState) {
    window.history.replaceState(null, "", "/");
  }

  var state = {
    status: null,
    lastFrameURL: "",
    lastStateKey: "",
    lastQrTarget: "",
    applyTimer: null,
    browseCurrentPath: "",
    browseParentPath: ""
  };

  function $(id) {
    return document.getElementById(id);
  }

  (function initTheme() {
    var saved = null;
    try { saved = localStorage.getItem("silo-desktop-theme"); } catch (e) {}
    if (saved === "light" || saved === "dark") {
      document.documentElement.setAttribute("data-theme", saved);
    }
    $("themeToggleBtn").addEventListener("click", function () {
      var next = document.documentElement.getAttribute("data-theme") === "light" ? "dark" : "light";
      document.documentElement.setAttribute("data-theme", next);
      try { localStorage.setItem("silo-desktop-theme", next); } catch (e) {}
    });
  })();

  function apiFetch(path, opts) {
    var options = opts || {};
    options.credentials = "same-origin";
    options.headers = Object.assign({ "Content-Type": "application/json" }, options.headers || {});
    return fetch(path, options).then(function (resp) {
      return resp.json().catch(function () { return {}; }).then(function (data) {
        if (!resp.ok) {
          throw new Error((data && data.error) || ("Request failed (" + resp.status + ")"));
        }
        return data;
      });
    });
  }

  function basename(p) {
    if (!p) return "Folder";
    var trimmed = p.replace(/[\\/]+$/, "");
    if (!trimmed) return p;
    var parts = trimmed.split(/[\\/]/);
    return parts[parts.length - 1] || trimmed;
  }

  function showApplying(flag) {
    $("applyStatePill").hidden = !flag;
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

  function collectDraftConfig() {
    var base = (state.status && state.status.config) ? Object.assign({}, state.status.config) : {};
    document.querySelectorAll("input[data-cap]").forEach(function (el) {
      base[el.getAttribute("data-cap")] = Boolean(el.checked);
    });
    var portVal = parseInt($("advPort").value, 10);
    if (portVal >= 1 && portVal <= 65535) base.port = portVal;
    var syncVal = parseInt($("advSyncSec").value, 10);
    if (syncVal >= 5) base.syncSec = syncVal;
    base.dlnaName = $("advDLNAName").value.trim();
    base.apiKey = $("advAPIKey").value.trim();
    base.uiStyle = $("uiStyleSelect").value || "/modern/";
    return base;
  }

  function applyConfig(nextCfg, runState) {
    showApplying(true);
    showError("");
    var payload = Object.assign({}, nextCfg);
    if (typeof runState === "boolean") {
      payload.restart = runState;
    }
    return apiFetch("/api/desktop/apply", {
      method: "POST",
      body: JSON.stringify(payload)
    }).then(function (st) {
      showApplying(false);
      renderStatus(st, true);
      return st;
    }).catch(function (err) {
      showApplying(false);
      showError(err.message);
    });
  }

  function scheduleCapabilityApply() {
    if (state.applyTimer) clearTimeout(state.applyTimer);
    showApplying(true);
    state.applyTimer = setTimeout(function () {
      var draft = collectDraftConfig();
      var shouldRun = state.status ? Boolean(state.status.running) : true;
      applyConfig(draft, shouldRun);
    }, 120);
  }

  function copyText(text, btn) {
    if (!navigator.clipboard) return;
    navigator.clipboard.writeText(text).then(function () {
      if (!btn) return;
      var orig = btn.textContent;
      btn.textContent = "Copied!";
      setTimeout(function () { btn.textContent = orig; }, 1100);
    });
  }

  function renderQR(st) {
    var qrTarget = st.wifiQrUrl || (st.serverUrl + (st.config.uiStyle || "/modern/"));
    var isLan = Boolean(st.config.allowLan && st.lanUrl);
    $("qrInlineTitle").textContent = isLan ? "Scan on Home Wi-Fi" : "Localhost Only (Enable Wi-Fi above)";
    $("qrInlineSubtitle").textContent = isLan
      ? "Open your phone or tablet camera to browse & stream immediately."
      : "Turn on 'Share on Wi-Fi / LAN' so phones & TVs can connect.";
    $("qrInlineUrl").textContent = qrTarget;
    $("qrModalUrl").textContent = qrTarget;
    $("qrModalHint").textContent = isLan
      ? "Point any phone or tablet camera on your Wi-Fi network at this QR code:"
      : "Currently restricted to this computer (enable 'Share on Wi-Fi / LAN' for phone access):";

    if (state.lastQrTarget !== qrTarget) {
      state.lastQrTarget = qrTarget;
      var imgSrc = "/api/desktop/qr.svg?text=" + encodeURIComponent(qrTarget);
      $("qrInlineImg").src = imgSrc;
      $("qrModalImg").src = imgSrc;
    }
  }

  function renderEndpoints(st) {
    var container = $("endpointsList");
    var cfg = st.config;
    var baseOrigin = (cfg.allowLan && st.lanUrl) ? st.lanUrl : st.serverUrl;
    var rows = [];

    if (cfg.allowLan && st.lanUrl) {
      rows.push({ label: "Wi-Fi / Phone / Tablet URL", url: st.lanUrl + cfg.uiStyle });
    }
    rows.push({ label: "This Computer", url: st.serverUrl + cfg.uiStyle });

    if (cfg.webdav) {
      rows.push({ label: "Finder / Explorer Drive (WebDAV)", url: baseOrigin + "/webdav/", action: "webdav", actionLabel: "Mount" });
    }
    if (cfg.subsonic) {
      rows.push({ label: "Music Apps (OpenSubsonic)", url: baseOrigin });
    }
    if (cfg.dlna) {
      var tvName = (st.health && st.health.dlnaName) || cfg.dlnaName || "Auto-discovered on Wi-Fi";
      rows.push({ label: "Smart TVs (DLNA/UPnP)", url: tvName, copyVal: baseOrigin + "/dlna/device.xml" });
    }
    if (cfg.inbox) {
      rows.push({ label: "Drop-Box Inbox", url: baseOrigin + "/inbox/" });
    }
    if (cfg.s3Api) {
      rows.push({ label: "S3 Endpoint", url: baseOrigin + "/s3" });
    }
    rows.push({ label: "Podcast RSS / E-Reader OPDS", url: baseOrigin + "/list/rss/", secondCopy: baseOrigin + "/list/opds/" });

    container.innerHTML = "";
    rows.forEach(function (r) {
      var row = document.createElement("div");
      row.className = "ep-row";

      var info = document.createElement("div");
      info.className = "ep-info";
      var lbl = document.createElement("div");
      lbl.className = "ep-label";
      lbl.textContent = r.label;
      var u = document.createElement("div");
      u.className = "ep-url";
      u.textContent = r.url;
      u.title = r.url;
      info.appendChild(lbl);
      info.appendChild(u);

      var actions = document.createElement("div");
      actions.className = "ep-actions";

      if (r.action === "webdav") {
        var mountBtn = document.createElement("button");
        mountBtn.type = "button";
        mountBtn.className = "ep-btn";
        mountBtn.textContent = r.actionLabel;
        mountBtn.addEventListener("click", triggerMountWebDAV);
        actions.appendChild(mountBtn);
      }

      var copyBtn = document.createElement("button");
      copyBtn.type = "button";
      copyBtn.className = "ep-btn";
      copyBtn.textContent = "Copy";
      copyBtn.addEventListener("click", function () {
        copyText(r.copyVal || r.url, copyBtn);
      });
      actions.appendChild(copyBtn);

      if (r.secondCopy) {
        var opdsBtn = document.createElement("button");
        opdsBtn.type = "button";
        opdsBtn.className = "ep-btn";
        opdsBtn.textContent = "OPDS";
        opdsBtn.addEventListener("click", function () {
          copyText(r.secondCopy, opdsBtn);
        });
        actions.appendChild(opdsBtn);
      }

      row.appendChild(info);
      row.appendChild(actions);
      container.appendChild(row);
    });
  }

  function renderQuickDirs(st) {
    var row = $("quickDirsRow");
    row.innerHTML = "";
    var activeBase = st.config.baseDir;
    var items = (st.quickDirs || []).slice();
    var have = {};
    items.forEach(function (q) { have[q.path] = true; });
    (st.config.recentDirs || []).forEach(function (p) {
      if (!have[p]) {
        have[p] = true;
        items.push({ label: basename(p), path: p });
      }
    });

    items.forEach(function (item) {
      var chip = document.createElement("button");
      chip.type = "button";
      chip.className = "quick-chip" + (item.path === activeBase ? " active" : "");
      chip.textContent = item.label;
      chip.title = item.path;
      chip.addEventListener("click", function () {
        if (item.path === activeBase) return;
        var draft = collectDraftConfig();
        draft.baseDir = item.path;
        applyConfig(draft, true);
      });
      row.appendChild(chip);
    });
  }

  function renderStatus(st, forceFrameReload) {
    state.status = st;
    var cfg = st.config;

    $("versionLabel").textContent = "v" + (st.version || "1.0.0") + (st.os === "darwin" ? " · Menu Bar Active" : " · Tray Active");

    var dot = $("statusDot");
    var head = $("statusHeadline");
    var meta = $("statusMeta");
    var pwr = $("powerToggleBtn");
    if (st.running) {
      dot.className = "status-dot running";
      var itemCount = (st.health && typeof st.health.items === "number") ? st.health.items : 0;
      head.textContent = "Running · " + itemCount + (itemCount === 1 ? " item" : " items");
      meta.textContent = (cfg.allowLan && st.lanIp ? ("Wi-Fi " + st.lanIp + ":" + cfg.port) : ("Localhost :" + cfg.port)) + (cfg.readOnly ? " · Read-Only" : " · Read/Write");
      pwr.textContent = "Stop";
      pwr.className = "power-btn";
    } else {
      dot.className = "status-dot";
      head.textContent = "Stopped";
      meta.textContent = "Port " + cfg.port + " paused";
      pwr.textContent = "▶ Start";
      pwr.className = "power-btn start-mode";
    }

    $("mountDriveBtn").disabled = !st.running || !cfg.webdav;
    $("quickBrowserBtn").disabled = !st.running;

    showError(st.lastError || "");

    $("activeFolderName").textContent = basename(cfg.baseDir);
    $("activeFolderPath").textContent = cfg.baseDir;
    renderQuickDirs(st);

    document.querySelectorAll("input[data-cap]").forEach(function (el) {
      var key = el.getAttribute("data-cap");
      el.checked = Boolean(cfg[key]);
    });

    var ffm = $("ffmpegBadge");
    ffm.textContent = st.hasFfmpeg ? "ffmpeg ready" : "optional ffmpeg";
    ffm.className = "tool-badge" + (st.hasFfmpeg ? "" : " missing");

    var ffp = $("ffprobeBadge");
    ffp.textContent = st.hasFfprobe ? "ffprobe ready" : "optional ffmpeg";
    ffp.className = "tool-badge" + (st.hasFfprobe ? "" : " missing");

    if (document.activeElement !== $("advPort")) $("advPort").value = cfg.port;
    if (document.activeElement !== $("advSyncSec")) $("advSyncSec").value = cfg.syncSec;
    if (document.activeElement !== $("advDLNAName")) $("advDLNAName").value = cfg.dlnaName || "";
    if (document.activeElement !== $("advAPIKey")) $("advAPIKey").value = cfg.apiKey || "";
    $("uiStyleSelect").value = cfg.uiStyle || "/modern/";

    if (Array.isArray(st.logs) && st.logs.length) {
      $("logsPre").textContent = st.logs.join("\n");
    }

    renderQR(st);
    renderEndpoints(st);

    var targetFrameURL = st.serverUrl + (cfg.uiStyle || "/modern/");
    $("workspaceUrlPill").textContent = targetFrameURL;
    var overlay = $("stoppedOverlay");
    var frame = $("siloWorkspaceFrame");

    if (!st.running) {
      overlay.hidden = false;
      state.lastFrameURL = "";
    } else {
      overlay.hidden = true;
      var stateKey = String(st.stateSeq) + "|" + targetFrameURL;
      if (forceFrameReload || state.lastFrameURL !== targetFrameURL || state.lastStateKey !== stateKey) {
        state.lastFrameURL = targetFrameURL;
        state.lastStateKey = stateKey;
        frame.src = targetFrameURL;
      }
    }
  }

  function refreshStatus() {
    return apiFetch("/api/desktop/status").then(function (st) {
      renderStatus(st, false);
    }).catch(function () {});
  }

  function triggerMountWebDAV() {
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "webdav" })
    }).catch(function (e) { showError(e.message); });
  }

  function triggerOpenBrowser() {
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "web" })
    }).catch(function (e) { showError(e.message); });
  }

  // Visual Folder Picker Modal
  function loadModalDir(dirPath) {
    var q = dirPath ? ("?path=" + encodeURIComponent(dirPath)) : "";
    return apiFetch("/api/desktop/dirs" + q).then(function (res) {
      state.browseCurrentPath = res.currentPath;
      state.browseParentPath = res.parentPath || "";
      $("dirPathInput").value = res.currentPath;
      $("modalSelectedPreview").textContent = res.currentPath;
      $("dirUpBtn").disabled = !res.parentPath;

      var quickEl = $("modalQuickList");
      quickEl.innerHTML = "";
      (res.quickDirs || []).forEach(function (qd) {
        var b = document.createElement("button");
        b.type = "button";
        b.className = "modal-shortcut-btn" + (qd.path === res.currentPath ? " active" : "");
        b.textContent = qd.label;
        b.addEventListener("click", function () { loadModalDir(qd.path); });
        quickEl.appendChild(b);
      });

      var listEl = $("modalDirEntries");
      listEl.innerHTML = "";
      if (!res.entries || !res.entries.length) {
        var empty = document.createElement("div");
        empty.style.padding = "12px";
        empty.style.color = "var(--muted)";
        empty.textContent = "No subfolders inside this directory.";
        listEl.appendChild(empty);
      } else {
        res.entries.forEach(function (entry) {
          var item = document.createElement("button");
          item.type = "button";
          item.className = "dir-entry-btn";
          item.innerHTML = "<span>📁</span><span></span>";
          item.lastChild.textContent = entry.name;
          item.addEventListener("click", function () {
            loadModalDir(entry.path);
          });
          listEl.appendChild(item);
        });
      }
    }).catch(function (err) {
      showError(err.message);
    });
  }

  function openFolderModal() {
    var start = (state.status && state.status.config && state.status.config.baseDir) || "";
    $("folderModal").hidden = false;
    loadModalDir(start);
  }

  function closeFolderModal() {
    $("folderModal").hidden = true;
  }

  // Event Wire-Up
  $("powerToggleBtn").addEventListener("click", function () {
    var endpoint = (state.status && state.status.running) ? "/api/desktop/stop" : "/api/desktop/start";
    showApplying(true);
    apiFetch(endpoint, { method: "POST" }).then(function (st) {
      showApplying(false);
      renderStatus(st, true);
    }).catch(function (err) {
      showApplying(false);
      showError(err.message);
    });
  });

  $("overlayStartBtn").addEventListener("click", function () {
    $("powerToggleBtn").click();
  });

  $("mountDriveBtn").addEventListener("click", triggerMountWebDAV);
  $("quickBrowserBtn").addEventListener("click", triggerOpenBrowser);
  $("openBrowserBtn").addEventListener("click", triggerOpenBrowser);

  $("showQrModalBtn").addEventListener("click", function () {
    $("qrModal").hidden = false;
  });
  $("qrInlineCard").addEventListener("click", function () {
    $("qrModal").hidden = false;
  });
  $("closeQrModalBtn").addEventListener("click", function () {
    $("qrModal").hidden = true;
  });
  $("qrModal").addEventListener("click", function (e) {
    if (e.target === $("qrModal")) $("qrModal").hidden = true;
  });

  $("chooseFolderNativeBtn").addEventListener("click", function () {
    if (state.status && !state.status.nativePicker) {
      openFolderModal();
      return;
    }
    apiFetch("/api/desktop/pick-dir", { method: "POST" }).then(function (res) {
      if (!res.supported) {
        openFolderModal();
        return;
      }
      if (res.cancelled || !res.path) return;
      var draft = collectDraftConfig();
      draft.baseDir = res.path;
      applyConfig(draft, true);
    }).catch(function () {
      openFolderModal();
    });
  });

  $("browseFolderModalBtn").addEventListener("click", openFolderModal);
  $("closeFolderModalBtn").addEventListener("click", closeFolderModal);
  $("cancelFolderModalBtn").addEventListener("click", closeFolderModal);
  $("folderModal").addEventListener("click", function (e) {
    if (e.target === $("folderModal")) closeFolderModal();
  });
  $("dirUpBtn").addEventListener("click", function () {
    if (state.browseParentPath) loadModalDir(state.browseParentPath);
  });
  $("dirGoBtn").addEventListener("click", function () {
    var p = $("dirPathInput").value.trim();
    if (p) loadModalDir(p);
  });
  $("dirPathInput").addEventListener("keydown", function (e) {
    if (e.key === "Enter") $("dirGoBtn").click();
  });
  $("confirmFolderModalBtn").addEventListener("click", function () {
    var chosen = state.browseCurrentPath || $("dirPathInput").value.trim();
    closeFolderModal();
    if (!chosen) return;
    var draft = collectDraftConfig();
    draft.baseDir = chosen;
    applyConfig(draft, true);
  });

  document.querySelectorAll("input[data-cap]").forEach(function (el) {
    el.addEventListener("change", scheduleCapabilityApply);
  });

  $("saveAdvancedBtn").addEventListener("click", function () {
    var draft = collectDraftConfig();
    applyConfig(draft, true);
  });

  $("uiStyleSelect").addEventListener("change", function () {
    var draft = collectDraftConfig();
    var keepRunning = state.status ? Boolean(state.status.running) : true;
    applyConfig(draft, keepRunning);
  });

  $("reloadFrameBtn").addEventListener("click", function () {
    if (state.status && state.status.running) {
      $("siloWorkspaceFrame").src = state.status.serverUrl + (state.status.config.uiStyle || "/modern/");
    }
  });

  $("revealFolderBtn").addEventListener("click", function () {
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "folder" })
    }).catch(function (e) { showError(e.message); });
  });

  $("refreshStatusBtn").addEventListener("click", refreshStatus);

  $("toggleSidebarBtn").addEventListener("click", function () {
    $("appShell").classList.toggle("sidebar-collapsed");
  });

  function closeQuitModal() {
    $("quitModal").hidden = true;
  }

  $("quitAppBtn").addEventListener("click", function () {
    $("quitModal").hidden = false;
  });
  $("closeQuitModalBtn").addEventListener("click", closeQuitModal);
  $("cancelQuitModalBtn").addEventListener("click", closeQuitModal);
  $("quitModal").addEventListener("click", function (e) {
    if (e.target === $("quitModal")) closeQuitModal();
  });
  $("confirmQuitModalBtn").addEventListener("click", function () {
    closeQuitModal();
    apiFetch("/api/desktop/quit", { method: "POST" }).catch(function () {});
  });

  refreshStatus();
  setInterval(refreshStatus, 2500);
})();
