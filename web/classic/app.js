const state = {
  dir: [],
  type: "all",
  q: "",
  sort: "name",
  view: localStorage.getItem("silo-view") || "grid",
  theme: localStorage.getItem("silo-theme") || "dark",
  readonly: true,
  items: [],
  current: null,
};

const el = {
  status: document.getElementById("status-badge"),
  search: document.getElementById("search"),
  sort: document.getElementById("sort"),
  viewToggle: document.getElementById("view-toggle"),
  themeToggle: document.getElementById("theme-toggle"),
  breadcrumbs: document.getElementById("breadcrumbs"),
  filters: document.querySelectorAll(".pill"),
  uploadZone: document.getElementById("upload-zone"),
  uploadBtn: document.getElementById("upload-btn"),
  uploadTarget: document.getElementById("upload-target"),
  fileInput: document.getElementById("file-input"),
  uploadProgress: document.getElementById("upload-progress"),
  uploadBar: document.getElementById("upload-bar"),
  fileList: document.getElementById("file-list"),
  emptyState: document.getElementById("empty-state"),
  dialog: document.getElementById("preview-dialog"),
  previewTitle: document.getElementById("preview-title"),
  previewBody: document.getElementById("preview-body"),
  previewMeta: document.getElementById("preview-meta"),
  previewDownload: document.getElementById("preview-download"),
  previewDelete: document.getElementById("preview-delete"),
  previewClose: document.getElementById("preview-close"),
};

function applyTheme() {
  document.documentElement.dataset.theme = state.theme;
  localStorage.setItem("silo-theme", state.theme);
}

function applyView() {
  el.fileList.className = state.view;
  el.viewToggle.textContent = state.view === "grid" ? "List" : "Grid";
  localStorage.setItem("silo-view", state.view);
}

function formatBytes(bytesStr) {
  const bytes = Number(bytesStr) || 0;
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(1)} ${units[i]}`;
}

function iconFor(item) {
  if (item.IsDir) return "📁";
  const ct = (item.ContentType || "").toLowerCase();
  if (ct.startsWith("image/")) return "🖼️";
  if (ct.startsWith("video/")) return "🎬";
  if (ct.startsWith("audio/")) return "🎵";
  if (ct.includes("pdf")) return "📄";
  if (ct.startsWith("text/")) return "📝";
  return "📦";
}

function renderBreadcrumbs() {
  el.breadcrumbs.innerHTML = "";
  const rootBtn = document.createElement("button");
  rootBtn.textContent = "Home";
  rootBtn.onclick = () => { state.dir = []; loadFiles(); };
  el.breadcrumbs.appendChild(rootBtn);

  state.dir.forEach((seg, idx) => {
    const sep = document.createElement("span");
    sep.textContent = "/";
    el.breadcrumbs.appendChild(sep);

    const btn = document.createElement("button");
    btn.textContent = seg;
    btn.onclick = () => { state.dir = state.dir.slice(0, idx + 1); loadFiles(); };
    el.breadcrumbs.appendChild(btn);
  });

  el.uploadTarget.textContent = "/" + state.dir.join("/");
}

function isDirectChild(item) {
  const dirs = item.Directories || [];
  if (dirs.length !== state.dir.length) return false;
  return state.dir.every((d, i) => dirs[i] === d);
}

let visibleItems = [];

function renderFiles() {
  renderBreadcrumbs();
  el.fileList.innerHTML = "";

  visibleItems = state.q || state.type !== "all"
    ? state.items
    : state.items.filter(isDirectChild);

  el.emptyState.hidden = visibleItems.length > 0;

  const frag = document.createDocumentFragment();
  visibleItems.forEach((item, idx) => {
    const card = document.createElement("div");
    card.className = "card";
    card.dataset.idx = String(idx);

    const thumb = document.createElement("div");
    thumb.className = "thumb";
    if (!item.IsDir && (item.ContentType || "").startsWith("image/")) {
      const img = document.createElement("img");
      img.src = item.ContentURL;
      img.alt = item.Name;
      img.loading = "lazy";
      thumb.appendChild(img);
    } else {
      thumb.textContent = iconFor(item);
    }

    const info = document.createElement("div");
    info.className = "card-info";

    const name = document.createElement("div");
    name.className = "card-name";
    name.textContent = item.Name;
    name.title = item.Name;

    const meta = document.createElement("div");
    meta.className = "card-meta";
    meta.textContent = item.IsDir ? "Folder" : formatBytes(item.SizeBytes);

    info.append(name, meta);
    card.append(thumb, info);
    frag.appendChild(card);
  });
  el.fileList.appendChild(frag);
}

el.fileList.addEventListener("click", (e) => {
  const card = e.target.closest(".card");
  if (!card) return;
  const item = visibleItems[Number(card.dataset.idx)];
  if (!item) return;
  if (item.IsDir) {
    state.dir = [...(item.Directories || []), item.Name];
    loadFiles();
  } else {
    openPreview(item);
  }
});

async function openPreview(item) {
  state.current = item;
  el.previewTitle.textContent = item.Name;
  el.previewDownload.href = item.ContentURL;
  el.previewDelete.hidden = state.readonly;
  el.previewBody.innerHTML = "";

  const ct = (item.ContentType || "").toLowerCase();
  if (ct.startsWith("image/")) {
    const img = document.createElement("img");
    img.src = item.ContentURL;
    img.alt = item.Name;
    el.previewBody.appendChild(img);
  } else if (ct.startsWith("video/")) {
    const video = document.createElement("video");
    video.src = item.ContentURL;
    video.controls = true;
    video.autoplay = true;
    el.previewBody.appendChild(video);
  } else if (ct.startsWith("audio/")) {
    const audio = document.createElement("audio");
    audio.src = item.ContentURL;
    audio.controls = true;
    el.previewBody.appendChild(audio);
  } else if (ct.startsWith("text/") || ct.includes("json")) {
    const pre = document.createElement("pre");
    pre.textContent = "Loading…";
    el.previewBody.appendChild(pre);
    try {
      const res = await fetch(item.ContentURL);
      pre.textContent = (await res.text()).slice(0, 50000);
    } catch {
      pre.textContent = "Unable to load text preview.";
    }
  } else {
    el.previewBody.textContent = `Preview not available (${item.ContentType || "unknown type"}). Use Download above.`;
  }

  const mod = item.ModDate ? new Date(item.ModDate * 1000).toLocaleString() : "";
  el.previewMeta.textContent = `${formatBytes(item.SizeBytes)} • ${item.ContentType || "unknown"} • ${mod}`;
  el.dialog.showModal();
}

async function loadHealth() {
  try {
    const res = await fetch("/api/health");
    const data = await res.json();
    state.readonly = Boolean(data.readonly);
    el.uploadZone.hidden = state.readonly;
    el.status.textContent = `${data.items} items${state.readonly ? " · read-only" : ""}`;
  } catch {
    el.status.textContent = "offline";
  }
}

async function loadFiles() {
  const params = new URLSearchParams();
  if (state.sort) params.set("orderby", state.sort);
  if (state.q) params.set("q", state.q);
  if (state.type !== "all") params.set("type", state.type);
  state.dir.forEach((d) => params.append("dirs", d));

  try {
    const res = await fetch(`/api/files?${params.toString()}`);
    state.items = (await res.json()) || [];
    renderFiles();
  } catch {
    el.emptyState.hidden = false;
    el.emptyState.textContent = "Failed to load files.";
  }
}

async function uploadFiles(files) {
  if (!files.length || state.readonly) return;
  el.uploadProgress.hidden = false;
  let done = 0;
  for (const file of files) {
    const fd = new FormData();
    fd.append("uploadfile", file);
    state.dir.forEach((d) => fd.append("dirs[]", d));
    const headers = {};
    const apiKey = localStorage.getItem("silo-apikey") || localStorage.getItem("silo_api_key");
    if (apiKey) headers["X-API-Key"] = apiKey;
    await fetch("/upload/", { method: "POST", headers, body: fd });
    done++;
    el.uploadBar.style.width = `${Math.round((done / files.length) * 100)}%`;
  }
  setTimeout(() => {
    el.uploadProgress.hidden = true;
    el.uploadBar.style.width = "0%";
  }, 400);
  await Promise.all([loadHealth(), loadFiles()]);
}

el.search.addEventListener("input", (e) => {
  state.q = e.target.value.trim();
  loadFiles();
});

el.sort.addEventListener("change", (e) => {
  state.sort = e.target.value;
  loadFiles();
});

el.viewToggle.addEventListener("click", () => {
  state.view = state.view === "grid" ? "list" : "grid";
  applyView();
});

el.themeToggle.addEventListener("click", () => {
  state.theme = state.theme === "dark" ? "light" : "dark";
  applyTheme();
});

el.filters.forEach((btn) => {
  btn.addEventListener("click", () => {
    el.filters.forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    state.type = btn.dataset.type;
    loadFiles();
  });
});

el.uploadBtn.addEventListener("click", () => el.fileInput.click());
el.fileInput.addEventListener("change", (e) => uploadFiles(e.target.files));

el.uploadZone.addEventListener("dragover", (e) => {
  e.preventDefault();
  el.uploadZone.classList.add("dragover");
});
el.uploadZone.addEventListener("dragleave", () => el.uploadZone.classList.remove("dragover"));
el.uploadZone.addEventListener("drop", (e) => {
  e.preventDefault();
  el.uploadZone.classList.remove("dragover");
  uploadFiles(e.dataTransfer.files);
});

el.previewClose.addEventListener("click", () => {
  el.previewBody.innerHTML = "";
  el.dialog.close();
});

el.previewDelete.addEventListener("click", async () => {
  if (!state.current) return;
  if (!confirm(`Delete "${state.current.Name}"?`)) return;
  const headers = {};
  const apiKey = localStorage.getItem("silo-apikey") || localStorage.getItem("silo_api_key");
  if (apiKey) headers["X-API-Key"] = apiKey;
  const res = await fetch(state.current.ContentURL, { method: "DELETE", headers });
  if (res.ok) {
    el.previewBody.innerHTML = "";
    el.dialog.close();
    await Promise.all([loadHealth(), loadFiles()]);
  }
});

applyTheme();
applyView();
loadHealth();
loadFiles();
