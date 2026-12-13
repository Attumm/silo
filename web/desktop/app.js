(function () {
  "use strict";

  var state = {
    status: null,
    lastFrameOriginAndStyle: "",
    lastRestartKey: "",
    applyTimer: null,
    browseCurrentPath: "",
    browseParentPath: ""
  };

  function $(id) {
    return document.getElementById(id);
  }

  // Theme initialization
  (function initTheme() {
    var saved = null;
    try { saved = localStorage.getItem("silo-desktop-theme"); } catch (e) {}
    if (saved === "light" || saved === "dark") {
      document.documentElement.setAttribute("data-theme", saved);
    }
    var btn = $("themeToggleBtn");
    if (btn) {
      btn.addEventListener("click", function () {
        var next = document.documentElement.getAttribute("data-theme") === "light" ? "dark" : "light";
        document.documentElement.setAttribute("data-theme", next);
        try { localStorage.setItem("silo-desktop-theme", next); } catch (e) {}
      });
    }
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
    var pill = $("applyStatePill");
    if (pill) pill.hidden = !flag;
  }

  function showError(msg) {
    var banner = $("errorBanner");
    if (!banner) return;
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

  function applyConfig(nextCfg, restartServer) {
    showApplying(true);
    showError("");
    var payload = Object.assign({}, nextCfg, { restart: restartServer !== false });
    return apiFetch("/api/desktop/apply", {
      method: "POST",
      body: JSON.stringify(payload)
    }).then(function (st) {
      showApplying(false);
      renderStatus(st, restartServer !== false);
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
    }, 160);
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

  function renderEndpoints(st) {
    var container = $("endpointsList");
    if (!container) return;
    var cfg = st.config;
    var baseOrigin = (cfg.allowLan && st.lanUrl) ? st.lanUrl : st.serverUrl;
    var rows = [];

    if (cfg.allowLan && st.lanUrl) {
      rows.push({ label: "Wi-Fi / Phone / TV URL", url: st.lanUrl + cfg.uiStyle });
    }
    rows.push({ label: "Local Browser URL", url: st.serverUrl + cfg.uiStyle });

    if (cfg.webdav) {
      rows.push({ label: "Finder / Explorer WebDAV", url: baseOrigin + "/webdav/", action: "webdav", actionLabel: "Mount" });
    }
    if (cfg.subsonic) {
      rows.push({ label: "OpenSubsonic Music Server", url: baseOrigin });
    }
    if (cfg.dlna) {
      var tvName = (st.health && st.health.dlnaName) || cfg.dlnaName || "Auto-discovered on Wi-Fi";
      rows.push({ label: "Smart TVs (DLNA/UPnP)", url: tvName, noCopy: !st.lanUrl, copyVal: baseOrigin + "/dlna/device.xml" });
    }
    if (cfg.inbox) {
      rows.push({ label: "Write-Only Drop-Box", url: baseOrigin + "/inbox/" });
    }
    if (cfg.s3Api) {
      rows.push({ label: "S3 Endpoint", url: baseOrigin + "/s3" });
    }
    rows.push({ label: "Podcast RSS / KOReader OPDS", url: baseOrigin + "/list/rss/", secondCopy: baseOrigin + "/list/opds/" });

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
        mountBtn.addEventListener("click", function () {
          apiFetch("/api/desktop/open-external", {
            method: "POST",
            body: JSON.stringify({ target: "webdav" })
          }).catch(function (e) { showError(e.message); });
        });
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
    if (!row) return;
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

    $("versionLabel").textContent = "v" + (st.version || "1.0.0");

    // Power card
    var dot = $("statusDot");
    var head = $("statusHeadline");
    var meta = $("statusMeta");
    var pwr = $("powerToggleBtn");
    if (st.running) {
      dot.className = "status-dot running";
      var itemCount = (st.health && typeof st.health.items === "number") ? st.health.items : null;
      head.textContent = itemCount !== null ? ("Running · " + itemCount + " items") : "Running";
      meta.textContent = (cfg.allowLan && st.lanIp ? ("Wi-Fi " + st.lanIp + ":" + cfg.port) : ("Localhost :" + cfg.port)) + (cfg.readOnly ? " · Read-Only" : " · Read/Write");
      pwr.textContent = "Stop";
      pwr.className = "power-btn";
    } else {
      dot.className = "status-dot";
      head.textContent = "Stopped";
      meta.textContent = "Port " + cfg.port + " offline";
      pwr.textContent = "▶ Start";
      pwr.className = "power-btn start-mode";
    }

    showError(st.lastError || "");

    // Active folder
    $("activeFolderName").textContent = basename(cfg.baseDir);
    $("activeFolderPath").textContent = cfg.baseDir;
    renderQuickDirs(st);

    // Capabilities switches
    document.querySelectorAll("input[data-cap]").forEach(function (el) {
      var key = el.getAttribute("data-cap");
      el.checked = Boolean(cfg[key]);
    });

    // FFmpeg / FFprobe badges
    var ffm = $("ffmpegBadge");
    if (ffm) {
      ffm.textContent = st.hasFfmpeg ? "ffmpeg ready" : "install ffmpeg";
      ffm.className = "tool-badge" + (st.hasFfmpeg ? "" : " missing");
    }
    var ffp = $("ffprobeBadge");
    if (ffp) {
      ffp.textContent = st.hasFfprobe ? "ffprobe ready" : "install ffmpeg";
      ffp.className = "tool-badge" + (st.hasFfprobe ? "" : " missing");
    }

    // Advanced fields (don't overwrite while focused)
    if (document.activeElement !== $("advPort")) $("advPort").value = cfg.port;
    if (document.activeElement !== $("advSyncSec")) $("advSyncSec").value = cfg.syncSec;
    if (document.activeElement !== $("advDLNAName")) $("advDLNAName").value = cfg.dlnaName || "";
    if (document.activeElement !== $("advAPIKey")) $("advAPIKey").value = cfg.apiKey || "";
    $("uiStyleSelect").value = cfg.uiStyle || "/modern/";

    $("cliPreviewText").textContent = st.cliPreview || "";
    if (Array.isArray(st.logs) && st.logs.length) {
      $("logsPre").textContent = st.logs.join("\n");
    }

    renderEndpoints(st);

    // Embedded Workspace iframe management
    var targetFrameURL = st.serverUrl + (cfg.uiStyle || "/modern/");
    $("workspaceUrlPill").textContent = targetFrameURL;
    var overlay = $("stoppedOverlay");
    var frame = $("siloWorkspaceFrame");

    if (!st.running) {
      overlay.hidden = false;
      state.lastFrameOriginAndStyle = "";
    } else {
      overlay.hidden = true;
      var restartKey = String(st.pid) + "|" + targetFrameURL + "|" + cfg.baseDir + "|" + String(cfg.readOnly);
      if (forceFrameReload || state.lastFrameOriginAndStyle !== targetFrameURL || state.lastRestartKey !== restartKey) {
        state.lastFrameOriginAndStyle = targetFrameURL;
        state.lastRestartKey = restartKey;
        frame.src = targetFrameURL;
      }
    }
  }

  function refreshStatus() {
    return apiFetch("/api/desktop/status").then(function (st) {
      renderStatus(st, false);
    }).catch(function () {});
  }

  // Folder Picker Modal Logic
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
    applyConfig(draft, false);
  });

  $("reloadFrameBtn").addEventListener("click", function () {
    var frame = $("siloWorkspaceFrame");
    if (state.status && state.status.running) {
      frame.src = state.status.serverUrl + (state.status.config.uiStyle || "/modern/");
    }
  });

  $("openBrowserBtn").addEventListener("click", function () {
    if (!state.status) return;
    window.open(state.status.serverUrl + (state.status.config.uiStyle || "/modern/"), "_blank", "noopener");
  });

  $("revealFolderBtn").addEventListener("click", function () {
    apiFetch("/api/desktop/open-external", {
      method: "POST",
      body: JSON.stringify({ target: "folder" })
    }).catch(function (e) { showError(e.message); });
  });

  $("copyCliBtn").addEventListener("click", function () {
    copyText($("cliPreviewText").textContent, $("copyCliBtn"));
  });

  $("refreshStatusBtn").addEventListener("click", refreshStatus);

  $("toggleSidebarBtn").addEventListener("click", function () {
    $("appShell").classList.toggle("sidebar-collapsed");
  });

  $("quitAppBtn").addEventListener("click", function () {
    if (!window.confirm("Stop Silo server and quit Silo Desktop?")) return;
    apiFetch("/api/desktop/quit", { method: "POST" }).then(function () {
      document.body.innerHTML = '<div style="display:flex;height:100vh;align-items:center;justify-content:center;text-align:center;padding:24px;"><div><h2>Silo Desktop has stopped</h2><p style="color:var(--muted)">You can safely close this window.</p></div></div>';
      try { window.close(); } catch (e) {}
    });
  });

  // Initial load + gentle 5s background status poll
  refreshStatus();
  setInterval(refreshStatus, 5000);
})();
