// Silo Cloud — ThemeForest Commercial SaaS Frontend (Zero-dependency ES Module)

const state = {
  dirs: [],
  q: '',
  type: 'all',
  orderby: 'name',
  view: localStorage.getItem('silo_tf_view') || 'grid',
  theme: localStorage.getItem('silo_tf_theme') ||
    (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'),
  readonly: false,
  health: null,
  files: [],
  activeFile: null,
  uploadQueue: [],
  isUploading: false,
};

// DOM References
const $ = (id) => document.getElementById(id);
const els = {
  sidebar: $('sidebar'),
  sidebarBackdrop: $('sidebarBackdrop'),
  mobileMenuBtn: $('mobileMenuBtn'),
  closeSidebarBtn: $('closeSidebarBtn'),
  brandHome: $('brandHome'),
  uploadCtaWrap: $('uploadCtaWrap'),
  openUploadBtn: $('openUploadBtn'),
  typeNav: $('typeNav'),
  sidebarFolders: $('sidebarFolders'),
  healthBadge: $('healthBadge'),
  healthItems: $('healthItems'),
  viewSize: $('viewSize'),
  readonlyStatus: $('readonlyStatus'),
  healthCycle: $('healthCycle'),
  searchInput: $('searchInput'),
  sortSelect: $('sortSelect'),
  gridViewBtn: $('gridViewBtn'),
  tableViewBtn: $('tableViewBtn'),
  themeToggleBtn: $('themeToggleBtn'),
  breadcrumbs: $('breadcrumbs'),
  resultSummary: $('resultSummary'),
  refreshBtn: $('refreshBtn'),
  fileContainer: $('fileContainer'),
  dropOverlay: $('dropOverlay'),
  dropOverlayTarget: $('dropOverlayTarget'),
  previewModal: $('previewModal'),
  previewTypeBadge: $('previewTypeBadge'),
  previewTitle: $('previewTitle'),
  previewStage: $('previewStage'),
  previewMeta: $('previewMeta'),
  previewCopyBtn: $('previewCopyBtn'),
  previewDownloadBtn: $('previewDownloadBtn'),
  previewDeleteBtn: $('previewDeleteBtn'),
  uploadModal: $('uploadModal'),
  uploadTargetPill: $('uploadTargetPill'),
  uploadDropzone: $('uploadDropzone'),
  fileInput: $('fileInput'),
  uploadQueue: $('uploadQueue'),
  uploadProgressWrap: $('uploadProgressWrap'),
  uploadProgressLabel: $('uploadProgressLabel'),
  uploadProgressPct: $('uploadProgressPct'),
  uploadProgressBar: $('uploadProgressBar'),
  startUploadBtn: $('startUploadBtn'),
  toastContainer: $('toastContainer'),
};

// Utilities
function escapeHtml(str) {
  return String(str ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

function formatBytes(raw) {
  if (raw === null || raw === undefined || raw === '') return '—';
  const bytes = Number(raw);
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes === 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / Math.pow(1024, i);
  return `${val >= 100 || i === 0 ? Math.round(val) : val.toFixed(1)} ${units[i]}`;
}

function formatDate(raw) {
  if (!raw) return '—';
  const ms = typeof raw === 'number' || /^\d+$/.test(String(raw))
    ? (Number(raw) < 1e12 ? Number(raw) * 1000 : Number(raw))
    : raw;
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return String(raw);
  return new Intl.DateTimeFormat(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
  }).format(d);
}

function classifyFile(file) {
  if (file.IsDir) return 'folder';
  const ct = (file.ContentType || '').toLowerCase();
  if (ct.startsWith('image/')) return 'image';
  if (ct.startsWith('video/')) return 'video';
  if (ct.startsWith('audio/')) return 'audio';
  if (
    ct.startsWith('text/') ||
    ct.includes('pdf') ||
    ct.includes('json') ||
    ct.includes('xml') ||
    ct.includes('document') ||
    ct.includes('msword') ||
    ct.includes('spreadsheet')
  ) {
    return 'document';
  }
  return 'other';
}

function isTextPreviewable(file) {
  const ct = (file.ContentType || '').toLowerCase();
  return (
    ct.startsWith('text/') ||
    ct.includes('json') ||
    ct.includes('xml') ||
    ct.includes('javascript') ||
    ct.includes('yaml')
  );
}

function fileIconSvg(kind) {
  switch (kind) {
    case 'folder':
      return `<svg viewBox="0 0 24 24" fill="currentColor"><path d="M10 4H4c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2h-8l-2-2z"/></svg>`;
    case 'image':
      return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><polyline points="21 15 16 10 5 21"/></svg>`;
    case 'video':
      return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="23 7 16 12 23 17 23 7"/><rect x="1" y="5" width="15" height="14" rx="2"/></svg>`;
    case 'audio':
      return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></svg>`;
    case 'document':
      return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/></svg>`;
    default:
      return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z"/><polyline points="13 2 13 9 20 9"/></svg>`;
  }
}

function showToast(message, isError = false) {
  const toast = document.createElement('div');
  toast.className = `toast${isError ? ' toast-error' : ''}`;
  toast.textContent = message;
  els.toastContainer.appendChild(toast);
  setTimeout(() => {
    toast.remove();
  }, 3200);
}

// Theme & View
function applyTheme(theme) {
  state.theme = theme;
  document.documentElement.setAttribute('data-theme', theme);
  localStorage.setItem('silo_tf_theme', theme);
}

function applyView(view) {
  state.view = view;
  localStorage.setItem('silo_tf_view', view);
  els.gridViewBtn.classList.toggle('active', view === 'grid');
  els.tableViewBtn.classList.toggle('active', view === 'table');
  renderFiles();
}

// API Calls
async function fetchHealth() {
  try {
    const res = await fetch('/api/health');
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    state.health = data;
    state.readonly = Boolean(data.readonly);

    els.healthBadge.textContent = data.status === 'ok' ? 'Online' : data.status;
    els.healthBadge.className = `status-pill ${data.status === 'ok' ? 'status-ok' : 'status-error'}`;
    els.healthItems.textContent = Number(data.items ?? 0).toLocaleString();
    els.healthCycle.textContent = `Cycle #${data.lastCycle ?? 0}`;
    els.readonlyStatus.textContent = state.readonly ? 'Read-Only' : 'Read & Write';
    els.uploadCtaWrap.hidden = state.readonly;
    els.previewDeleteBtn.hidden = state.readonly;
  } catch {
    els.healthBadge.textContent = 'Offline';
    els.healthBadge.className = 'status-pill status-error';
  }
}

async function fetchFiles() {
  const params = new URLSearchParams();
  params.set('orderby', state.orderby);
  if (state.q.trim()) params.set('q', state.q.trim());
  if (state.type !== 'all') params.set('type', state.type);
  for (const seg of state.dirs) {
    params.append('dirs', seg);
  }

  try {
    const res = await fetch(`/api/files?${params.toString()}`);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    state.files = Array.isArray(data) ? data : [];
    renderBreadcrumbs();
    renderFiles();
    updateSidebarSummary();
  } catch (err) {
    els.fileContainer.innerHTML = `
      <div class="state-card">
        <h3>Unable to load files</h3>
        <p>${escapeHtml(err.message)}</p>
        <button class="btn btn-secondary" id="retryBtn">Try Again</button>
      </div>`;
    $('retryBtn')?.addEventListener('click', fetchFiles);
  }
}

// Sidebar Counts & Folder List
function updateSidebarSummary() {
  const counts = { all: 0, image: 0, video: 0, audio: 0, document: 0 };
  let totalBytes = 0;
  const folders = [];

  for (const f of state.files) {
    counts.all += 1;
    if (f.IsDir) {
      folders.push(f);
    } else {
      totalBytes += Number(f.SizeBytes) || 0;
      const kind = classifyFile(f);
      if (kind in counts) counts[kind] += 1;
    }
  }

  // Only overwrite all-type counts when viewing "all" so other badges don't zero out
  if (state.type === 'all') {
    for (const [key, val] of Object.entries(counts)) {
      const badge = els.typeNav.querySelector(`[data-count="${key}"]`);
      if (badge) badge.textContent = val;
    }
  } else {
    const activeBadge = els.typeNav.querySelector(`[data-count="${state.type}"]`);
    if (activeBadge) activeBadge.textContent = state.files.length;
  }

  els.viewSize.textContent = formatBytes(totalBytes);
  els.resultSummary.textContent = `${state.files.length} ${state.files.length === 1 ? 'item' : 'items'}`;

  if (folders.length === 0) {
    els.sidebarFolders.innerHTML = `<li class="folder-empty">No subfolders here</li>`;
  } else {
    els.sidebarFolders.innerHTML = folders
      .slice(0, 12)
      .map(
        (folder) => `
        <li>
          <button class="nav-item" data-folder-nav="${escapeHtml(folder.Name)}">
            <span class="nav-icon icon-folder">${fileIconSvg('folder')}</span>
            <span class="nav-label">${escapeHtml(folder.Name)}</span>
          </button>
        </li>`
      )
      .join('');
  }
}

// Breadcrumbs
function renderBreadcrumbs() {
  const items = [
    `<button class="crumb-btn${state.dirs.length === 0 ? ' current' : ''}" data-crumb="-1">Home</button>`,
  ];
  state.dirs.forEach((seg, idx) => {
    const isLast = idx === state.dirs.length - 1;
    items.push(`<span class="crumb-sep">/</span>`);
    items.push(
      `<button class="crumb-btn${isLast ? ' current' : ''}" data-crumb="${idx}">${escapeHtml(seg)}</button>`
    );
  });
  els.breadcrumbs.innerHTML = items.join('');
}

// Render Files (Grid / Table)
function renderFiles() {
  if (state.files.length === 0) {
    const isFiltered = state.q.trim() !== '' || state.type !== 'all';
    els.fileContainer.innerHTML = `
      <div class="state-card">
        <div class="state-icon">${fileIconSvg('folder')}</div>
        <h3>${isFiltered ? 'No matching files' : 'This folder is empty'}</h3>
        <p>${
          isFiltered
            ? 'Try adjusting your search query or media filter.'
            : state.readonly
              ? 'There are no files in this directory.'
              : 'Drag and drop files here or click Upload to get started.'
        }</p>
        ${
          isFiltered
            ? `<button class="btn btn-secondary" id="clearFiltersBtn">Clear Filters</button>`
            : !state.readonly
              ? `<button class="btn btn-primary" id="emptyUploadBtn">Upload Files</button>`
              : ''
        }
      </div>`;
    $('clearFiltersBtn')?.addEventListener('click', () => {
      state.q = '';
      state.type = 'all';
      els.searchInput.value = '';
      updateActiveTypeNav();
      fetchFiles();
    });
    $('emptyUploadBtn')?.addEventListener('click', openUploadModal);
    return;
  }

  if (state.view === 'table') {
    renderTableView();
  } else {
    renderGridView();
  }
}

function renderGridView() {
  const cards = state.files.map((file, idx) => {
    const kind = classifyFile(file);
    const isImg = kind === 'image' && file.ContentURL;
    const thumb = isImg
      ? `<img src="${escapeHtml(file.ContentURL)}" alt="${escapeHtml(file.Name)}" loading="lazy" />`
      : `<div class="card-icon-wrap type-${kind}">${fileIconSvg(kind)}</div>`;

    return `
      <article class="file-card" data-idx="${idx}" tabindex="0">
        <div class="card-thumb">
          ${thumb}
          <span class="card-badge type-${kind}">${kind}</span>
        </div>
        <div class="card-body">
          <div class="card-name" title="${escapeHtml(file.Name)}">${escapeHtml(file.Name)}</div>
          <div class="card-meta">
            <span>${file.IsDir ? 'Folder' : formatBytes(file.SizeBytes)}</span>
            <span>${formatDate(file.ModDate)}</span>
          </div>
        </div>
      </article>`;
  });

  els.fileContainer.innerHTML = `<div class="file-grid">${cards.join('')}</div>`;
}

function renderTableView() {
  const rows = state.files.map((file, idx) => {
    const kind = classifyFile(file);
    const isImg = kind === 'image' && file.ContentURL;
    const thumb = isImg
      ? `<div class="table-thumb"><img src="${escapeHtml(file.ContentURL)}" alt="" loading="lazy" /></div>`
      : `<div class="table-thumb type-${kind}">${fileIconSvg(kind)}</div>`;

    return `
      <tr data-idx="${idx}" tabindex="0">
        <td>
          <div class="table-name-cell">
            ${thumb}
            <span class="table-filename" title="${escapeHtml(file.Name)}">${escapeHtml(file.Name)}</span>
          </div>
        </td>
        <td><span class="type-pill type-${kind}">${kind}</span></td>
        <td class="table-num">${file.IsDir ? '—' : formatBytes(file.SizeBytes)}</td>
        <td class="table-num">${formatDate(file.ModDate)}</td>
        <td>
          <div class="table-actions">
            ${
              !file.IsDir && file.ContentURL
                ? `<a class="icon-btn icon-btn-sm" href="${escapeHtml(file.ContentURL)}" download title="Download" data-stop-row>
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>
                   </a>`
                : ''
            }
          </div>
        </td>
      </tr>`;
  });

  els.fileContainer.innerHTML = `
    <div class="file-table-wrap">
      <table class="file-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Size</th>
            <th>Modified</th>
            <th style="text-align:right">Actions</th>
          </tr>
        </thead>
        <tbody>${rows.join('')}</tbody>
      </table>
    </div>`;
}

// Item Activation (Folder Drill or Preview)
function handleItemOpen(file) {
  if (!file) return;
  if (file.IsDir) {
    state.dirs = [...state.dirs, file.Name];
    state.q = '';
    els.searchInput.value = '';
    fetchFiles();
  } else {
    openPreviewModal(file);
  }
}

// Preview Modal
async function openPreviewModal(file) {
  state.activeFile = file;
  const kind = classifyFile(file);

  els.previewTitle.textContent = file.Name;
  els.previewTypeBadge.textContent = kind;
  els.previewTypeBadge.className = `type-pill type-${kind}`;

  const absUrl = new URL(file.ContentURL || file.ViewURL || '', window.location.origin).href;
  els.previewDownloadBtn.href = file.ContentURL || '#';
  els.previewDownloadBtn.setAttribute('download', file.Name);
  els.previewDeleteBtn.hidden = state.readonly || !file.ContentURL;

  const pathLabel = state.dirs.length ? `/${state.dirs.join('/')}/${file.Name}` : `/${file.Name}`;
  els.previewMeta.innerHTML = `
    <div><dt>Size</dt><dd>${formatBytes(file.SizeBytes)}</dd></div>
    <div><dt>Modified</dt><dd>${formatDate(file.ModDate)}</dd></div>
    <div><dt>Content Type</dt><dd>${escapeHtml(file.ContentType || 'Unknown')}</dd></div>
    <div><dt>Path</dt><dd>${escapeHtml(pathLabel)}</dd></div>`;

  els.previewStage.innerHTML = '';

  if (kind === 'image' && file.ContentURL) {
    els.previewStage.innerHTML = `<img src="${escapeHtml(file.ContentURL)}" alt="${escapeHtml(file.Name)}" />`;
  } else if (kind === 'video' && (file.ContentURL || file.VideoURL)) {
    const src = file.ContentURL || file.VideoURL;
    const track = file.SubtitleURL
      ? `<track kind="subtitles" label="Subtitles" src="${escapeHtml(file.SubtitleURL)}" default />`
      : '';
    els.previewStage.innerHTML = `<video controls autoplay playsinline src="${escapeHtml(src)}">${track}</video>`;
  } else if (kind === 'audio' && file.ContentURL) {
    els.previewStage.innerHTML = `<audio controls autoplay src="${escapeHtml(file.ContentURL)}"></audio>`;
  } else if (isTextPreviewable(file) && file.ContentURL) {
    els.previewStage.innerHTML = `<pre class="preview-text">Loading preview…</pre>`;
    try {
      const res = await fetch(file.ContentURL);
      const text = await res.text();
      els.previewStage.innerHTML = `<pre class="preview-text">${escapeHtml(text.slice(0, 60000))}</pre>`;
    } catch {
      els.previewStage.innerHTML = `<div class="preview-fallback">Unable to load text preview.</div>`;
    }
  } else {
    els.previewStage.innerHTML = `
      <div class="preview-fallback">
        <div class="card-icon-wrap type-${kind}" style="margin: 0 auto 0.75rem;">${fileIconSvg(kind)}</div>
        <p>No inline preview available for this file type.</p>
      </div>`;
  }

  els.previewCopyBtn.onclick = async () => {
    try {
      await navigator.clipboard.writeText(absUrl);
      showToast('Link copied to clipboard');
    } catch {
      showToast('Could not copy link', true);
    }
  };

  els.previewModal.showModal();
}

async function deleteActiveFile() {
  const file = state.activeFile;
  if (!file || !file.ContentURL || state.readonly) return;
  if (!window.confirm(`Delete "${file.Name}"? This cannot be undone.`)) return;

  try {
    const headers = {};
    const apiKey = localStorage.getItem('silo-apikey') || localStorage.getItem('silo_api_key');
    if (apiKey) headers['X-API-Key'] = apiKey;
    const res = await fetch(file.ContentURL, { method: 'DELETE', headers });
    if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`);
    els.previewModal.close();
    showToast(`Deleted "${file.Name}" (reflected in index on next sync cycle)`);
    await Promise.all([fetchFiles(), fetchHealth()]);
  } catch (err) {
    showToast(`Delete failed: ${err.message}`, true);
  }
}

// Upload Modal & Multi-File Upload
function openUploadModal() {
  if (state.readonly) return;
  els.uploadTargetPill.textContent = state.dirs.length ? `/${state.dirs.join('/')}` : 'Root';
  els.uploadProgressWrap.hidden = true;
  els.uploadProgressBar.style.width = '0%';
  els.uploadProgressPct.textContent = '0%';
  renderUploadQueue();
  els.uploadModal.showModal();
}

function addFilesToQueue(fileList) {
  const incoming = Array.from(fileList || []);
  if (!incoming.length) return;
  state.uploadQueue.push(...incoming);
  renderUploadQueue();
}

function renderUploadQueue() {
  els.startUploadBtn.disabled = state.uploadQueue.length === 0 || state.isUploading;
  if (state.uploadQueue.length === 0) {
    els.uploadQueue.innerHTML = '';
    return;
  }
  els.uploadQueue.innerHTML = state.uploadQueue
    .map(
      (f, idx) => `
      <li class="queue-item">
        <span class="queue-name" title="${escapeHtml(f.name)}">${escapeHtml(f.name)}</span>
        <span class="queue-size">${formatBytes(f.size)}</span>
        <button class="queue-remove" data-remove-queue="${idx}" aria-label="Remove">✕</button>
      </li>`
    )
    .join('');
}

function uploadSingleFile(file, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/upload/');
    const apiKey = localStorage.getItem('silo-apikey') || localStorage.getItem('silo_api_key');
    if (apiKey) xhr.setRequestHeader('X-API-Key', apiKey);

    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded / e.total);
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve();
      else reject(new Error(`HTTP ${xhr.status}`));
    };
    xhr.onerror = () => reject(new Error('Network error'));

    const fd = new FormData();
    fd.append('uploadfile', file);
    for (const seg of state.dirs) {
      fd.append('dirs[]', seg);
    }
    xhr.send(fd);
  });
}

async function runUploadQueue() {
  if (state.isUploading || state.uploadQueue.length === 0 || state.readonly) return;
  state.isUploading = true;
  els.startUploadBtn.disabled = true;
  els.uploadProgressWrap.hidden = false;

  const total = state.uploadQueue.length;
  let completed = 0;

  try {
    for (const file of state.uploadQueue) {
      els.uploadProgressLabel.textContent = `Uploading ${completed + 1} of ${total}: ${file.name}`;
      await uploadSingleFile(file, (ratio) => {
        const pct = Math.round(((completed + ratio) / total) * 100);
        els.uploadProgressBar.style.width = `${pct}%`;
        els.uploadProgressPct.textContent = `${pct}%`;
      });
      completed += 1;
    }
    state.uploadQueue = [];
    els.uploadModal.close();
    showToast(`Uploaded ${total} ${total === 1 ? 'file' : 'files'} (appears after next background sync cycle)`);
    await Promise.all([fetchFiles(), fetchHealth()]);
  } catch (err) {
    showToast(`Upload failed: ${err.message}`, true);
  } finally {
    state.isUploading = false;
    renderUploadQueue();
  }
}

// Mobile Drawer
function setSidebarOpen(open) {
  els.sidebar.classList.toggle('open', open);
  els.sidebarBackdrop.classList.toggle('open', open);
}

function updateActiveTypeNav() {
  els.typeNav.querySelectorAll('.nav-item').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.type === state.type);
  });
}

// Event Listeners
function bindEvents() {
  // Theme & View
  els.themeToggleBtn.addEventListener('click', () => {
    applyTheme(state.theme === 'dark' ? 'light' : 'dark');
  });
  els.gridViewBtn.addEventListener('click', () => applyView('grid'));
  els.tableViewBtn.addEventListener('click', () => applyView('table'));

  // Mobile Drawer
  els.mobileMenuBtn.addEventListener('click', () => setSidebarOpen(true));
  els.closeSidebarBtn.addEventListener('click', () => setSidebarOpen(false));
  els.sidebarBackdrop.addEventListener('click', () => setSidebarOpen(false));

  // Brand Home
  els.brandHome.addEventListener('click', (e) => {
    e.preventDefault();
    state.dirs = [];
    state.type = 'all';
    state.q = '';
    els.searchInput.value = '';
    updateActiveTypeNav();
    fetchFiles();
  });

  // Media Type Filter
  els.typeNav.addEventListener('click', (e) => {
    const btn = e.target.closest('.nav-item[data-type]');
    if (!btn) return;
    state.type = btn.dataset.type;
    updateActiveTypeNav();
    setSidebarOpen(false);
    fetchFiles();
  });

  // Sidebar Folder Jump
  els.sidebarFolders.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-folder-nav]');
    if (!btn) return;
    state.dirs = [...state.dirs, btn.dataset.folderNav];
    setSidebarOpen(false);
    fetchFiles();
  });

  // Breadcrumbs
  els.breadcrumbs.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-crumb]');
    if (!btn || btn.classList.contains('current')) return;
    const idx = Number(btn.dataset.crumb);
    state.dirs = idx < 0 ? [] : state.dirs.slice(0, idx + 1);
    fetchFiles();
  });

  // Search (debounced)
  let searchTimer;
  els.searchInput.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      state.q = els.searchInput.value;
      fetchFiles();
    }, 180);
  });

  // Sort & Refresh
  els.sortSelect.addEventListener('change', () => {
    state.orderby = els.sortSelect.value;
    fetchFiles();
  });
  els.refreshBtn.addEventListener('click', () => {
    fetchHealth();
    fetchFiles();
  });

  // File Click / Keyboard Open
  els.fileContainer.addEventListener('click', (e) => {
    if (e.target.closest('[data-stop-row]')) return;
    const item = e.target.closest('[data-idx]');
    if (!item) return;
    handleItemOpen(state.files[Number(item.dataset.idx)]);
  });
  els.fileContainer.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter') return;
    const item = e.target.closest('[data-idx]');
    if (!item) return;
    handleItemOpen(state.files[Number(item.dataset.idx)]);
  });

  // Modals close buttons & backdrop click
  document.querySelectorAll('[data-close-modal]').forEach((btn) => {
    btn.addEventListener('click', () => btn.closest('dialog')?.close());
  });
  [els.previewModal, els.uploadModal].forEach((dlg) => {
    dlg.addEventListener('click', (e) => {
      if (e.target === dlg) dlg.close();
    });
  });
  els.previewModal.addEventListener('close', () => {
    els.previewStage.innerHTML = ''; // stop any playing video/audio
  });
  els.previewDeleteBtn.addEventListener('click', deleteActiveFile);

  // Upload UI
  els.openUploadBtn.addEventListener('click', openUploadModal);
  els.uploadDropzone.addEventListener('click', () => els.fileInput.click());
  els.uploadDropzone.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      els.fileInput.click();
    }
  });
  els.fileInput.addEventListener('change', () => {
    addFilesToQueue(els.fileInput.files);
    els.fileInput.value = '';
  });
  els.uploadDropzone.addEventListener('dragover', (e) => {
    e.preventDefault();
    els.uploadDropzone.classList.add('dragover');
  });
  els.uploadDropzone.addEventListener('dragleave', () => {
    els.uploadDropzone.classList.remove('dragover');
  });
  els.uploadDropzone.addEventListener('drop', (e) => {
    e.preventDefault();
    els.uploadDropzone.classList.remove('dragover');
    addFilesToQueue(e.dataTransfer.files);
  });
  els.uploadQueue.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-remove-queue]');
    if (!btn) return;
    state.uploadQueue.splice(Number(btn.dataset.removeQueue), 1);
    renderUploadQueue();
  });
  els.startUploadBtn.addEventListener('click', runUploadQueue);

  // Full-Window Drag & Drop
  let dragDepth = 0;
  window.addEventListener('dragenter', (e) => {
    if (state.readonly || !e.dataTransfer?.types?.includes('Files')) return;
    if (els.uploadModal.open) return;
    dragDepth += 1;
    els.dropOverlayTarget.textContent = state.dirs.length
      ? `Files will be uploaded to /${state.dirs.join('/')}`
      : 'Files will be uploaded to Root';
    els.dropOverlay.hidden = false;
  });
  window.addEventListener('dragover', (e) => {
    if (!els.dropOverlay.hidden) e.preventDefault();
  });
  window.addEventListener('dragleave', () => {
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) els.dropOverlay.hidden = true;
  });
  window.addEventListener('drop', (e) => {
    if (els.dropOverlay.hidden) return;
    e.preventDefault();
    dragDepth = 0;
    els.dropOverlay.hidden = true;
    if (e.dataTransfer?.files?.length) {
      addFilesToQueue(e.dataTransfer.files);
      openUploadModal();
    }
  });

  // Global Keyboard Shortcuts
  window.addEventListener('keydown', (e) => {
    if (e.key === '/' && document.activeElement?.tagName !== 'INPUT') {
      e.preventDefault();
      els.searchInput.focus();
    }
  });
}

// Init
async function init() {
  applyTheme(state.theme);
  els.gridViewBtn.classList.toggle('active', state.view === 'grid');
  els.tableViewBtn.classList.toggle('active', state.view === 'table');
  bindEvents();
  await Promise.all([fetchHealth(), fetchFiles()]);
}

init();
