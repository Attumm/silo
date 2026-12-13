// SILO // CODROPS EXPERIMENTAL FRONTEND
// Pure ES module, zero external dependencies.

const state = {
  dirs: [],
  q: '',
  type: 'all',
  orderby: 'name',
  view: 'index', // 'index' | 'gallery'
  readonly: true,
  items: [],
  activeIndex: -1,
};

// DOM References
const el = {
  brandHome: document.getElementById('brand-home'),
  healthStatus: document.getElementById('health-status'),
  healthItems: document.getElementById('health-items'),
  healthMode: document.getElementById('health-mode'),
  openUploadBtn: document.getElementById('open-upload-btn'),
  breadcrumbs: document.getElementById('breadcrumbs'),
  heroTitle: document.getElementById('hero-title'),
  resultCount: document.getElementById('result-count'),
  searchInput: document.getElementById('search-input'),
  sortSelect: document.getElementById('sort-select'),
  pills: document.querySelectorAll('.pill'),
  viewBtns: document.querySelectorAll('.view-btn'),
  stateBanner: document.getElementById('state-banner'),
  indexList: document.getElementById('index-list'),
  galleryGrid: document.getElementById('gallery-grid'),
  hoverReveal: document.getElementById('hover-reveal'),
  hoverRevealImg: document.getElementById('hover-reveal-img'),
  hoverRevealMeta: document.getElementById('hover-reveal-meta'),
  uploadDrawer: document.getElementById('upload-drawer'),
  drawerBackdrop: document.getElementById('drawer-backdrop'),
  closeUploadBtn: document.getElementById('close-upload-btn'),
  uploadTargetPath: document.getElementById('upload-target-path'),
  dropzone: document.getElementById('dropzone'),
  fileInput: document.getElementById('file-input'),
  uploadQueue: document.getElementById('upload-queue'),
  theaterModal: document.getElementById('theater-modal'),
  theaterType: document.getElementById('theater-type'),
  theaterTitle: document.getElementById('theater-title'),
  theaterDownload: document.getElementById('theater-download'),
  theaterDelete: document.getElementById('theater-delete'),
  theaterClose: document.getElementById('theater-close'),
  theaterStage: document.getElementById('theater-stage'),
  theaterMeta: document.getElementById('theater-meta'),
  theaterPrev: document.getElementById('theater-prev'),
  theaterNext: document.getElementById('theater-next'),
  toastStack: document.getElementById('toast-stack'),
};

// Utilities
function formatBytes(raw) {
  if (raw === null || raw === undefined || raw === '') return '—';
  const bytes = Number(raw);
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes === 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / 1024 ** i;
  return `${val >= 10 || i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
}

function formatDate(raw) {
  if (!raw) return '—';
  const ms = typeof raw === 'number' || /^\d+$/.test(String(raw))
    ? (Number(raw) < 1e12 ? Number(raw) * 1000 : Number(raw))
    : raw;
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return String(raw);
  return d.toISOString().slice(0, 10);
}

function mediaKind(item) {
  if (item.IsDir) return 'dir';
  const ct = (item.ContentType || '').toLowerCase();
  const name = (item.Name || '').toLowerCase();
  if (ct.startsWith('image/') || /\.(png|jpe?g|gif|webp|avif|svg|bmp)$/.test(name)) return 'image';
  if (ct.startsWith('video/') || /\.(mp4|webm|mov|mkv|ogg)$/.test(name)) return 'video';
  if (ct.startsWith('audio/') || /\.(mp3|wav|flac|aac|m4a|opus)$/.test(name)) return 'audio';
  if (
    ct.startsWith('text/') ||
    ct.includes('json') ||
    ct.includes('xml') ||
    ct.includes('javascript') ||
    /\.(txt|md|json|yaml|yml|toml|csv|log|js|ts|go|py|html|css|sh)$/.test(name)
  ) {
    return 'text';
  }
  return 'file';
}

function toast(message, isError = false) {
  const node = document.createElement('div');
  node.className = `toast${isError ? ' toast--error' : ''}`;
  node.textContent = message;
  el.toastStack.appendChild(node);
  setTimeout(() => {
    node.remove();
  }, 3400);
}

// API Layer
async function fetchHealth() {
  try {
    const res = await fetch('/api/health');
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    state.readonly = Boolean(data.readonly);
    el.healthStatus.textContent = (data.status || 'OK').toUpperCase();
    el.healthItems.textContent = String(data.items ?? 0);
    el.healthMode.innerHTML = `MODE: <strong>${state.readonly ? 'READ-ONLY' : 'READ/WRITE'}</strong>`;
    el.openUploadBtn.hidden = state.readonly;
    el.theaterDelete.hidden = state.readonly;
  } catch (err) {
    el.healthStatus.textContent = 'OFFLINE';
    toast(`Health check failed: ${err.message}`, true);
  }
}

let filesAbortCtrl = null;

async function fetchFiles() {
  if (filesAbortCtrl) filesAbortCtrl.abort();
  filesAbortCtrl = new AbortController();

  const params = new URLSearchParams();
  params.set('orderby', state.orderby);
  if (state.q.trim()) params.set('q', state.q.trim());
  if (state.type !== 'all') params.set('type', state.type);
  for (const seg of state.dirs) {
    params.append('dirs', seg);
  }

  el.stateBanner.hidden = false;
  el.stateBanner.textContent = 'LOADING ARCHIVE...';

  try {
    const res = await fetch(`/api/files?${params.toString()}`, { signal: filesAbortCtrl.signal });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    state.items = Array.isArray(data) ? data : [];
    render();
  } catch (err) {
    if (err.name === 'AbortError') return;
    state.items = [];
    render();
    el.stateBanner.hidden = false;
    el.stateBanner.textContent = `ERROR: ${err.message}`;
  }
}

// Rendering
function renderBreadcrumbs() {
  el.breadcrumbs.innerHTML = '';

  const rootBtn = document.createElement('button');
  rootBtn.type = 'button';
  rootBtn.className = `crumb${state.dirs.length === 0 ? ' is-current' : ''}`;
  rootBtn.textContent = 'ROOT';
  rootBtn.addEventListener('click', () => navigateTo([]));
  el.breadcrumbs.appendChild(rootBtn);

  state.dirs.forEach((seg, idx) => {
    const sep = document.createElement('span');
    sep.className = 'crumb-sep';
    sep.textContent = '/';
    el.breadcrumbs.appendChild(sep);

    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = `crumb${idx === state.dirs.length - 1 ? ' is-current' : ''}`;
    btn.textContent = seg;
    btn.addEventListener('click', () => navigateTo(state.dirs.slice(0, idx + 1)));
    el.breadcrumbs.appendChild(btn);
  });

  const currentFolder = state.dirs.length ? state.dirs[state.dirs.length - 1] : 'ROOT ARCHIVE';
  el.heroTitle.textContent = currentFolder;
  el.uploadTargetPath.textContent = state.dirs.length ? `/${state.dirs.join('/')}` : '/';
}

function render() {
  renderBreadcrumbs();
  el.resultCount.textContent = String(state.items.length).padStart(3, '0');
  hideHoverPreview();

  el.indexList.innerHTML = '';
  el.galleryGrid.innerHTML = '';

  if (state.items.length === 0) {
    el.stateBanner.hidden = false;
    el.stateBanner.textContent = state.q ? 'NO MATCHING ARTIFACTS IN THIS VIEW.' : 'EMPTY DIRECTORY.';
    el.indexList.hidden = true;
    el.galleryGrid.hidden = true;
    return;
  }

  el.stateBanner.hidden = true;
  el.indexList.hidden = state.view !== 'index';
  el.galleryGrid.hidden = state.view !== 'gallery';

  if (state.view === 'index') {
    renderIndexList();
  } else {
    renderGalleryGrid();
  }
}

const BATCH_SIZE = 120;
let renderedCount = 0;
let scrollSentinel = null;
let scrollObserver = null;

function detachScrollObserver() {
  if (scrollObserver) {
    scrollObserver.disconnect();
    scrollObserver = null;
  }
  if (scrollSentinel) {
    scrollSentinel.remove();
    scrollSentinel = null;
  }
}

function attachScrollSentinel(container, renderBatchFn) {
  detachScrollObserver();
  if (renderedCount >= state.items.length) return;
  scrollSentinel = document.createElement('div');
  scrollSentinel.style.height = '1px';
  container.appendChild(scrollSentinel);
  scrollObserver = new IntersectionObserver((entries) => {
    if (entries[0].isIntersecting) {
      renderBatchFn();
    }
  }, { rootMargin: '400px' });
  scrollObserver.observe(scrollSentinel);
}

function renderIndexList() {
  renderedCount = 0;
  renderNextIndexBatch();
}

function renderNextIndexBatch() {
  detachScrollObserver();
  const frag = document.createDocumentFragment();
  const end = Math.min(renderedCount + BATCH_SIZE, state.items.length);
  for (let idx = renderedCount; idx < end; idx++) {
    const item = state.items[idx];
    const kind = mediaKind(item);
    const row = document.createElement('button');
    row.type = 'button';
    row.className = `index-row${item.IsDir ? ' is-dir' : ''}${idx < 20 ? ' is-animated' : ''}`;
    row.dataset.idx = String(idx);
    if (idx < 20) row.style.setProperty('--i', String(idx));

    const numEl = document.createElement('span');
    numEl.className = 'index-row__num';
    numEl.textContent = String(idx + 1).padStart(2, '0');

    const nameEl = document.createElement('span');
    nameEl.className = 'index-row__name';
    nameEl.textContent = item.Name;

    const badgeEl = document.createElement('span');
    badgeEl.className = 'index-row__badge';
    badgeEl.textContent = kind;

    const sizeEl = document.createElement('span');
    sizeEl.className = 'index-row__size';
    sizeEl.textContent = item.IsDir ? 'DIR' : formatBytes(item.SizeBytes);

    const dateEl = document.createElement('span');
    dateEl.className = 'index-row__date';
    dateEl.textContent = formatDate(item.ModDate);

    row.append(numEl, nameEl, badgeEl, sizeEl, dateEl);
    frag.appendChild(row);
  }
  renderedCount = end;
  el.indexList.appendChild(frag);
  attachScrollSentinel(el.indexList, renderNextIndexBatch);
}

function renderGalleryGrid() {
  renderedCount = 0;
  renderNextGalleryBatch();
}

function renderNextGalleryBatch() {
  detachScrollObserver();
  const frag = document.createDocumentFragment();
  const end = Math.min(renderedCount + BATCH_SIZE, state.items.length);
  for (let idx = renderedCount; idx < end; idx++) {
    const item = state.items[idx];
    const kind = mediaKind(item);
    const card = document.createElement('button');
    card.type = 'button';
    const isFeature = kind === 'image' && idx % 7 === 0;
    card.className = `gallery-card${isFeature ? ' is-feature' : ''}${idx < 20 ? ' is-animated' : ''}`;
    card.dataset.idx = String(idx);
    if (idx < 20) card.style.setProperty('--i', String(idx));

    const media = document.createElement('div');
    media.className = 'gallery-card__media';
    if (kind === 'image' && item.ContentURL) {
      const img = document.createElement('img');
      img.src = item.ContentURL;
      img.alt = item.Name;
      img.loading = 'lazy';
      img.decoding = 'async';
      media.appendChild(img);
    } else {
      const glyph = document.createElement('span');
      glyph.className = 'gallery-card__glyph';
      glyph.textContent = item.IsDir ? 'DIR/' : kind.toUpperCase();
      media.appendChild(glyph);
    }

    const body = document.createElement('div');
    body.className = 'gallery-card__body';
    const nameEl = document.createElement('div');
    nameEl.className = 'gallery-card__name';
    nameEl.textContent = item.Name;
    const metaEl = document.createElement('div');
    metaEl.className = 'gallery-card__meta';
    const kindSpan = document.createElement('span');
    kindSpan.textContent = kind.toUpperCase();
    const sizeSpan = document.createElement('span');
    sizeSpan.textContent = item.IsDir ? 'FOLDER' : formatBytes(item.SizeBytes);
    metaEl.append(kindSpan, sizeSpan);

    body.append(nameEl, metaEl);
    card.append(media, body);
    frag.appendChild(card);
  }
  renderedCount = end;
  el.galleryGrid.appendChild(frag);
  attachScrollSentinel(el.galleryGrid, renderNextGalleryBatch);
}

// Delegated listeners on list & grid containers (zero per-item listeners)
let hoveredIdx = -1;
let hoverTimer = null;
let rafId = 0;
let lastPointerEvent = null;
let vpW = window.innerWidth;
let vpH = window.innerHeight;
window.addEventListener('resize', () => { vpW = window.innerWidth; vpH = window.innerHeight; }, { passive: true });

el.indexList.addEventListener('click', (e) => {
  const row = e.target.closest('.index-row');
  if (!row) return;
  const idx = Number(row.dataset.idx);
  const item = state.items[idx];
  if (item) handleItemClick(item, idx);
});

el.indexList.addEventListener('mouseover', (e) => {
  const row = e.target.closest('.index-row');
  if (!row) return;
  const idx = Number(row.dataset.idx);
  if (idx === hoveredIdx) return;
  hoveredIdx = idx;
  clearTimeout(hoverTimer);
  const item = state.items[idx];
  if (item && mediaKind(item) === 'image' && item.ContentURL) {
    lastPointerEvent = e;
    hoverTimer = setTimeout(() => {
      if (hoveredIdx === idx) showHoverPreview(item, lastPointerEvent);
    }, 80);
  } else {
    hideHoverPreview();
  }
});

el.indexList.addEventListener('mousemove', (e) => {
  lastPointerEvent = e;
  if (hoveredIdx === -1 || !el.hoverReveal.classList.contains('is-visible') || rafId) return;
  rafId = requestAnimationFrame(() => {
    rafId = 0;
    if (lastPointerEvent) moveHoverPreview(lastPointerEvent);
  });
});

el.indexList.addEventListener('mouseleave', () => {
  hoveredIdx = -1;
  clearTimeout(hoverTimer);
  hideHoverPreview();
});

el.galleryGrid.addEventListener('click', (e) => {
  const card = e.target.closest('.gallery-card');
  if (!card) return;
  const idx = Number(card.dataset.idx);
  const item = state.items[idx];
  if (item) handleItemClick(item, idx);
});

// Floating Hover-Reveal Preview
function showHoverPreview(item, event) {
  el.hoverRevealImg.src = item.ContentURL;
  el.hoverRevealMeta.textContent = `${item.Name} · ${formatBytes(item.SizeBytes)}`;
  el.hoverReveal.classList.add('is-visible');
  if (event) moveHoverPreview(event);
}

function moveHoverPreview(event) {
  const pad = 24;
  const cardW = 260;
  const cardH = 220;
  let x = event.clientX + pad;
  let y = event.clientY - cardH / 2;
  if (x + cardW > vpW - 16) x = event.clientX - cardW - pad;
  if (y < 16) y = 16;
  if (y + cardH > vpH - 16) y = vpH - cardH - 16;
  el.hoverReveal.style.transform = `translate3d(${x}px, ${y}px, 0) scale(1)`;
}

function hideHoverPreview() {
  el.hoverReveal.classList.remove('is-visible');
}

// Navigation & Interaction
function navigateTo(dirs) {
  state.dirs = dirs;
  fetchFiles();
}

function handleItemClick(item, idx) {
  if (item.IsDir) {
    const nextDirs = [...(Array.isArray(item.Directories) ? item.Directories : state.dirs), item.Name];
    navigateTo(nextDirs);
    return;
  }
  openTheater(idx);
}

// Fullscreen Theatrical Preview Modal
async function openTheater(idx) {
  const item = state.items[idx];
  if (!item || item.IsDir) return;
  state.activeIndex = idx;

  const kind = mediaKind(item);
  el.theaterType.textContent = kind.toUpperCase();
  el.theaterTitle.textContent = item.Name;
  el.theaterDownload.href = item.ContentURL || '#';
  el.theaterDownload.setAttribute('download', item.Name);
  el.theaterDelete.hidden = state.readonly || !item.ContentURL;
  el.theaterMeta.textContent = `${item.ContentType || 'application/octet-stream'} · ${formatBytes(item.SizeBytes)} · ${formatDate(item.ModDate)}`;

  el.theaterStage.innerHTML = '';

  if (kind === 'image') {
    const img = document.createElement('img');
    img.src = item.ContentURL;
    img.alt = item.Name;
    el.theaterStage.appendChild(img);
  } else if (kind === 'video') {
    const video = document.createElement('video');
    video.src = item.ContentURL;
    video.controls = true;
    video.autoplay = true;
    video.playsInline = true;
    el.theaterStage.appendChild(video);
  } else if (kind === 'audio') {
    const audio = document.createElement('audio');
    audio.src = item.ContentURL;
    audio.controls = true;
    audio.autoplay = true;
    el.theaterStage.appendChild(audio);
  } else if (kind === 'text') {
    const pre = document.createElement('pre');
    pre.className = 'theater__text';
    pre.textContent = 'LOADING TEXT...';
    el.theaterStage.appendChild(pre);
    try {
      const res = await fetch(item.ContentURL);
      const txt = await res.text();
      pre.textContent = txt.slice(0, 200000);
    } catch (err) {
      pre.textContent = `Unable to load text preview: ${err.message}`;
    }
  } else {
    const box = document.createElement('div');
    box.className = 'theater__fallback';
    box.innerHTML = `<p>NO INLINE PREVIEW FOR THIS FORMAT.</p><p>USE DOWNLOAD TO INSPECT LOCALLY.</p>`;
    el.theaterStage.appendChild(box);
  }

  if (!el.theaterModal.open) {
    el.theaterModal.showModal();
  }
}

function stepTheater(delta) {
  const fileIndices = state.items
    .map((item, i) => (item.IsDir ? -1 : i))
    .filter((i) => i !== -1);
  if (fileIndices.length <= 1) return;
  const pos = fileIndices.indexOf(state.activeIndex);
  const nextPos = (pos + delta + fileIndices.length) % fileIndices.length;
  openTheater(fileIndices[nextPos]);
}

function closeTheater() {
  el.theaterStage.innerHTML = '';
  if (el.theaterModal.open) el.theaterModal.close();
}

async function deleteActiveFile() {
  const item = state.items[state.activeIndex];
  if (!item || !item.ContentURL || state.readonly) return;
  if (!window.confirm(`Permanently delete "${item.Name}"?`)) return;

  try {
    const headers = {};
    const apiKey = localStorage.getItem('silo-apikey') || localStorage.getItem('silo_api_key');
    if (apiKey) headers['X-API-Key'] = apiKey;
    const res = await fetch(item.ContentURL, { method: 'DELETE', headers });
    if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`);
    toast(`DELETED ${item.Name} (INDEX UPDATES ON NEXT SYNC)`);
    closeTheater();
    await Promise.all([fetchFiles(), fetchHealth()]);
  } catch (err) {
    toast(`Delete failed: ${err.message}`, true);
  }
}

// Upload Drawer
function openDrawer() {
  if (state.readonly) return;
  el.uploadDrawer.hidden = false;
  el.uploadDrawer.setAttribute('aria-hidden', 'false');
}

function closeDrawer() {
  el.uploadDrawer.hidden = true;
  el.uploadDrawer.setAttribute('aria-hidden', 'true');
}

async function uploadFiles(fileList) {
  if (state.readonly || !fileList?.length) return;
  const files = Array.from(fileList);

  for (const file of files) {
    const li = document.createElement('li');
    li.className = 'upload-item';
    li.innerHTML = `<span class="upload-item__name"></span><span class="upload-item__status">UPLOADING...</span>`;
    li.querySelector('.upload-item__name').textContent = file.name;
    el.uploadQueue.prepend(li);

    const form = new FormData();
    form.append('uploadfile', file);
    for (const seg of state.dirs) {
      form.append('dirs[]', seg);
    }

    try {
      const headers = {};
      const apiKey = localStorage.getItem('silo-apikey') || localStorage.getItem('silo_api_key');
      if (apiKey) headers['X-API-Key'] = apiKey;
      const res = await fetch('/upload/', { method: 'POST', headers, body: form });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      li.classList.add('is-done');
      li.querySelector('.upload-item__status').textContent = 'QUEUED FOR NEXT SYNC';
      toast(`UPLOADED ${file.name} (APPEARS ON NEXT SYNC)`);
    } catch (err) {
      li.classList.add('is-error');
      li.querySelector('.upload-item__status').textContent = `ERR`;
      toast(`Upload failed (${file.name}): ${err.message}`, true);
    }
  }

  await Promise.all([fetchFiles(), fetchHealth()]);
}

// Event Wiring
let searchTimer = null;
el.searchInput.addEventListener('input', () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    state.q = el.searchInput.value;
    fetchFiles();
  }, 180);
});

el.sortSelect.addEventListener('change', () => {
  state.orderby = el.sortSelect.value;
  fetchFiles();
});

el.pills.forEach((pill) => {
  pill.addEventListener('click', () => {
    el.pills.forEach((p) => {
      p.classList.remove('is-active');
      p.setAttribute('aria-selected', 'false');
    });
    pill.classList.add('is-active');
    pill.setAttribute('aria-selected', 'true');
    state.type = pill.dataset.type || 'all';
    fetchFiles();
  });
});

el.viewBtns.forEach((btn) => {
  btn.addEventListener('click', () => {
    el.viewBtns.forEach((b) => b.classList.remove('is-active'));
    btn.classList.add('is-active');
    state.view = btn.dataset.view || 'index';
    render();
  });
});

el.brandHome.addEventListener('click', () => {
  state.q = '';
  el.searchInput.value = '';
  navigateTo([]);
});

el.openUploadBtn.addEventListener('click', openDrawer);
el.closeUploadBtn.addEventListener('click', closeDrawer);
el.drawerBackdrop.addEventListener('click', closeDrawer);

el.dropzone.addEventListener('click', () => el.fileInput.click());
el.dropzone.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault();
    el.fileInput.click();
  }
});
el.fileInput.addEventListener('change', () => {
  uploadFiles(el.fileInput.files);
  el.fileInput.value = '';
});

['dragenter', 'dragover'].forEach((evt) => {
  el.dropzone.addEventListener(evt, (e) => {
    e.preventDefault();
    el.dropzone.classList.add('is-dragover');
  });
});
['dragleave', 'drop'].forEach((evt) => {
  el.dropzone.addEventListener(evt, (e) => {
    e.preventDefault();
    el.dropzone.classList.remove('is-dragover');
  });
});
el.dropzone.addEventListener('drop', (e) => {
  uploadFiles(e.dataTransfer?.files);
});

el.theaterClose.addEventListener('click', closeTheater);
el.theaterPrev.addEventListener('click', () => stepTheater(-1));
el.theaterNext.addEventListener('click', () => stepTheater(1));
el.theaterDelete.addEventListener('click', deleteActiveFile);

window.addEventListener('keydown', (e) => {
  if (el.theaterModal.open) {
    if (e.key === 'ArrowLeft') stepTheater(-1);
    if (e.key === 'ArrowRight') stepTheater(1);
    if (e.key === 'Escape') closeTheater();
  } else if (!el.uploadDrawer.hidden && e.key === 'Escape') {
    closeDrawer();
  }
});

// Boot
async function init() {
  await Promise.all([fetchHealth(), fetchFiles()]);
}

init();
