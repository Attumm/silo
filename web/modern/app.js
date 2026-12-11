// Silo Modern — Evolved ThemeForest SaaS Frontend (Zero-dependency ES Module)
// Strictly respects Silo's read-only Cache architecture & container-level event delegation.

const PAGE_SIZE = 100;
const CYCLE_POLL_MS = 10000;

const state = {
  dirs: [],
  filter: '',
  typeahead: false,
  exclude: '',
  type: 'all',
  orderby: 'name',
  page: 1,
  pageSize: PAGE_SIZE,
  totalItems: 0,
  openDetailUrl: '',

  view: localStorage.getItem('silo_modern_view') || 'grid',
  theme:
    localStorage.getItem('silo_modern_theme') ||
    (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'),
  apiKey: localStorage.getItem('silo_modern_apikey') || '',
  inboxSender: localStorage.getItem('silo_modern_inbox_sender') || '',

  // System & Cache Telemetry
  health: null,
  readonly: false,
  inbox: false,
  remux: false,
  backend: 'local',
  lastCycle: null,

  // Data
  files: [],
  treeRoot: null,
  expandedPaths: new Set(['']),
  expandAll: false,

  // Modal & Upload state
  activeFile: null,
  viewerMode: 'video',
  uploadTab: 'archive',
  uploadQueue: [],
  isUploading: false,
  textAbortController: null,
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
  openUploadBtnLabel: $('openUploadBtnLabel'),

  typeNav: $('typeNav'),
  treeToggleAllBtn: $('treeToggleAllBtn'),
  folderTree: $('folderTree'),
  sidebarProtocolPills: $('sidebarProtocolPills'),

  // Telemetry
  healthBadge: $('healthBadge'),
  backendBadge: $('backendBadge'),
  accessModeBadge: $('accessModeBadge'),
  inboxBadge: $('inboxBadge'),
  remuxBadge: $('remuxBadge'),
  healthItems: $('healthItems'),
  viewSize: $('viewSize'),
  syncPulseDot: $('syncPulseDot'),
  healthCycle: $('healthCycle'),
  topBackendText: $('topBackendText'),
  topCycleText: $('topCycleText'),

  // Topbar & Query Engine
  searchInput: $('searchInput'),
  typeaheadToggleBtn: $('typeaheadToggleBtn'),
  excludeToggleBtn: $('excludeToggleBtn'),
  excludeActiveDot: $('excludeActiveDot'),
  excludePopover: $('excludePopover'),
  excludeInput: $('excludeInput'),
  clearExcludeBtn: $('clearExcludeBtn'),
  sortSelect: $('sortSelect'),
  gridViewBtn: $('gridViewBtn'),
  tableViewBtn: $('tableViewBtn'),
  apiKeyBtn: $('apiKeyBtn'),
  apiKeyDot: $('apiKeyDot'),
  themeToggleBtn: $('themeToggleBtn'),

  // Workspace
  breadcrumbs: $('breadcrumbs'),
  resultSummary: $('resultSummary'),
  shareViewBtn: $('shareViewBtn'),
  openProtocolsBtn: $('openProtocolsBtn'),
  activeFiltersBar: $('activeFiltersBar'),
  pendingSyncBanner: $('pendingSyncBanner'),
  pendingSyncText: $('pendingSyncText'),
  dismissSyncBannerBtn: $('dismissSyncBannerBtn'),
  dropOverlay: $('dropOverlay'),
  dropOverlayTarget: $('dropOverlayTarget'),
  fileContainer: $('fileContainer'),
  paginationBar: $('paginationBar'),
  paginationMeta: $('paginationMeta'),
  prevPageBtn: $('prevPageBtn'),
  pageIndicator: $('pageIndicator'),
  nextPageBtn: $('nextPageBtn'),

  // Preview Modal
  previewModal: $('previewModal'),
  previewTypeBadge: $('previewTypeBadge'),
  previewCcBadge: $('previewCcBadge'),
  previewTitle: $('previewTitle'),
  previewVlcXspfBtn: $('previewVlcXspfBtn'),
  previewVlcStreamBtn: $('previewVlcStreamBtn'),
  viewerModeTabs: $('viewerModeTabs'),
  viewerRemuxTab: $('viewerRemuxTab'),
  viewerRemuxBadge: $('viewerRemuxBadge'),
  previewStage: $('previewStage'),
  previewShadowSection: $('previewShadowSection'),
  previewShadowContent: $('previewShadowContent'),
  previewMeta: $('previewMeta'),
  previewDeepLinkBtn: $('previewDeepLinkBtn'),
  previewCopyBtn: $('previewCopyBtn'),
  previewDownloadBtn: $('previewDownloadBtn'),
  previewDeleteBtn: $('previewDeleteBtn'),

  // Protocol Hub Modal
  protocolsModal: $('protocolsModal'),
  protocolsScopeBanner: $('protocolsScopeBanner'),
  protocolsList: $('protocolsList'),

  // Upload & Inbox Modal
  uploadModal: $('uploadModal'),
  uploadTargetPill: $('uploadTargetPill'),
  uploadModeTabs: $('uploadModeTabs'),
  tabArchiveUpload: $('tabArchiveUpload'),
  tabInboxUpload: $('tabInboxUpload'),
  uploadModeDescription: $('uploadModeDescription'),
  inboxSenderField: $('inboxSenderField'),
  inboxSenderInput: $('inboxSenderInput'),
  inboxTargetPreview: $('inboxTargetPreview'),
  uploadDropzone: $('uploadDropzone'),
  fileInput: $('fileInput'),
  uploadQueue: $('uploadQueue'),
  uploadProgressWrap: $('uploadProgressWrap'),
  uploadProgressLabel: $('uploadProgressLabel'),
  uploadProgressPct: $('uploadProgressPct'),
  uploadProgressBar: $('uploadProgressBar'),
  startUploadBtn: $('startUploadBtn'),

  // API Key Modal
  apiKeyModal: $('apiKeyModal'),
  apiKeyInput: $('apiKeyInput'),
  saveApiKeyBtn: $('saveApiKeyBtn'),
  clearApiKeyBtn: $('clearApiKeyBtn'),

  toastContainer: $('toastContainer'),
};

// ============================================================================
// Pure Formatting & Classification Helpers
// ============================================================================

function escapeHtml(str) {
  return String(str ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

function parseBytes(raw) {
  const num = typeof raw === 'number' ? raw : Number(raw);
  return Number.isFinite(num) && num >= 0 ? num : 0;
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

function formatDate(modDate) {
  if (!modDate) return '—';
  let ms;
  if (typeof modDate === 'number') {
    ms = modDate < 1e12 ? modDate * 1000 : modDate;
  } else {
    const asNum = Number(modDate);
    ms = Number.isFinite(asNum) ? (asNum < 1e12 ? asNum * 1000 : asNum) : Date.parse(modDate);
  }
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return String(modDate);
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
    ct.includes('epub') ||
    ct.includes('comicbook') ||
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
  const name = (file.Name || '').toLowerCase();
  return (
    ct.startsWith('text/') ||
    ct.includes('json') ||
    ct.includes('xml') ||
    ct.includes('javascript') ||
    ct.includes('yaml') ||
    ct.includes('subrip') ||
    /\.(md|txt|log|json|yaml|yml|toml|ini|conf|srt|vtt|ass|nfo|csv|sh|go|py|js|ts|css|html)$/.test(name)
  );
}

function parseExcludeTerms(raw) {
  return String(raw || '')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
}

function encodePathKey(segments) {
  return segments.map((s) => encodeURIComponent(s)).join('/');
}

function decodePathKey(key) {
  if (!key) return [];
  return key.split('/').map((s) => decodeURIComponent(s));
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
  setTimeout(() => toast.remove(), 3800);
}

async function copyTextToClipboard(text, label = 'Copied to clipboard') {
  try {
    await navigator.clipboard.writeText(text);
    showToast(label);
  } catch {
    showToast('Clipboard access unavailable', true);
  }
}

function showPendingSyncNotice(reason) {
  els.pendingSyncText.textContent = `${reason} Silo's in-memory Cache is strictly read-only to HTTP requests — changes appear automatically on the next background sync cycle.`;
  els.pendingSyncBanner.hidden = false;
}

// ============================================================================
// URL Deep-Linking & View State Sync (window.location.search)
// ============================================================================

function readStateFromUrl() {
  const params = new URLSearchParams(window.location.search);
  state.dirs = params.getAll('dirs').filter(Boolean);

  if (params.has('typeahead')) {
    state.typeahead = true;
    const taVal = params.get('typeahead') || '';
    state.filter = params.has('filter') ? params.get('filter') || '' : taVal === '1' ? '' : taVal;
  } else {
    state.typeahead = false;
    state.filter = params.get('filter') || '';
  }

  const excludes = params.getAll('exclude').filter(Boolean);
  state.exclude = excludes.join(', ');
  state.orderby = params.get('orderby') || 'name';
  state.type = params.get('type') || 'all';
  state.page = Math.max(1, parseInt(params.get('page') || '1', 10) || 1);
  state.openDetailUrl = params.get('open') || '';

  // Ensure ancestors of deep-linked folder are expanded in sidebar tree
  expandAncestorsOf(state.dirs);
  syncControlsFromState();
}

function buildViewSearchParams(overrideOpenUrl = undefined) {
  const params = new URLSearchParams();
  for (const seg of state.dirs) {
    params.append('dirs', seg);
  }
  const q = state.filter.trim();
  if (state.typeahead) {
    params.set('typeahead', q || '1');
  } else if (q) {
    params.set('filter', q);
  }
  for (const ex of parseExcludeTerms(state.exclude)) {
    params.append('exclude', ex);
  }
  if (state.orderby && state.orderby !== 'name') {
    params.set('orderby', state.orderby);
  }
  if (state.type && state.type !== 'all') {
    params.set('type', state.type);
  }
  if (state.page > 1) {
    params.set('page', String(state.page));
  }
  const openTarget = overrideOpenUrl !== undefined ? overrideOpenUrl : state.openDetailUrl;
  if (openTarget) {
    params.set('open', openTarget);
  }
  return params;
}

function syncUrlState(push = false) {
  const qs = buildViewSearchParams().toString();
  const nextUrl = `${window.location.pathname}${qs ? `?${qs}` : ''}`;
  const curUrl = `${window.location.pathname}${window.location.search}`;
  if (nextUrl === curUrl) return;
  if (push) {
    window.history.pushState(null, '', nextUrl);
  } else {
    window.history.replaceState(null, '', nextUrl);
  }
}

function syncControlsFromState() {
  els.searchInput.value = state.filter;
  els.searchInput.placeholder = state.typeahead
    ? 'Prefix / typeahead match (typeahead=) Starting characters…'
    : 'Filter files by substring (filter=) across archive…';
  els.typeaheadToggleBtn.setAttribute('aria-pressed', String(state.typeahead));

  els.excludeInput.value = state.exclude;
  els.excludeActiveDot.hidden = parseExcludeTerms(state.exclude).length === 0;

  if ([...els.sortSelect.options].some((o) => o.value === state.orderby)) {
    els.sortSelect.value = state.orderby;
  } else {
    state.orderby = 'name';
    els.sortSelect.value = 'name';
  }

  els.typeNav.querySelectorAll('.nav-item[data-type]').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.type === state.type);
  });
}

function expandAncestorsOf(dirs) {
  state.expandedPaths.add('');
  for (let i = 1; i <= dirs.length; i += 1) {
    state.expandedPaths.add(encodePathKey(dirs.slice(0, i)));
  }
}

// ============================================================================
// Theme, View Mode & API Key Helpers
// ============================================================================

function applyTheme(theme) {
  state.theme = theme;
  document.documentElement.setAttribute('data-theme', theme);
  localStorage.setItem('silo_modern_theme', theme);
}

function applyView(view) {
  state.view = view;
  localStorage.setItem('silo_modern_view', view);
  els.gridViewBtn.classList.toggle('active', view === 'grid');
  els.tableViewBtn.classList.toggle('active', view === 'table');
  renderFiles();
}

function updateApiKeyIndicator() {
  els.apiKeyDot.hidden = !state.apiKey;
}

function canUploadArchive() {
  return !state.readonly;
}

function canUploadInbox() {
  return !state.readonly || state.inbox;
}

function canIngestAny() {
  return canUploadArchive() || canUploadInbox();
}

// ============================================================================
// System Telemetry (GET /health & Passive GET /cycle/)
// ============================================================================

function updateCycleDisplay(cycleVal) {
  if (cycleVal === null || cycleVal === undefined || cycleVal === '') return;
  const str = String(cycleVal);
  state.lastCycle = str;
  const shortCycle = str.length > 6 ? `#${str.slice(-6)}` : `#${str}`;
  els.healthCycle.textContent = `Cycle ${shortCycle}`;
  els.healthCycle.title = `Last Cache Sync Epoch: ${str}`;
  els.topCycleText.textContent = `Sync ${shortCycle}`;
}

async function fetchHealth() {
  try {
    const res = await fetch('/health');
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    state.health = data;
    state.readonly = Boolean(data.readonly);
    state.inbox = Boolean(data.inbox);
    state.remux = Boolean(data.remux);
    state.backend = String(data.backend || 'local');

    els.healthBadge.textContent = data.status === 'ok' ? 'Online' : String(data.status);
    els.healthBadge.className = `status-pill ${data.status === 'ok' ? 'status-ok' : 'status-error'}`;

    const backendLabel = state.backend === 's3' ? 'S3 + Cache Layers' : 'Local FS';
    els.backendBadge.textContent = backendLabel;
    els.topBackendText.textContent = backendLabel;

    els.accessModeBadge.textContent = state.readonly ? 'Read-Only' : 'Read/Write';
    els.accessModeBadge.classList.toggle('is-readonly', state.readonly);

    els.inboxBadge.hidden = !state.inbox;
    const dlnaEl = document.getElementById('dlnaBadge');
    if (dlnaEl) dlnaEl.hidden = !data.dlna;

    els.remuxBadge.textContent = state.remux ? 'FFmpeg Remux' : 'FFmpeg Off';
    els.remuxBadge.className = `sys-badge ${state.remux ? 'sys-badge-remux-on' : 'sys-badge-muted'}`;

    els.healthItems.textContent = Number(data.items ?? 0).toLocaleString();
    if (data.lastCycle !== undefined) {
      updateCycleDisplay(data.lastCycle);
    }

    // Update Upload CTA & Remux Viewer Tab state
    els.uploadCtaWrap.hidden = !canIngestAny();
    if (state.readonly && state.inbox) {
      els.openUploadBtnLabel.textContent = 'Drop to Inbox';
    } else {
      els.openUploadBtnLabel.textContent = 'Upload / Inbox';
    }

    els.previewDeleteBtn.hidden = state.readonly || !state.activeFile?.ContentURL;
    syncRemuxTabStatus();
  } catch {
    els.healthBadge.textContent = 'Offline';
    els.healthBadge.className = 'status-pill status-error';
  }
}

async function pollCyclePassively() {
  try {
    const res = await fetch('/cycle/');
    if (!res.ok) return;
    const raw = await res.json();
    const cycleStr = String(raw ?? '');

    els.syncPulseDot.classList.add('pulse');
    setTimeout(() => els.syncPulseDot.classList.remove('pulse'), 450);

    const prev = state.lastCycle;
    if (cycleStr && prev !== null && cycleStr !== prev) {
      updateCycleDisplay(cycleStr);
      els.pendingSyncBanner.hidden = true;
      await Promise.all([fetchHealth(), fetchTree(), fetchFiles()]);
      showToast('Background sync cycle completed — view refreshed');
    } else if (cycleStr && prev === null) {
      updateCycleDisplay(cycleStr);
    }
  } catch {
    // Passive background poll ignores transient network blips silently
  }
}

// ============================================================================
// Collapsible Nested Directory Tree (GET /list/group/)
// ============================================================================

async function fetchTree() {
  try {
    const res = await fetch('/list/group/');
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    state.treeRoot = await res.json();
    renderFolderTree();
    updateSidebarCountsFromTree();
  } catch {
    els.folderTree.innerHTML = `<div class="folder-empty">Unable to load directory tree</div>`;
  }
}

function renderFolderTree() {
  if (!state.treeRoot || !Array.isArray(state.treeRoot.Grouped)) {
    els.folderTree.innerHTML = `<div class="folder-empty">No folders indexed</div>`;
    return;
  }

  const activeKey = encodePathKey(state.dirs);
  const rootDirs = state.treeRoot.Grouped.filter((n) => n && n.IsDir).sort((a, b) =>
    a.Name.localeCompare(b.Name, undefined, { sensitivity: 'base' })
  );

  const rootRow = `
    <div class="tree-node">
      <div class="tree-row${activeKey === '' ? ' active' : ''}">
        <span class="tree-toggle-spacer"></span>
        <button type="button" class="tree-select" data-tree-path="">
          <span class="tree-folder-icon">${fileIconSvg('folder')}</span>
          <span class="tree-name">Root (/)</span>
        </button>
      </div>
    </div>`;

  if (rootDirs.length === 0) {
    els.folderTree.innerHTML = `${rootRow}<div class="folder-empty">No subdirectories</div>`;
    return;
  }

  const renderBranch = (nodes) =>
    nodes
      .map((node) => {
        const segs = [...(node.Directories || []), node.Name];
        const pathKey = encodePathKey(segs);
        const childDirs = (node.Grouped || [])
          .filter((c) => c && c.IsDir)
          .sort((a, b) => a.Name.localeCompare(b.Name, undefined, { sensitivity: 'base' }));
        const hasChildren = childDirs.length > 0;
        const isExpanded = state.expandAll || state.expandedPaths.has(pathKey);
        const isActive = pathKey === activeKey;
        const directCount = (node.Grouped || []).length;

        const toggleBtn = hasChildren
          ? `<button type="button" class="tree-toggle${isExpanded ? ' expanded' : ''}" data-tree-toggle="${escapeHtml(pathKey)}" aria-label="Toggle ${escapeHtml(node.Name)}">
               <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"/></svg>
             </button>`
          : `<span class="tree-toggle-spacer"></span>`;

        const childrenHtml = hasChildren
          ? `<div class="tree-children"${isExpanded ? '' : ' hidden'}>${renderBranch(childDirs)}</div>`
          : '';

        return `
          <div class="tree-node">
            <div class="tree-row${isActive ? ' active' : ''}">
              ${toggleBtn}
              <button type="button" class="tree-select" data-tree-path="${escapeHtml(pathKey)}" title="/${escapeHtml(segs.join('/'))}">
                <span class="tree-folder-icon">${fileIconSvg('folder')}</span>
                <span class="tree-name">${escapeHtml(node.Name)}</span>
                <span class="tree-count">${directCount}</span>
              </button>
            </div>
            ${childrenHtml}
          </div>`;
      })
      .join('');

  els.folderTree.innerHTML = `${rootRow}${renderBranch(rootDirs)}`;
}

function findSubtreeNode(root, targetDirs) {
  let cur = root;
  for (const seg of targetDirs) {
    if (!cur || !Array.isArray(cur.Grouped)) return null;
    cur = cur.Grouped.find((n) => n && n.IsDir && n.Name === seg);
  }
  return cur || null;
}

function updateSidebarCountsFromTree() {
  if (!state.treeRoot) return;
  const counts = { all: 0, video: 0, audio: 0, image: 0, document: 0 };
  const startNode = state.dirs.length === 0 ? state.treeRoot : findSubtreeNode(state.treeRoot, state.dirs);

  const walk = (node) => {
    if (!node || !Array.isArray(node.Grouped)) return;
    for (const child of node.Grouped) {
      counts.all += 1;
      if (child.IsDir) {
        walk(child);
      } else {
        const kind = classifyFile(child);
        if (kind in counts) counts[kind] += 1;
      }
    }
  };
  walk(startNode);

  for (const [key, val] of Object.entries(counts)) {
    const badge = els.typeNav.querySelector(`[data-count="${key}"]`);
    if (badge) badge.textContent = val.toLocaleString();
  }
}

// ============================================================================
// Silo Query Engine & Server-Side Pagination (GET /list/)
// ============================================================================

function buildCollectionQueryParams(includePagination = false) {
  const params = new URLSearchParams();
  params.set('orderby', state.orderby);

  for (const seg of state.dirs) {
    params.append('dirs', seg);
  }
  const q = state.filter.trim();
  if (q) {
    if (state.typeahead) {
      params.set('typeahead', q);
    } else {
      params.set('filter', q);
    }
  }
  for (const ex of parseExcludeTerms(state.exclude)) {
    params.append('exclude', ex);
  }
  if (state.type !== 'all') {
    params.set('type', state.type);
  }
  if (includePagination) {
    params.set('page', String(state.page));
    params.set('pagesize', String(state.pageSize));
  }
  return params;
}

async function fetchFiles() {
  const params = buildCollectionQueryParams(true);

  try {
    const res = await fetch(`/list/?${params.toString()}`);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);

    const hdrTotal = parseInt(res.headers.get('Total-Items') ?? '', 10);
    const hdrPage = parseInt(res.headers.get('Page') ?? '', 10);
    const hdrPageSize = parseInt(res.headers.get('Page-Size') ?? '', 10);
    const hdrLastUpdate = res.headers.get('Last-Update');

    if (hdrLastUpdate) {
      updateCycleDisplay(hdrLastUpdate);
    }

    const data = await res.json();
    const list = Array.isArray(data) ? data : [];

    state.totalItems = Number.isFinite(hdrTotal) ? hdrTotal : list.length;
    if (Number.isFinite(hdrPageSize) && hdrPageSize > 0) {
      state.pageSize = hdrPageSize;
    }
    const totalPages = Math.max(1, Math.ceil(state.totalItems / state.pageSize));
    if (state.page > totalPages && state.totalItems > 0) {
      state.page = totalPages;
      syncUrlState(false);
      return fetchFiles();
    }
    if (Number.isFinite(hdrPage) && hdrPage > 0) {
      state.page = hdrPage;
    }

    state.files = list;
    renderBreadcrumbs();
    renderActiveFilterPills();
    renderFiles();
    renderPagination();
    updateWorkspaceMetrics();
  } catch (err) {
    els.paginationBar.hidden = true;
    els.fileContainer.innerHTML = `
      <div class="state-card">
        <h3>Unable to query Silo Cache</h3>
        <p>${escapeHtml(err.message)}</p>
        <button type="button" class="btn btn-secondary" data-retry-fetch>Try Again</button>
      </div>`;
  }
}

function updateWorkspaceMetrics() {
  let pageBytes = 0;
  for (const f of state.files) {
    if (!f.IsDir) pageBytes += parseBytes(f.SizeBytes);
  }
  els.viewSize.textContent = formatBytes(pageBytes);
  els.resultSummary.textContent = `${state.totalItems.toLocaleString()} ${state.totalItems === 1 ? 'item' : 'items'}`;
  updateSidebarCountsFromTree();
}

function renderBreadcrumbs() {
  const crumbs = [
    `<button type="button" class="crumb-btn${state.dirs.length === 0 ? ' current' : ''}" data-crumb="-1">Root</button>`,
  ];
  state.dirs.forEach((seg, idx) => {
    const isLast = idx === state.dirs.length - 1;
    crumbs.push(`<span class="crumb-sep">/</span>`);
    crumbs.push(
      `<button type="button" class="crumb-btn${isLast ? ' current' : ''}" data-crumb="${idx}">${escapeHtml(seg)}</button>`
    );
  });
  els.breadcrumbs.innerHTML = crumbs.join('');
}

function renderActiveFilterPills() {
  const pills = [];
  if (state.filter.trim()) {
    pills.push(`
      <span class="filter-pill">
        <span>${state.typeahead ? 'typeahead' : 'filter'}: <strong>${escapeHtml(state.filter.trim())}</strong></span>
        <button type="button" data-clear-filter="filter" aria-label="Clear search filter">✕</button>
      </span>`);
  } else if (state.typeahead) {
    pills.push(`
      <span class="filter-pill">
        <span>Prefix mode active</span>
        <button type="button" data-clear-filter="typeahead" aria-label="Disable prefix mode">✕</button>
      </span>`);
  }
  for (const ex of parseExcludeTerms(state.exclude)) {
    pills.push(`
      <span class="filter-pill">
        <span>exclude: <strong>${escapeHtml(ex)}</strong></span>
        <button type="button" data-clear-filter="exclude:${escapeHtml(ex)}" aria-label="Remove exclude ${escapeHtml(ex)}">✕</button>
      </span>`);
  }
  if (state.type !== 'all') {
    pills.push(`
      <span class="filter-pill">
        <span>type: <strong>${escapeHtml(state.type)}</strong></span>
        <button type="button" data-clear-filter="type" aria-label="Reset media type">✕</button>
      </span>`);
  }

  if (pills.length === 0) {
    els.activeFiltersBar.hidden = true;
    els.activeFiltersBar.innerHTML = '';
    return;
  }

  pills.push(
    `<button type="button" class="section-mini-btn" data-clear-filter="all">Clear all filters</button>`
  );
  els.activeFiltersBar.innerHTML = pills.join('');
  els.activeFiltersBar.hidden = false;
}

function renderPagination() {
  const total = state.totalItems;
  const totalPages = Math.max(1, Math.ceil(total / state.pageSize));

  if (total === 0) {
    els.paginationBar.hidden = true;
    return;
  }

  const startIdx = (state.page - 1) * state.pageSize + 1;
  const endIdx = Math.min(total, startIdx + state.files.length - 1);

  els.paginationMeta.textContent = `Showing ${startIdx.toLocaleString()}–${endIdx.toLocaleString()} of ${total.toLocaleString()} items (Page-Size: ${state.pageSize})`;
  els.pageIndicator.textContent = `Page ${state.page} of ${totalPages}`;
  els.prevPageBtn.disabled = state.page <= 1;
  els.nextPageBtn.disabled = state.page >= totalPages;
  els.paginationBar.hidden = totalPages <= 1 && state.page === 1;
}

// ============================================================================
// File Grid & Table Rendering (with Shadow Metadata & CC Badges)
// ============================================================================

function relativeSubpathLabel(file) {
  const itemDirs = Array.isArray(file.Directories) ? file.Directories : [];
  if (itemDirs.length <= state.dirs.length) return '';
  const startsWithCurrent = state.dirs.every((seg, i) => itemDirs[i] === seg);
  const rel = startsWithCurrent ? itemDirs.slice(state.dirs.length) : itemDirs;
  return rel.length ? `${rel.join('/')}/` : '';
}

function renderTagsHtml(tags, max = 3) {
  if (!Array.isArray(tags) || tags.length === 0) return '';
  const shown = tags
    .slice(0, max)
    .map((t) => `<span class="tag-pill">${escapeHtml(t)}</span>`)
    .join('');
  const extra = tags.length > max ? `<span class="tag-pill">+${tags.length - max}</span>` : '';
  return `<div class="meta-tags">${shown}${extra}</div>`;
}

function renderFiles() {
  if (state.files.length === 0) {
    const isFiltered =
      state.filter.trim() !== '' ||
      parseExcludeTerms(state.exclude).length > 0 ||
      state.type !== 'all';

    els.fileContainer.innerHTML = `
      <div class="state-card">
        <div class="state-icon">${fileIconSvg('folder')}</div>
        <h3>${isFiltered ? 'No matching items in Cache' : 'This directory is empty'}</h3>
        <p>${
          isFiltered
            ? 'Adjust your substring/prefix query, exclusions, or media type filter.'
            : canIngestAny()
              ? 'Drag and drop files into the workspace or open Upload / Inbox.'
              : 'No indexed items exist in this path.'
        }</p>
        ${
          isFiltered
            ? `<button type="button" class="btn btn-secondary" data-clear-all>Clear Filters</button>`
            : canIngestAny()
              ? `<button type="button" class="btn btn-primary" data-open-upload>Upload / Inbox</button>`
              : ''
        }
      </div>`;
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

    const hasSub = Boolean(file.SubtitleURL);
    const subpath = relativeSubpathLabel(file);
    const meta = file.Meta || null;
    const displayTitle = meta?.Title ? meta.Title : file.Name;

    return `
      <article class="file-card" data-idx="${idx}" tabindex="0">
        <div class="card-thumb">
          ${thumb}
          ${hasSub ? `<span class="card-cc-badge" title="Auto-paired subtitle track (${escapeHtml(file.SubtitleURL)})">CC · Subtitles</span>` : ''}
          <span class="card-badge type-${kind}">${kind}</span>
          ${subpath ? `<span class="card-subpath" title="${escapeHtml(subpath)}">${escapeHtml(subpath)}</span>` : ''}
        </div>
        <div class="card-body">
          <div class="card-name" title="${escapeHtml(displayTitle)}">${escapeHtml(displayTitle)}</div>
          ${meta?.Title ? `<div class="card-filename-sub" title="${escapeHtml(file.Name)}">${escapeHtml(file.Name)}</div>` : ''}
          ${meta?.Description ? `<div class="card-desc">${escapeHtml(meta.Description)}</div>` : ''}
          ${meta?.Tags?.length ? renderTagsHtml(meta.Tags, 3) : ''}
          ${meta?.SHA256 ? `<span class="sha-chip" title="SHA-256: ${escapeHtml(meta.SHA256)}">sha256:${escapeHtml(meta.SHA256.slice(0, 12))}…</span>` : ''}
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

    const meta = file.Meta || null;
    const displayTitle = meta?.Title ? meta.Title : file.Name;
    const subpath = relativeSubpathLabel(file);
    const hasSub = Boolean(file.SubtitleURL);

    return `
      <tr data-idx="${idx}" tabindex="0">
        <td>
          <div class="table-name-cell">
            ${thumb}
            <div class="table-title-stack">
              <div class="table-title-row">
                <span class="table-filename" title="${escapeHtml(displayTitle)}">${escapeHtml(displayTitle)}</span>
                ${hasSub ? `<span class="cc-pill" title="Auto-paired WebVTT subtitles">CC</span>` : ''}
              </div>
              <div class="table-subline">
                ${meta?.Title ? `<code>${escapeHtml(file.Name)}</code>` : ''}
                ${subpath ? `<code>${escapeHtml(subpath)}</code>` : ''}
                ${meta?.Description ? `<span>${escapeHtml(meta.Description.slice(0, 70))}${meta.Description.length > 70 ? '…' : ''}</span>` : ''}
                ${meta?.SHA256 ? `<span class="sha-chip" title="SHA-256: ${escapeHtml(meta.SHA256)}">${escapeHtml(meta.SHA256.slice(0, 10))}…</span>` : ''}
              </div>
              ${meta?.Tags?.length ? renderTagsHtml(meta.Tags, 4) : ''}
            </div>
          </div>
        </td>
        <td><span class="type-pill type-${kind}">${kind}</span></td>
        <td class="table-num">${file.IsDir ? '—' : formatBytes(file.SizeBytes)}</td>
        <td class="table-num">${formatDate(file.ModDate)}</td>
        <td>
          <div class="table-actions">
            ${
              !file.IsDir && file.VlcURL
                ? `<a class="icon-btn icon-btn-sm" href="${escapeHtml(file.VlcURL)}" title="Open in VLC (.xspf)" data-stop-row>
                     <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="5 3 19 12 5 21 5 3"/></svg>
                   </a>`
                : ''
            }
            ${
              !file.IsDir && file.ContentURL
                ? `<a class="icon-btn icon-btn-sm" href="${escapeHtml(file.ContentURL)}" download title="Download raw file" data-stop-row>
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
            <th>Name &amp; Metadata</th>
            <th>Type</th>
            <th>Size</th>
            <th>Modified</th>
            <th style="text-align:right">Quick Actions</th>
          </tr>
        </thead>
        <tbody>${rows.join('')}</tbody>
      </table>
    </div>`;
}

// ============================================================================
// Navigation & Rich Media Preview Modal
// ============================================================================

function navigateToDirs(nextDirs, pushHistory = true) {
  state.dirs = [...nextDirs];
  state.page = 1;
  expandAncestorsOf(state.dirs);
  renderFolderTree();
  syncUrlState(pushHistory);
  fetchFiles();
}

function handleItemOpen(file) {
  if (!file) return;
  if (file.IsDir) {
    const targetDirs = [...(file.Directories || []), file.Name];
    navigateToDirs(targetDirs, true);
  } else {
    openPreviewModal(file, true);
  }
}

function defaultViewerModeFor(file) {
  const kind = classifyFile(file);
  if (kind === 'image') return 'image';
  if (kind === 'audio') return 'audio';
  if (kind === 'video') {
    const lower = (file.Name || '').toLowerCase();
    if (state.remux && (lower.endsWith('.mkv') || lower.endsWith('.avi'))) {
      return 'remux';
    }
    return 'video';
  }
  if (isTextPreviewable(file)) return 'text';
  return 'video';
}

function syncRemuxTabStatus() {
  els.viewerRemuxTab.disabled = !state.remux;
  els.viewerRemuxBadge.classList.toggle('live', state.remux);
  els.viewerRemuxBadge.textContent = state.remux ? 'Live FFmpeg' : 'Off';
  els.viewerRemuxTab.title = state.remux
    ? 'Live container remuxing to fragmented MP4 via FFmpeg (/remux/)'
    : 'FFmpeg remuxing is disabled (start server with -remux=true and ffmpeg installed)';
}

function renderPreviewStage(mode) {
  const file = state.activeFile;
  if (!file || !file.ContentURL) return;

  if (state.textAbortController) {
    state.textAbortController.abort();
    state.textAbortController = null;
  }

  state.viewerMode = mode;
  els.viewerModeTabs.querySelectorAll('[data-viewer-mode]').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.viewerMode === mode);
    btn.setAttribute('aria-selected', String(btn.dataset.viewerMode === mode));
  });

  const contentUrl = file.ContentURL;
  const ctLower = (file.ContentType || '').toLowerCase();
  const withTypeOverride = (targetKind, prefix) =>
    ctLower.startsWith(prefix) ? contentUrl : `${contentUrl}?as=${targetKind}`;

  const remuxUrl = contentUrl.replace(/^\/content\//, '/remux/');
  const trackTag = file.SubtitleURL
    ? `<track kind="subtitles" label="Subtitles" src="${escapeHtml(file.SubtitleURL)}" default>`
    : '';

  if (mode === 'video' || mode === 'remux') {
    const src = mode === 'remux' ? remuxUrl : withTypeOverride('video', 'video/');
    const caption =
      mode === 'remux'
        ? `Streaming fragmented MP4 via live FFmpeg remux (${remuxUrl})`
        : `HTTP Range stream (${src})`;
    els.previewStage.innerHTML = `
      <video controls autoplay playsinline src="${escapeHtml(src)}">${trackTag}</video>
      <div class="preview-stage-caption">${escapeHtml(caption)}</div>`;
    return;
  }

  if (mode === 'image') {
    const src = withTypeOverride('image', 'image/');
    els.previewStage.innerHTML = `<img src="${escapeHtml(src)}" alt="${escapeHtml(file.Name)}" />`;
    return;
  }

  if (mode === 'audio') {
    const src = withTypeOverride('audio', 'audio/');
    els.previewStage.innerHTML = `
      <div class="card-icon-wrap type-audio" style="margin-bottom:1rem;">${fileIconSvg('audio')}</div>
      <audio controls autoplay src="${escapeHtml(src)}"></audio>
      <div class="preview-stage-caption">${escapeHtml(file.Name)}</div>`;
    return;
  }

  if (mode === 'text') {
    const src = withTypeOverride('text', 'text/');
    els.previewStage.innerHTML = `<pre class="preview-text">Loading first 64 KB via HTTP Range…</pre>`;
    const controller = new AbortController();
    state.textAbortController = controller;
    fetch(src, {
      headers: { Range: 'bytes=0-65535' },
      signal: controller.signal,
    })
      .then(async (res) => {
        if (!res.ok && res.status !== 206) throw new Error(`HTTP ${res.status}`);
        const text = await res.text();
        const truncated = parseBytes(file.SizeBytes) > 65536 ? '\n\n… [Preview truncated at 64 KB]' : '';
        els.previewStage.innerHTML = `<pre class="preview-text">${escapeHtml(text + truncated)}</pre>`;
      })
      .catch((err) => {
        if (err.name === 'AbortError') return;
        els.previewStage.innerHTML = `<div class="preview-fallback">Unable to load text preview (${escapeHtml(err.message)}).</div>`;
      });
  }
}

function renderShadowMetaSidebar(file) {
  const meta = file.Meta;
  const hasAny = meta && (
    meta.Title || meta.Description || meta.Tags?.length || meta.SHA256 ||
    meta.Artist || meta.Album || meta.Genre || meta.Track || meta.Year ||
    meta.DurationSec || meta.Width || meta.Height || meta.BitrateKbps ||
    meta.VideoCodec || meta.AudioCodec || meta.DLNAProfile
  );
  if (!hasAny) {
    els.previewShadowSection.hidden = true;
    els.previewShadowContent.innerHTML = '';
    return;
  }

  const parts = [];
  if (meta.Title) {
    parts.push(`<div class="shadow-title">${escapeHtml(meta.Title)}</div>`);
  }
  if (meta.Description) {
    parts.push(`<p class="shadow-desc">${escapeHtml(meta.Description)}</p>`);
  }
  const techChips = [];
  if (meta.Artist) techChips.push(`Artist: ${meta.Artist}`);
  if (meta.Album) techChips.push(`Album: ${meta.Album}`);
  if (meta.Track) techChips.push(`Track ${meta.Disc ? `${meta.Disc}-` : ''}${meta.Track}`);
  if (meta.Year) techChips.push(`${meta.Year}`);
  if (meta.Genre) techChips.push(meta.Genre);
  if (meta.DurationSec) {
    const tot = Math.round(meta.DurationSec);
    const mm = Math.floor(tot / 60);
    const ss = String(tot % 60).padStart(2, '0');
    techChips.push(`${mm}:${ss}`);
  }
  if (meta.Width && meta.Height) techChips.push(`${meta.Width}×${meta.Height}`);
  if (meta.VideoCodec) techChips.push(meta.VideoCodec.toUpperCase());
  if (meta.AudioCodec) techChips.push(meta.AudioCodec.toUpperCase());
  if (meta.BitrateKbps) techChips.push(`${meta.BitrateKbps} kbps`);
  if (meta.DLNAProfile) techChips.push(meta.DLNAProfile);
  if (techChips.length > 0) {
    parts.push(renderTagsHtml(techChips, 20));
  }
  if (Array.isArray(meta.Tags) && meta.Tags.length > 0) {
    parts.push(renderTagsHtml(meta.Tags, 20));
  }
  if (meta.SHA256) {
    parts.push(`
      <div class="shadow-hash-box">
        <span class="shadow-hash-label">SHA-256 Digest (click to copy)</span>
        <code class="shadow-hash-val" data-copy-text="${escapeHtml(meta.SHA256)}" title="Click to copy SHA-256">${escapeHtml(meta.SHA256)}</code>
      </div>`);
  }

  els.previewShadowContent.innerHTML = parts.join('');
  els.previewShadowSection.hidden = false;
}

function openPreviewModal(file, pushUrl = false) {
  state.activeFile = file;
  state.openDetailUrl = file.DetailURL || '';
  syncUrlState(pushUrl);

  const kind = classifyFile(file);
  els.previewTitle.textContent = file.Meta?.Title || file.Name;
  els.previewTypeBadge.textContent = kind;
  els.previewTypeBadge.className = `type-pill type-${kind}`;

  const hasSub = Boolean(file.SubtitleURL);
  els.previewCcBadge.hidden = !hasSub;

  // First-class VLC header controls
  const origin = window.location.origin;
  els.previewVlcXspfBtn.href = file.VlcURL || '#';
  els.previewVlcStreamBtn.href = file.ContentURL ? `vlc://${origin}${file.ContentURL}` : '#';

  els.previewDownloadBtn.href = file.ContentURL || '#';
  els.previewDownloadBtn.setAttribute('download', file.Name);
  els.previewDeleteBtn.hidden = state.readonly || !file.ContentURL;

  const fullPath =
    Array.isArray(file.Directories) && file.Directories.length > 0
      ? `/${file.Directories.join('/')}/${file.Name}`
      : `/${file.Name}`;

  els.previewMeta.innerHTML = `
    <div><dt>Filename</dt><dd><code>${escapeHtml(file.Name)}</code></dd></div>
    <div><dt>Archive Path</dt><dd><code>${escapeHtml(fullPath)}</code></dd></div>
    <div><dt>Size</dt><dd>${formatBytes(file.SizeBytes)} (${parseBytes(file.SizeBytes).toLocaleString()} B)</dd></div>
    <div><dt>Modified</dt><dd>${formatDate(file.ModDate)}</dd></div>
    <div><dt>Content-Type</dt><dd><code>${escapeHtml(file.ContentType || 'application/octet-stream')}</code></dd></div>
    ${hasSub ? `<div><dt>Paired Subtitles</dt><dd><a class="text-accent" href="${escapeHtml(file.SubtitleURL)}" target="_blank" rel="noopener"><code>${escapeHtml(file.SubtitleURL)}</code></a></dd></div>` : ''}`;

  renderShadowMetaSidebar(file);
  syncRemuxTabStatus();
  renderPreviewStage(defaultViewerModeFor(file));

  if (!els.previewModal.open) {
    els.previewModal.showModal();
  }
}

async function resolveDeepLinkedOpenFile() {
  const detailUrl = state.openDetailUrl;
  if (!detailUrl || !detailUrl.startsWith('/detail/')) return;

  const existing = state.files.find((f) => f.DetailURL === detailUrl);
  if (existing && !existing.IsDir) {
    openPreviewModal(existing, false);
    return;
  }

  try {
    const res = await fetch(detailUrl);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const item = await res.json();
    if (item && !item.IsDir) {
      openPreviewModal(item, false);
    }
  } catch {
    showToast('Deep-linked item was not found in Cache', true);
    state.openDetailUrl = '';
    syncUrlState(false);
  }
}

async function deleteActiveFile() {
  const file = state.activeFile;
  if (!file || !file.ContentURL || state.readonly) return;
  if (!window.confirm(`Delete "${file.Name}" from storage?`)) return;

  const headers = {};
  if (state.apiKey) {
    headers['X-API-Key'] = state.apiKey;
  }

  try {
    const res = await fetch(file.ContentURL, { method: 'DELETE', headers });
    if (res.status === 401) {
      showToast('Unauthorized (401): configure a valid X-API-Key in the top bar', true);
      return;
    }
    if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`);

    els.previewModal.close();
    showToast(`Deleted "${file.Name}" from storage`);
    showPendingSyncNotice(`Deleted "${file.Name}" from storage.`);
  } catch (err) {
    showToast(`Delete failed: ${err.message}`, true);
  }
}

// ============================================================================
// "Connect & Expose" Protocol Hub Modal
// ============================================================================

function openProtocolsModal(highlightId = '') {
  const origin = window.location.origin;
  const queryParams = buildCollectionQueryParams(false);
  const qs = queryParams.toString();
  const suffix = qs ? `?${qs}` : '';

  const folderPath = state.dirs.length ? `/${state.dirs.join('/')}/` : '/';
  const encodedWebdavDirs = state.dirs.length
    ? `${state.dirs.map((d) => encodeURIComponent(d)).join('/')}/`
    : '';
  const s3Prefix = state.dirs.length ? `${state.dirs.join('/')}/` : '';

  const xspfUrl = `${origin}/list/xspf/${suffix}`;
  const m3uUrl = `${origin}/list/m3u/${suffix}`;
  const rssUrl = `${origin}/list/rss/${suffix}`;
  const opdsUrl = `${origin}/list/opds/${suffix}`;
  const autoindexUrl = `${origin}/items${suffix}`;
  const webdavUrl = `${origin}/webdav/${encodedWebdavDirs}`;
  const s3EndpointUrl = `${origin}/s3/silo`;

  const wgetCmd = `wget -r -np -nH "${autoindexUrl}"`;
  const rcloneHttpCmd = `rclone copy --http-url "${origin}" :http:/items ./silo-mirror`;
  const awsCliCmd = `aws --endpoint-url=${origin}/s3 s3 ls s3://silo/${s3Prefix}`;

  els.protocolsScopeBanner.innerHTML = `
    <div>
      <strong>Active Scope:</strong> <code>${escapeHtml(folderPath)}</code>
      ${qs ? ` · Query: <code>?${escapeHtml(qs)}</code>` : ' · Full folder scope'}
    </div>
    <span>100% Zero-Index Memory Cache</span>`;

  const dlnaOn = Boolean(state.health?.dlna);
  const subsonicOn = Boolean(state.health?.subsonic);
  const webdavOn = Boolean(state.health?.webdav);
  const s3ApiOn = Boolean(state.health?.s3Api);

  const cards = [
    {
      id: 'dlna',
      badge: dlnaOn ? 'Active · Smart TVs' : 'Off (-dlna=true)',
      badgeClass: dlnaOn ? 'type-video' : 'type-other',
      title: 'DLNA / UPnP MediaServer (DMS-1.50)',
      desc: 'Opt-in via -dlna=true. Auto-discovered on LAN by LG webOS, Samsung Tizen, Sony Bravia, Roku, and VLC via SSDP (239.255.255.250:1900).',
      url: `${origin}/dlna/device.xml`,
      actionLabel: dlnaOn ? 'Device XML' : '',
      actionHref: dlnaOn ? `${origin}/dlna/device.xml` : '',
    },
    {
      id: 'subsonic',
      badge: subsonicOn ? 'Active · Music Apps' : 'Off (-subsonic=true)',
      badgeClass: subsonicOn ? 'type-audio' : 'type-other',
      title: 'OpenSubsonic Music Server API (/rest/)',
      desc: 'Opt-in via -subsonic=true. Enter this server root URL in Symfonium, Feishin, Supersonic, Amperfy, DSub, or Play:Sub.',
      url: origin,
      actionLabel: subsonicOn ? 'Test Ping JSON' : '',
      actionHref: subsonicOn ? `${origin}/rest/ping.view?v=1.16.1&c=silo&f=json` : '',
    },
    {
      id: 'xspf',
      badge: 'VLC Tree + Subtitles',
      badgeClass: 'type-video',
      title: 'VLC Native Tree Playlist (.xspf)',
      desc: 'Preserves full nested folder hierarchy via <vlc:node> and automatically attaches paired remote .srt/.ass/.vtt subtitles.',
      url: xspfUrl,
      actionLabel: 'Launch .xspf',
      actionHref: xspfUrl,
    },
    {
      id: 'm3u',
      badge: 'Universal Stream',
      badgeClass: 'type-audio',
      title: 'M3U8 Stream Playlist',
      desc: 'Extended #EXTM3U stream playlist with #EXTVLCOPT:sub-file directives for VLC, MPV, IINA, Infuse, and foobar2000.',
      url: m3uUrl,
      actionLabel: 'Open .m3u8',
      actionHref: m3uUrl,
    },
    {
      id: 'rss',
      badge: 'Podcast / Media Feed',
      badgeClass: 'type-folder',
      title: 'Podcast & Media RSS 2.0',
      desc: 'Standard RSS 2.0 enclosure feed populated with Shadow Metadata titles and descriptions for Apple Podcasts, Pocket Casts & Overcast.',
      url: rssUrl,
      actionLabel: 'Open RSS XML',
      actionHref: rssUrl,
    },
    {
      id: 'opds',
      badge: 'eBooks & Comics',
      badgeClass: 'type-document',
      title: 'OPDS 1.2 Acquisition Catalog',
      desc: 'Atom acquisition feed for browsing & downloading EPUB, PDF, CBZ, and CBR libraries directly inside KOReader, Panels, and Thorium.',
      url: opdsUrl,
      actionLabel: 'Open OPDS',
      actionHref: opdsUrl,
    },
    {
      id: 'webdav',
      badge: webdavOn ? 'Active · Network Mount' : 'Off (-webdav=true)',
      badgeClass: webdavOn ? 'type-image' : 'type-other',
      title: 'WebDAV Read-Only Virtual Drive',
      desc: 'Opt-in via -webdav=true. Mount directly in macOS Finder (Cmd+K), Windows Explorer, Infuse, Kodi, or VLC.',
      url: webdavUrl,
    },
    {
      id: 's3',
      badge: s3ApiOn ? 'Active · Object API' : 'Off (-s3-api=true)',
      badgeClass: s3ApiOn ? 'type-video' : 'type-other',
      title: 'S3-Compatible Endpoint',
      desc: 'Opt-in via -s3-api=true. Point AWS CLI, rclone, or a downstream Silo peer (-backend=s3) directly at this Silo instance.',
      url: s3EndpointUrl,
      snippets: [awsCliCmd],
    },
    {
      id: 'autoindex',
      badge: 'CLI Mirroring',
      badgeClass: 'type-other',
      title: 'Semantic Autoindex HTML',
      desc: 'Clean HTML anchor index engineered for high-speed recursive CLI mirroring and HTTP directory scrapers.',
      url: autoindexUrl,
      actionLabel: 'Open /items',
      actionHref: autoindexUrl,
      snippets: [wgetCmd, rcloneHttpCmd],
    },
  ];

  els.protocolsList.innerHTML = cards
    .map(
      (c) => `
      <article class="proto-card${highlightId === c.id ? ' highlighted' : ''}" id="proto-card-${c.id}">
        <div class="proto-card-head">
          <h3 class="proto-card-title">${escapeHtml(c.title)}</h3>
          <span class="type-pill ${c.badgeClass}">${escapeHtml(c.badge)}</span>
        </div>
        <p class="proto-card-desc">${escapeHtml(c.desc)}</p>
        <div class="proto-url-row">
          <input class="proto-url-input" type="text" readonly value="${escapeHtml(c.url)}" aria-label="${escapeHtml(c.title)} URL" />
          <button type="button" class="btn btn-secondary btn-compact" data-copy-text="${escapeHtml(c.url)}">Copy URL</button>
          ${
            c.actionHref
              ? `<a class="btn btn-primary btn-compact" href="${escapeHtml(c.actionHref)}" target="_blank" rel="noopener">${escapeHtml(c.actionLabel)}</a>`
              : ''
          }
        </div>
        ${
          c.snippets
            ? c.snippets
                .map(
                  (cmd) => `
                <div class="proto-cli-block">
                  <code class="proto-cli-code">${escapeHtml(cmd)}</code>
                  <button type="button" class="proto-cli-copy" data-copy-text="${escapeHtml(cmd)}">Copy CLI</button>
                </div>`
                )
                .join('')
            : ''
        }
      </article>`
    )
    .join('');

  if (!els.protocolsModal.open) {
    els.protocolsModal.showModal();
  }
  if (highlightId) {
    const targetCard = $(`proto-card-${highlightId}`);
    targetCard?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }
}

// ============================================================================
// Upload & Write-Only Inbox Modal (POST /upload/ & POST /inbox/?user=...)
// ============================================================================

function syncUploadModalTabs() {
  const archiveOk = canUploadArchive();
  const inboxOk = canUploadInbox();

  els.tabArchiveUpload.disabled = !archiveOk;
  els.tabInboxUpload.disabled = !inboxOk;

  if (state.uploadTab === 'archive' && !archiveOk && inboxOk) {
    state.uploadTab = 'inbox';
  } else if (state.uploadTab === 'inbox' && !inboxOk && archiveOk) {
    state.uploadTab = 'archive';
  }

  const isInbox = state.uploadTab === 'inbox';
  els.tabArchiveUpload.classList.toggle('active', !isInbox);
  els.tabInboxUpload.classList.toggle('active', isInbox);
  els.inboxSenderField.hidden = !isInbox;

  const senderClean = state.inboxSender.trim().replace(/[^a-zA-Z0-9._-]/g, '');
  const inboxPath = senderClean ? `/inbox/${senderClean}/` : '/inbox/';
  els.inboxTargetPreview.innerHTML = `Destination: <code>${escapeHtml(inboxPath)}</code>`;

  if (isInbox) {
    els.uploadTargetPill.textContent = inboxPath;
    els.uploadModeDescription.innerHTML = state.readonly
      ? `<strong>Write-Only Inbox Active:</strong> Main archive is in Read-Only mode, but external submissions into <code>${escapeHtml(inboxPath)}</code> are enabled.`
      : `<strong>Isolated Inbox Dropbox:</strong> Drops files directly into <code>${escapeHtml(inboxPath)}</code> via <code>POST /inbox/</code> without mixing into your current folder.`;
    els.startUploadBtn.textContent = 'Drop into Inbox';
  } else {
    const targetLabel = state.dirs.length ? `/${state.dirs.join('/')}` : 'Root (/)';
    els.uploadTargetPill.textContent = targetLabel;
    els.uploadModeDescription.innerHTML = `<strong>Archive Upload:</strong> Uploads files directly into current directory <code>${escapeHtml(targetLabel)}</code> via <code>POST /upload/</code>.`;
    els.startUploadBtn.textContent = 'Upload to Archive';
  }

  renderUploadQueue();
}

function openUploadModal(preferredTab = '') {
  if (!canIngestAny()) {
    showToast('Server is in strict Read-Only mode', true);
    return;
  }
  if (preferredTab === 'inbox' || (state.readonly && state.inbox)) {
    state.uploadTab = 'inbox';
  } else if (preferredTab === 'archive' && canUploadArchive()) {
    state.uploadTab = 'archive';
  }

  els.inboxSenderInput.value = state.inboxSender;
  els.uploadProgressWrap.hidden = true;
  els.uploadProgressBar.style.width = '0%';
  els.uploadProgressPct.textContent = '0%';
  syncUploadModalTabs();

  if (!els.uploadModal.open) {
    els.uploadModal.showModal();
  }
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
        <button type="button" class="queue-remove" data-remove-queue="${idx}" aria-label="Remove ${escapeHtml(f.name)}">✕</button>
      </li>`
    )
    .join('');
}

function uploadSingleFile(file, onProgress) {
  return new Promise((resolve, reject) => {
    const isInbox = state.uploadTab === 'inbox';
    const sender = state.inboxSender.trim();
    const endpoint = isInbox
      ? `/inbox/${sender ? `?user=${encodeURIComponent(sender)}` : ''}`
      : '/upload/';

    const xhr = new XMLHttpRequest();
    xhr.open('POST', endpoint);
    if (state.apiKey) {
      xhr.setRequestHeader('X-API-Key', state.apiKey);
    }

    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded / e.total);
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve();
      } else if (xhr.status === 401) {
        reject(new Error('401 Unauthorized — check X-API-Key in top bar'));
      } else {
        reject(new Error(`HTTP ${xhr.status}`));
      }
    };
    xhr.onerror = () => reject(new Error('Network error'));

    const fd = new FormData();
    fd.append('uploadfile', file);
    if (!isInbox) {
      for (const seg of state.dirs) {
        fd.append('dirs[]', seg);
      }
    }
    xhr.send(fd);
  });
}

async function runUploadQueue() {
  if (state.isUploading || state.uploadQueue.length === 0 || !canIngestAny()) return;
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

    const destText =
      state.uploadTab === 'inbox'
        ? `into /inbox/${state.inboxSender.trim() ? `${state.inboxSender.trim()}/` : ''}`
        : `to ${state.dirs.length ? `/${state.dirs.join('/')}` : 'Root'}`;

    showToast(`Uploaded ${total} ${total === 1 ? 'file' : 'files'} ${destText}. Indexed on next background sync.`);
    showPendingSyncNotice(`Uploaded ${total} ${total === 1 ? 'file' : 'files'} ${destText}.`);
  } catch (err) {
    showToast(`Upload failed: ${err.message}`, true);
  } finally {
    state.isUploading = false;
    renderUploadQueue();
  }
}

// ============================================================================
// Mobile Sidebar Drawer & Container-Delegated Event Binding
// ============================================================================

function setSidebarOpen(open) {
  els.sidebar.classList.toggle('open', open);
  els.sidebarBackdrop.classList.toggle('open', open);
}

function bindEvents() {
  // Theme & View Mode
  els.themeToggleBtn.addEventListener('click', () => {
    applyTheme(state.theme === 'dark' ? 'light' : 'dark');
  });
  els.gridViewBtn.addEventListener('click', () => applyView('grid'));
  els.tableViewBtn.addEventListener('click', () => applyView('table'));

  // Mobile Drawer
  els.mobileMenuBtn.addEventListener('click', () => setSidebarOpen(true));
  els.closeSidebarBtn.addEventListener('click', () => setSidebarOpen(false));
  els.sidebarBackdrop.addEventListener('click', () => setSidebarOpen(false));

  // Brand Home Reset
  els.brandHome.addEventListener('click', (e) => {
    e.preventDefault();
    state.dirs = [];
    state.filter = '';
    state.typeahead = false;
    state.exclude = '';
    state.type = 'all';
    state.page = 1;
    state.openDetailUrl = '';
    syncControlsFromState();
    renderFolderTree();
    syncUrlState(true);
    fetchFiles();
  });

  // Sidebar Media Type Delegation
  els.typeNav.addEventListener('click', (e) => {
    const btn = e.target.closest('.nav-item[data-type]');
    if (!btn) return;
    state.type = btn.dataset.type;
    state.page = 1;
    syncControlsFromState();
    setSidebarOpen(false);
    syncUrlState(true);
    fetchFiles();
  });

  // Expand / Collapse All Tree Folders
  els.treeToggleAllBtn.addEventListener('click', () => {
    state.expandAll = !state.expandAll;
    if (!state.expandAll) {
      state.expandedPaths = new Set(['']);
      expandAncestorsOf(state.dirs);
    }
    els.treeToggleAllBtn.textContent = state.expandAll ? 'Collapse' : 'Expand';
    renderFolderTree();
  });

  // Collapsible Folder Tree Delegation (zero per-node listeners)
  els.folderTree.addEventListener('click', (e) => {
    const toggleBtn = e.target.closest('[data-tree-toggle]');
    if (toggleBtn) {
      const key = toggleBtn.dataset.treeToggle;
      if (state.expandAll) {
        state.expandAll = false;
        els.treeToggleAllBtn.textContent = 'Expand';
      }
      if (state.expandedPaths.has(key)) {
        state.expandedPaths.delete(key);
      } else {
        state.expandedPaths.add(key);
      }
      renderFolderTree();
      return;
    }

    const navBtn = e.target.closest('[data-tree-path]');
    if (navBtn) {
      const nextDirs = decodePathKey(navBtn.dataset.treePath);
      setSidebarOpen(false);
      navigateToDirs(nextDirs, true);
    }
  });

  // Sidebar Quick-Action Protocol Pills Delegation
  els.sidebarProtocolPills.addEventListener('click', (e) => {
    const pill = e.target.closest('[data-open-proto]');
    if (!pill) return;
    setSidebarOpen(false);
    openProtocolsModal(pill.dataset.openProto);
  });

  // Breadcrumbs Delegation
  els.breadcrumbs.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-crumb]');
    if (!btn || btn.classList.contains('current')) return;
    const idx = Number(btn.dataset.crumb);
    const nextDirs = idx < 0 ? [] : state.dirs.slice(0, idx + 1);
    navigateToDirs(nextDirs, true);
  });

  // Active Filter Pills Delegation
  els.activeFiltersBar.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-clear-filter]');
    if (!btn) return;
    const spec = btn.dataset.clearFilter;
    if (spec === 'all') {
      state.filter = '';
      state.typeahead = false;
      state.exclude = '';
      state.type = 'all';
    } else if (spec === 'filter') {
      state.filter = '';
    } else if (spec === 'typeahead') {
      state.typeahead = false;
    } else if (spec === 'type') {
      state.type = 'all';
    } else if (spec.startsWith('exclude:')) {
      const term = spec.slice('exclude:'.length);
      state.exclude = parseExcludeTerms(state.exclude)
        .filter((x) => x !== term)
        .join(', ');
    }
    state.page = 1;
    syncControlsFromState();
    syncUrlState(true);
    fetchFiles();
  });

  // Query Engine: Search Input + Prefix/Typeahead + Exclude Popover
  let searchTimer;
  els.searchInput.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      state.filter = els.searchInput.value;
      state.page = 1;
      syncUrlState(false);
      fetchFiles();
    }, 180);
  });

  els.typeaheadToggleBtn.addEventListener('click', () => {
    state.typeahead = !state.typeahead;
    state.page = 1;
    syncControlsFromState();
    syncUrlState(false);
    fetchFiles();
  });

  els.excludeToggleBtn.addEventListener('click', () => {
    const nextOpen = els.excludePopover.hidden;
    els.excludePopover.hidden = !nextOpen;
    els.excludeToggleBtn.setAttribute('aria-expanded', String(nextOpen));
    if (nextOpen) els.excludeInput.focus();
  });

  let excludeTimer;
  els.excludeInput.addEventListener('input', () => {
    clearTimeout(excludeTimer);
    excludeTimer = setTimeout(() => {
      state.exclude = els.excludeInput.value;
      state.page = 1;
      els.excludeActiveDot.hidden = parseExcludeTerms(state.exclude).length === 0;
      syncUrlState(false);
      fetchFiles();
    }, 220);
  });

  els.clearExcludeBtn.addEventListener('click', () => {
    state.exclude = '';
    state.page = 1;
    syncControlsFromState();
    syncUrlState(false);
    fetchFiles();
  });

  document.addEventListener('click', (e) => {
    if (!els.excludePopover.hidden && !e.target.closest('.exclude-wrap')) {
      els.excludePopover.hidden = true;
      els.excludeToggleBtn.setAttribute('aria-expanded', 'false');
    }

    const closeBtn = e.target.closest('[data-close-modal]');
    if (closeBtn) {
      closeBtn.closest('dialog')?.close();
    }
  });

  // Sort & Pagination
  els.sortSelect.addEventListener('change', () => {
    state.orderby = els.sortSelect.value;
    state.page = 1;
    syncUrlState(false);
    fetchFiles();
  });

  els.prevPageBtn.addEventListener('click', () => {
    if (state.page <= 1) return;
    state.page -= 1;
    syncUrlState(true);
    fetchFiles();
    window.scrollTo({ top: 0, behavior: 'smooth' });
  });

  els.nextPageBtn.addEventListener('click', () => {
    const totalPages = Math.max(1, Math.ceil(state.totalItems / state.pageSize));
    if (state.page >= totalPages) return;
    state.page += 1;
    syncUrlState(true);
    fetchFiles();
    window.scrollTo({ top: 0, behavior: 'smooth' });
  });

  // Share View & Protocol Hub Open
  els.shareViewBtn.addEventListener('click', () => {
    syncUrlState(false);
    copyTextToClipboard(window.location.href, 'Shareable view URL copied to clipboard');
  });

  els.openProtocolsBtn.addEventListener('click', () => openProtocolsModal(''));

  els.dismissSyncBannerBtn.addEventListener('click', () => {
    els.pendingSyncBanner.hidden = true;
  });

  // File Container Delegation (Cards, Rows, Empty State Buttons)
  els.fileContainer.addEventListener('click', (e) => {
    if (e.target.closest('[data-stop-row]')) return;
    if (e.target.closest('[data-clear-all]')) {
      state.filter = '';
      state.typeahead = false;
      state.exclude = '';
      state.type = 'all';
      state.page = 1;
      syncControlsFromState();
      syncUrlState(true);
      fetchFiles();
      return;
    }
    if (e.target.closest('[data-open-upload]')) {
      openUploadModal();
      return;
    }
    if (e.target.closest('[data-retry-fetch]')) {
      fetchFiles();
      return;
    }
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

  // Preview Modal Delegation & Actions
  els.viewerModeTabs.addEventListener('click', (e) => {
    const tab = e.target.closest('[data-viewer-mode]');
    if (!tab || tab.disabled) return;
    renderPreviewStage(tab.dataset.viewerMode);
  });

  els.previewShadowContent.addEventListener('click', (e) => {
    const copyEl = e.target.closest('[data-copy-text]');
    if (copyEl) {
      copyTextToClipboard(copyEl.dataset.copyText, 'SHA-256 hash copied');
    }
  });

  els.previewDeepLinkBtn.addEventListener('click', () => {
    if (!state.activeFile) return;
    const params = buildViewSearchParams(state.activeFile.DetailURL || '');
    const url = `${window.location.origin}${window.location.pathname}?${params.toString()}`;
    copyTextToClipboard(url, 'Item deep-link copied to clipboard');
  });

  els.previewCopyBtn.addEventListener('click', () => {
    if (!state.activeFile) return;
    const absUrl = new URL(state.activeFile.ContentURL || '', window.location.origin).href;
    copyTextToClipboard(absUrl, 'Direct file URL copied to clipboard');
  });

  els.previewDeleteBtn.addEventListener('click', deleteActiveFile);

  els.previewModal.addEventListener('close', () => {
    if (state.textAbortController) {
      state.textAbortController.abort();
      state.textAbortController = null;
    }
    els.previewStage.innerHTML = '';
    state.activeFile = null;
    if (state.openDetailUrl) {
      state.openDetailUrl = '';
      syncUrlState(false);
    }
  });

  // Protocol Hub Copy Delegation
  els.protocolsList.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-copy-text]');
    if (!btn) return;
    copyTextToClipboard(btn.dataset.copyText, 'Copied to clipboard');
  });

  // Upload & Write-Only Inbox Modal Delegation
  els.openUploadBtn.addEventListener('click', () => openUploadModal());

  els.uploadModeTabs.addEventListener('click', (e) => {
    const tab = e.target.closest('[data-upload-tab]');
    if (!tab || tab.disabled) return;
    state.uploadTab = tab.dataset.uploadTab;
    syncUploadModalTabs();
  });

  els.inboxSenderInput.addEventListener('input', () => {
    state.inboxSender = els.inboxSenderInput.value;
    localStorage.setItem('silo_modern_inbox_sender', state.inboxSender);
    syncUploadModalTabs();
  });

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

  // API Key Modal
  els.apiKeyBtn.addEventListener('click', () => {
    els.apiKeyInput.value = state.apiKey;
    els.apiKeyModal.showModal();
    els.apiKeyInput.focus();
  });

  els.saveApiKeyBtn.addEventListener('click', () => {
    state.apiKey = els.apiKeyInput.value.trim();
    if (state.apiKey) {
      localStorage.setItem('silo_modern_apikey', state.apiKey);
      showToast('X-API-Key saved in browser');
    } else {
      localStorage.removeItem('silo_modern_apikey');
      showToast('X-API-Key cleared');
    }
    updateApiKeyIndicator();
    els.apiKeyModal.close();
  });

  els.clearApiKeyBtn.addEventListener('click', () => {
    state.apiKey = '';
    els.apiKeyInput.value = '';
    localStorage.removeItem('silo_modern_apikey');
    updateApiKeyIndicator();
    els.apiKeyModal.close();
    showToast('X-API-Key cleared');
  });

  // Backdrop Click Close on Dialogs
  [els.previewModal, els.protocolsModal, els.uploadModal, els.apiKeyModal].forEach((dlg) => {
    dlg.addEventListener('click', (e) => {
      if (e.target === dlg) dlg.close();
    });
  });

  // Full-Window Drag & Drop
  let dragDepth = 0;
  window.addEventListener('dragenter', (e) => {
    if (!canIngestAny() || !e.dataTransfer?.types?.includes('Files')) return;
    if (els.uploadModal.open) return;
    dragDepth += 1;
    els.dropOverlayTarget.textContent = state.readonly && state.inbox
      ? 'Files will be dropped into /inbox/'
      : state.dirs.length
        ? `Files will be uploaded to /${state.dirs.join('/')}`
        : 'Files will be uploaded to Root (/)';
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

  // Browser Back/Forward Navigation
  window.addEventListener('popstate', async () => {
    readStateFromUrl();
    renderFolderTree();
    await fetchFiles();
    if (state.openDetailUrl) {
      await resolveDeepLinkedOpenFile();
    } else if (els.previewModal.open) {
      els.previewModal.close();
    }
  });

  // Keyboard Shortcut ('/' focuses search input)
  window.addEventListener('keydown', (e) => {
    const tag = document.activeElement?.tagName;
    if (e.key === '/' && tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT') {
      e.preventDefault();
      els.searchInput.focus();
    }
  });
}

// ============================================================================
// Bootstrap
// ============================================================================

async function init() {
  applyTheme(state.theme);
  els.gridViewBtn.classList.toggle('active', state.view === 'grid');
  els.tableViewBtn.classList.toggle('active', state.view === 'table');
  updateApiKeyIndicator();

  readStateFromUrl();
  bindEvents();

  await Promise.all([fetchHealth(), fetchTree(), fetchFiles()]);

  if (state.openDetailUrl) {
    await resolveDeepLinkedOpenFile();
  }

  // Passive read-only Cache cycle polling every 10s (no manual resync/reset buttons)
  setInterval(pollCyclePassively, CYCLE_POLL_MS);
}

init();
