// Silo Browser Web UI (/modern/) — Granary Amber Design System (Zero-dependency ES Module)
// Source of truth: design/DESIGN.md §1 & §6.
// Strictly respects Silo's zero-syscall Snapshot Cache architecture & all E2E DOM contracts.

const PAGE_SIZE = 100;
const CYCLE_POLL_MS = 10000;

function detectInitialTheme() {
  const params = new URLSearchParams(window.location.search);
  const urlTheme = params.get('theme');
  if (urlTheme === 'light' || urlTheme === 'dark') return urlTheme;
  try {
    const saved = localStorage.getItem('silo_modern_theme');
    if (saved === 'light' || saved === 'dark') return saved;
  } catch {}
  return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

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

  view: (() => {
    try {
      return localStorage.getItem('silo_modern_view') || 'grid';
    } catch {
      return 'grid';
    }
  })(),
  theme: detectInitialTheme(),
  apiKey: (() => {
    try {
      return localStorage.getItem('silo_modern_apikey') || '';
    } catch {
      return '';
    }
  })(),
  inboxSender: (() => {
    try {
      return localStorage.getItem('silo_modern_inbox_sender') || '';
    } catch {
      return '';
    }
  })(),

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

  // Drawer & Upload state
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

  // Telemetry & Footer
  footerConnWrap: $('footerConnWrap'),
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
  prefixModeCheck: $('prefixModeCheck'),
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

  // Preview Drawer (<dialog id="previewModal">)
  previewModal: $('previewModal'),
  previewSubTitle: $('previewSubTitle'),
  previewTypeBadge: $('previewTypeBadge'),
  previewCcBadge: $('previewCcBadge'),
  previewTitle: $('previewTitle'),
  previewVlcXspfBtn: $('previewVlcXspfBtn'),
  previewVlcStreamBtn: $('previewVlcStreamBtn'),
  previewRemuxBtn: $('previewRemuxBtn'),
  previewRemuxBtnLabel: $('previewRemuxBtnLabel'),
  viewerModeBar: $('viewerModeBar'),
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
  return `${val >= 100 || i === 0 ? Math.round(val) : val.toFixed(1).replace(/\.0$/, '')} ${units[i]}`;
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
  if (!Number.isFinite(ms) || ms <= 86400000) return '—';
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '—';
  return new Intl.DateTimeFormat('en-GB', {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  }).format(d);
}

function formatDuration(sec) {
  const tot = Math.round(Number(sec || 0));
  if (!Number.isFinite(tot) || tot <= 0) return '';
  const h = Math.floor(tot / 3600);
  const m = Math.floor((tot % 3600) / 60);
  const s = String(tot % 60).padStart(2, '0');
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${s}`;
  }
  return `${m}:${s}`;
}

function classifyFile(file) {
  if (file.IsDir) return 'folder';
  const ct = (file.ContentType || '').toLowerCase();
  const name = (file.Name || '').toLowerCase();
  if (ct.startsWith('image/') || /\.(jpg|jpeg|png|gif|webp|avif|bmp|svg)$/.test(name)) return 'image';
  if (ct.startsWith('video/') || /\.(mp4|mkv|webm|mov|avi|m4v)$/.test(name)) return 'video';
  if (ct.startsWith('audio/') || /\.(mp3|flac|m4a|ogg|opus|wav|aac)$/.test(name)) return 'audio';
  if (
    ct.startsWith('text/') ||
    ct.includes('pdf') ||
    ct.includes('epub') ||
    ct.includes('comicbook') ||
    ct.includes('json') ||
    ct.includes('xml') ||
    ct.includes('document') ||
    ct.includes('msword') ||
    ct.includes('spreadsheet') ||
    /\.(pdf|epub|cbz|cbr|mobi|md|txt|doc|docx)$/.test(name)
  ) {
    return 'document';
  }
  return 'other';
}

function kindLabelFor(kind) {
  switch (kind) {
    case 'folder': return 'FOLDER';
    case 'video': return 'VIDEO';
    case 'audio': return 'AUDIO';
    case 'image': return 'IMAGE';
    case 'document': return 'DOCUMENT';
    default: return 'FILE';
  }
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
      return `<svg viewBox="0 0 24 24" fill="currentColor"><rect x="2" y="5" width="14" height="14" rx="2.4"/><path d="M17.5 9.6l4.5-2.6v10l-4.5-2.6V9.6z"/></svg>`;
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
  setTimeout(() => toast.remove(), 3500);
}

async function copyTextToClipboard(text, label = 'Copied to clipboard') {
  try {
    await navigator.clipboard.writeText(text);
    showToast(label);
  } catch {
    const ta = document.createElement('textarea');
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try {
      document.execCommand('copy');
      showToast(label);
    } catch {
      showToast('Clipboard access unavailable', true);
    }
    ta.remove();
  }
}

function showPendingSyncNotice(reason) {
  els.pendingSyncText.textContent = `${reason} Silo's Snapshot cache is strictly read-only to HTTP requests — changes appear automatically on the next background sync cycle.`;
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
  els.searchInput.placeholder = state.typeahead ? 'Prefix match…' : 'Search files';
  els.typeaheadToggleBtn.setAttribute('aria-pressed', String(state.typeahead));
  if (els.prefixModeCheck) {
    els.prefixModeCheck.checked = state.typeahead;
  }

  els.excludeInput.value = state.exclude;
  els.excludeActiveDot.hidden = parseExcludeTerms(state.exclude).length === 0 && !state.typeahead;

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

function applyTheme(theme, persist = true) {
  state.theme = theme;
  document.documentElement.setAttribute('data-theme', theme);
  if (persist) {
    try {
      localStorage.setItem('silo_modern_theme', theme);
    } catch {}
  }
}

function applyView(view) {
  state.view = view;
  try {
    localStorage.setItem('silo_modern_view', view);
  } catch {}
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

    const ok = data.status === 'ok';
    els.healthBadge.textContent = ok ? 'Connected' : 'Disconnected';
    els.footerConnWrap?.classList.toggle('is-offline', !ok);

    const backendLabel = state.backend === 's3' ? 'S3 Cache' : 'Local FS';
    els.backendBadge.textContent = backendLabel;
    els.topBackendText.textContent = backendLabel;

    // Read-only badge in sidebar footer when -readonly
    els.accessModeBadge.textContent = 'Read-only';
    els.accessModeBadge.hidden = !state.readonly;

    els.inboxBadge.hidden = !state.inbox;
    const dlnaEl = $('dlnaBadge');
    if (dlnaEl) dlnaEl.hidden = !data.dlna;
    els.remuxBadge.textContent = state.remux ? 'FFmpeg Remux' : 'FFmpeg Off';

    els.healthItems.textContent = Number(data.items ?? 0).toLocaleString();
    if (data.lastCycle !== undefined) {
      updateCycleDisplay(data.lastCycle);
    }

    // Upload / Inbox CTA rule (§6): hidden when uploads and inbox are both disabled (-readonly && !inbox)
    els.uploadCtaWrap.hidden = !canIngestAny();
    if (state.readonly && state.inbox) {
      els.openUploadBtnLabel.textContent = 'Drop to Inbox';
    } else {
      els.openUploadBtnLabel.textContent = 'Upload / Inbox';
    }

    els.previewDeleteBtn.hidden = state.readonly || !state.activeFile?.ContentURL;
    syncRemuxTabStatus();
  } catch {
    els.healthBadge.textContent = 'Disconnected';
    els.footerConnWrap?.classList.add('is-offline');
  }
}

async function pollCyclePassively() {
  try {
    const res = await fetch('/cycle/');
    if (!res.ok) return;
    const raw = await res.json();
    const cycleStr = String(raw ?? '');

    els.syncPulseDot.classList.add('pulse');
    setTimeout(() => els.syncPulseDot.classList.remove('pulse'), 400);

    const prev = state.lastCycle;
    if (cycleStr && prev !== null && cycleStr !== prev) {
      updateCycleDisplay(cycleStr);
      els.pendingSyncBanner.hidden = true;
      await Promise.all([fetchHealth(), fetchTree(), fetchFiles()]);
      showToast('Snapshot sync cycle updated');
    } else if (cycleStr && prev === null) {
      updateCycleDisplay(cycleStr);
    }
  } catch {
    // Passive poll ignores transient blips
  }
}

// ============================================================================
// Collapsible Nested Folders Tree (GET /list/group/)
// ============================================================================

async function fetchTree() {
  try {
    const res = await fetch('/list/group/');
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    state.treeRoot = await res.json();
    renderFolderTree();
    updateSidebarCountsFromTree();
  } catch {
    els.folderTree.innerHTML = `<div class="folder-empty">Unable to load folders</div>`;
  }
}

function countDirectItemsInDirNode(node) {
  if (!node || !Array.isArray(node.Grouped)) return 0;
  return node.Grouped.length;
}

function getFolderItemCountByPath(segs) {
  if (!state.treeRoot) return null;
  const node = findSubtreeNode(state.treeRoot, segs);
  if (!node || !Array.isArray(node.Grouped)) return null;
  return node.Grouped.length;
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

  if (rootDirs.length === 0) {
    els.folderTree.innerHTML = `<div class="folder-empty">No subfolders</div>`;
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
        const directCount = countDirectItemsInDirNode(node);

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
                ${directCount > 0 ? `<span class="tree-count">${directCount}</span>` : ''}
              </button>
            </div>
            ${childrenHtml}
          </div>`;
      })
      .join('');

  els.folderTree.innerHTML = renderBranch(rootDirs);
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
        <h3>Unable to query Silo Snapshot</h3>
        <p>${escapeHtml(err.message)}</p>
        <button type="button" class="btn btn-outline" data-retry-fetch>Try Again</button>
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

function typeFilterLabel(type) {
  switch (type) {
    case 'video': return 'Videos';
    case 'audio': return 'Audio';
    case 'image': return 'Images';
    case 'document': return 'Documents';
    default: return 'All Items';
  }
}

function renderBreadcrumbs() {
  const crumbs = [];
  const hasDirs = state.dirs.length > 0;
  const hasTypeFilter = state.type !== 'all';

  crumbs.push(
    `<button type="button" class="crumb-btn${!hasDirs && !hasTypeFilter ? '' : ''}" data-crumb="-1">Media</button>`
  );

  if (!hasDirs) {
    crumbs.push(`<span class="crumb-sep">›</span>`);
    crumbs.push(
      `<span class="crumb-btn current">${escapeHtml(typeFilterLabel(state.type))}</span>`
    );
  } else {
    state.dirs.forEach((seg, idx) => {
      const isLast = idx === state.dirs.length - 1 && !hasTypeFilter;
      crumbs.push(`<span class="crumb-sep">›</span>`);
      crumbs.push(
        `<button type="button" class="crumb-btn${isLast ? ' current' : ''}" data-crumb="${idx}">${escapeHtml(seg)}</button>`
      );
    });
    if (hasTypeFilter) {
      crumbs.push(`<span class="crumb-sep">›</span>`);
      crumbs.push(`<span class="crumb-btn current">${escapeHtml(typeFilterLabel(state.type))}</span>`);
    }
  }
  els.breadcrumbs.innerHTML = crumbs.join('');
}

function renderActiveFilterPills() {
  const pills = [];
  if (state.filter.trim()) {
    pills.push(`
      <span class="filter-pill">
        <span>${state.typeahead ? 'prefix' : 'search'}: <strong>${escapeHtml(state.filter.trim())}</strong></span>
        <button type="button" data-clear-filter="filter" aria-label="Clear search filter">✕</button>
      </span>`);
  } else if (state.typeahead) {
    pills.push(`
      <span class="filter-pill">
        <span>Prefix match active</span>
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

  if (pills.length === 0) {
    els.activeFiltersBar.hidden = true;
    els.activeFiltersBar.innerHTML = '';
    return;
  }

  pills.push(`<button type="button" class="section-mini-btn" data-clear-filter="all">Clear filters</button>`);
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

  els.paginationMeta.textContent = `Showing ${startIdx.toLocaleString()}–${endIdx.toLocaleString()} of ${total.toLocaleString()}`;
  els.pageIndicator.textContent = `Page ${state.page} of ${totalPages}`;
  els.prevPageBtn.disabled = state.page <= 1;
  els.nextPageBtn.disabled = state.page >= totalPages;
  els.paginationBar.hidden = totalPages <= 1 && state.page === 1;
}

// ============================================================================
// Card & Table ShadowMeta Chip Builder
// ============================================================================

function primaryShadowChipFor(file, kind) {
  if (file.IsDir) {
    const segs = [...(file.Directories || []), file.Name];
    const cnt = getFolderItemCountByPath(segs);
    if (cnt !== null) {
      return `${cnt} ${cnt === 1 ? 'item' : 'items'}`;
    }
    return 'Folder';
  }
  const meta = file.Meta;
  const parts = [];
  if (meta) {
    if (meta.Width && meta.Height) {
      parts.push(`${meta.Width}×${meta.Height}`);
    }
    if (meta.DurationSec) {
      const dur = formatDuration(meta.DurationSec);
      if (dur) parts.push(dur);
    }
    if (meta.VideoCodec) {
      parts.push(meta.VideoCodec.toUpperCase());
    } else if (meta.AudioCodec && kind === 'audio') {
      parts.push(meta.AudioCodec.toUpperCase());
    }
    if (parts.length === 0 && Array.isArray(meta.Tags) && meta.Tags.length > 0) {
      return String(meta.Tags[0]);
    }
  }
  if (parts.length > 0) {
    return parts.slice(0, 3).join(' · ');
  }
  const extMatch = /\.([a-z0-9]{2,5})$/i.exec(file.Name || '');
  return extMatch ? extMatch[1].toUpperCase() : kindLabelFor(kind);
}

function relativeSubpathLabel(file) {
  const itemDirs = Array.isArray(file.Directories) ? file.Directories : [];
  if (itemDirs.length <= state.dirs.length) return '';
  const startsWithCurrent = state.dirs.every((seg, i) => itemDirs[i] === seg);
  const rel = startsWithCurrent ? itemDirs.slice(state.dirs.length) : itemDirs;
  return rel.length ? `${rel.join('/')}/` : '';
}

function isFileSelected(file) {
  if (!state.activeFile) return false;
  if (file.DetailURL && state.activeFile.DetailURL) {
    return file.DetailURL === state.activeFile.DetailURL;
  }
  return file.Name === state.activeFile.Name && JSON.stringify(file.Directories) === JSON.stringify(state.activeFile.Directories);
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
        <h3>${isFiltered ? 'No matching files' : 'This folder is empty'}</h3>
        <p>${
          isFiltered
            ? 'Adjust your search query, exclusions, or Media Library filter.'
            : canIngestAny()
              ? 'Drag and drop files here or click Upload / Inbox in the sidebar.'
              : 'No indexed files exist in this folder.'
        }</p>
        ${
          isFiltered
            ? `<button type="button" class="btn btn-outline" data-clear-all>Clear Filters</button>`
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
    const hasCover = Boolean(file.CoverArtURL) && (kind === 'video' || kind === 'audio');
    const thumbUrl = isImg ? file.ContentURL : hasCover ? file.CoverArtURL : '';

    // Never leak .cover.jpg filename in DOM text/attributes — use /rest/getCoverArt or ContentURL only if safe!
    const safeThumbUrl = thumbUrl && !thumbUrl.includes('.cover.jpg') ? thumbUrl : isImg ? file.ContentURL : '';

    const thumbHtml = safeThumbUrl
      ? `<img src="${escapeHtml(safeThumbUrl)}" alt="" loading="lazy" />
         <span class="card-thumb-badge">${kindLabelFor(kind)}</span>`
      : `<div class="card-icon-wrap type-${kind}">${fileIconSvg(kind)}</div>`;

    const hasSub = Boolean(file.SubtitleURL);
    const selected = isFileSelected(file);
    const meta = file.Meta || null;
    const displayName = meta?.Title ? meta.Title : file.Name;
    const dateStr = formatDate(file.ModDate);
    const metaLine = file.IsDir
      ? (dateStr !== '—' ? dateStr : 'Folder')
      : `${formatBytes(file.SizeBytes)}${dateStr !== '—' ? ` · ${dateStr}` : ''}`;
    const chip = primaryShadowChipFor(file, kind);

    return `
      <article class="file-card${selected ? ' is-selected' : ''}" data-idx="${idx}" tabindex="0">
        <div class="card-thumb${safeThumbUrl ? ' has-photo-thumb' : ''}">
          ${thumbHtml}
          ${hasSub ? `<span class="card-cc-badge" title="Auto-paired WebVTT subtitles">CC</span>` : ''}
        </div>
        <div class="card-body">
          ${!safeThumbUrl ? `<div class="card-type-label">${kindLabelFor(kind)}</div>` : ''}
          <div class="card-name" title="${escapeHtml(displayName)}">${escapeHtml(displayName)}</div>
          <div class="card-meta-line">${escapeHtml(metaLine)}</div>
          ${chip ? `<div class="card-chip-row"><span class="meta-chip">${escapeHtml(chip)}</span></div>` : ''}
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
    const displayName = meta?.Title ? meta.Title : file.Name;
    const subpath = relativeSubpathLabel(file);
    const hasSub = Boolean(file.SubtitleURL);
    const chip = primaryShadowChipFor(file, kind);
    const selected = isFileSelected(file);

    return `
      <tr class="${selected ? 'is-selected' : ''}" data-idx="${idx}" tabindex="0">
        <td>
          <div class="table-name-cell">
            ${thumb}
            <div class="table-title-stack">
              <div class="table-title-row">
                <span class="table-filename" title="${escapeHtml(displayName)}">${escapeHtml(displayName)}</span>
                ${hasSub ? `<span class="cc-pill" title="Auto-paired WebVTT subtitles">CC</span>` : ''}
              </div>
              ${subpath ? `<span class="table-subpath">${escapeHtml(subpath)}</span>` : ''}
            </div>
          </div>
        </td>
        <td class="table-kind">${escapeHtml(kind === 'other' ? 'File' : kind)}</td>
        <td class="table-num">${file.IsDir ? '—' : escapeHtml(formatBytes(file.SizeBytes))}</td>
        <td class="table-num">${escapeHtml(formatDate(file.ModDate))}</td>
        <td>${chip ? `<span class="meta-chip">${escapeHtml(chip)}</span>` : '—'}</td>
      </tr>`;
  });

  els.fileContainer.innerHTML = `
    <div class="file-table-wrap">
      <table class="file-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Kind</th>
            <th>Size</th>
            <th>Modified</th>
            <th>Meta</th>
          </tr>
        </thead>
        <tbody>${rows.join('')}</tbody>
      </table>
    </div>`;
}

// ============================================================================
// Navigation & Right Preview / Player Drawer (<dialog id="previewModal">)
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
  return 'doc';
}

function syncRemuxTabStatus() {
  els.viewerRemuxTab.disabled = !state.remux;
  els.viewerRemuxBadge.classList.toggle('live', state.remux);
  els.viewerRemuxBadge.textContent = state.remux ? 'Live' : 'Off';

  const file = state.activeFile;
  const kind = file ? classifyFile(file) : '';
  if (els.previewRemuxBtn) {
    els.previewRemuxBtn.hidden = !(state.remux && kind === 'video');
    if (els.previewRemuxBtnLabel) {
      els.previewRemuxBtnLabel.textContent = state.viewerMode === 'remux' ? 'Direct Stream' : 'Remux MP4';
    }
  }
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
  syncRemuxTabStatus();

  const contentUrl = file.ContentURL;
  const ctLower = (file.ContentType || '').toLowerCase();
  const withTypeOverride = (targetKind, prefix) =>
    ctLower.startsWith(prefix) ? contentUrl : `${contentUrl}?as=${targetKind}`;

  const remuxUrl = contentUrl.replace(/^\/content\//, '/remux/');
  const trackTag = file.SubtitleURL
    ? `<track kind="subtitles" label="Subtitles" src="${escapeHtml(file.SubtitleURL)}" default>`
    : '';

  els.previewStage.classList.remove('is-doc-stage', 'is-audio-stage');

  if (mode === 'video' || mode === 'remux') {
    const src = mode === 'remux' ? remuxUrl : withTypeOverride('video', 'video/');
    els.previewStage.innerHTML = `<video controls autoplay playsinline src="${escapeHtml(src)}">${trackTag}</video>`;
    return;
  }

  if (mode === 'image') {
    const src = withTypeOverride('image', 'image/');
    els.previewStage.innerHTML = `<img src="${escapeHtml(src)}" alt="${escapeHtml(file.Name)}" />`;
    return;
  }

  if (mode === 'audio') {
    const src = withTypeOverride('audio', 'audio/');
    els.previewStage.classList.add('is-audio-stage');
    els.previewStage.innerHTML = `
      <div class="card-icon-wrap type-audio" style="margin-bottom:12px;">${fileIconSvg('audio')}</div>
      <audio controls autoplay src="${escapeHtml(src)}"></audio>`;
    return;
  }

  if (mode === 'text') {
    els.previewStage.classList.add('is-doc-stage');
    const src = withTypeOverride('text', 'text/');
    els.previewStage.innerHTML = `<pre class="preview-text">Loading preview…</pre>`;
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
        els.previewStage.innerHTML = `<div class="card-icon-wrap type-document">${fileIconSvg('document')}</div>`;
      });
    return;
  }

  // Fallback document / archive icon preview
  const kind = classifyFile(file);
  els.previewStage.classList.add('is-doc-stage');
  els.previewStage.innerHTML = `<div class="card-icon-wrap type-${kind}">${fileIconSvg(kind)}</div>`;
}

function renderTagsHtml(tags, max = 12) {
  if (!Array.isArray(tags) || tags.length === 0) return '';
  const shown = tags
    .slice(0, max)
    .map((t) => `<span class="tag-pill">${escapeHtml(t)}</span>`)
    .join('');
  return `<div class="meta-tags">${shown}</div>`;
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
  const techChips = [];
  if (meta.Width && meta.Height) techChips.push(`${meta.Width}×${meta.Height}`);
  if (meta.VideoCodec) techChips.push(meta.VideoCodec.toUpperCase());
  if (meta.AudioCodec) techChips.push(meta.AudioCodec.toUpperCase());
  if (meta.DurationSec) {
    const dur = formatDuration(meta.DurationSec);
    if (dur) techChips.push(dur);
  }
  if (file.SizeBytes) techChips.push(formatBytes(file.SizeBytes));
  if (meta.BitrateKbps) techChips.push(`${meta.BitrateKbps} kbps`);
  if (meta.Artist) techChips.push(meta.Artist);
  if (meta.Album) techChips.push(meta.Album);
  if (meta.Year) techChips.push(`${meta.Year}`);

  if (techChips.length > 0) {
    parts.push(renderTagsHtml(techChips, 12));
  }
  if (meta.Description) {
    parts.push(`<p class="shadow-desc">${escapeHtml(meta.Description)}</p>`);
  }
  if (Array.isArray(meta.Tags) && meta.Tags.length > 0) {
    parts.push(renderTagsHtml(meta.Tags, 10));
  }
  if (meta.SHA256) {
    parts.push(`
      <div class="shadow-hash-box">
        <span class="shadow-hash-label">SHA-256</span>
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
  if (els.previewSubTitle) {
    els.previewSubTitle.textContent = file.Name;
  }
  els.previewTypeBadge.textContent = kind;
  els.previewTypeBadge.className = `type-pill type-${kind}`;

  const hasSub = Boolean(file.SubtitleURL);
  els.previewCcBadge.hidden = !hasSub;

  const origin = window.location.origin;
  els.previewVlcXspfBtn.href = file.VlcURL || '#';
  els.previewVlcStreamBtn.href = file.ContentURL ? `vlc://${origin}${file.ContentURL}` : '#';

  els.previewDownloadBtn.href = file.ContentURL || '#';
  els.previewDownloadBtn.setAttribute('download', file.Name);
  els.previewDeleteBtn.hidden = state.readonly || !file.ContentURL;

  const fullPath =
    Array.isArray(file.Directories) && file.Directories.length > 0
      ? `${file.Directories.join('/')}/${file.Name}`
      : file.Name;

  const rows = [
    `<div><dt>Path</dt><dd>${escapeHtml(fullPath)}</dd></div>`,
    `<div><dt>Modified</dt><dd>${escapeHtml(formatDate(file.ModDate))}</dd></div>`,
  ];
  if (file.Meta?.VideoCodec) {
    rows.push(`<div><dt>Codec</dt><dd>${escapeHtml(file.Meta.VideoCodec.toUpperCase())}</dd></div>`);
  }
  if (file.Meta?.AudioCodec) {
    rows.push(`<div><dt>Audio</dt><dd>${escapeHtml(file.Meta.AudioCodec.toUpperCase())}</dd></div>`);
  }
  rows.push(`<div><dt>Size</dt><dd>${escapeHtml(formatBytes(file.SizeBytes))}</dd></div>`);
  if (hasSub) {
    rows.push(`<div><dt>Subtitles</dt><dd><a class="text-primary-link" href="${escapeHtml(file.SubtitleURL)}" target="_blank" rel="noopener">WebVTT</a></dd></div>`);
  }
  els.previewMeta.innerHTML = rows.join('');

  renderShadowMetaSidebar(file);
  renderPreviewStage(defaultViewerModeFor(file));

  // Open inline drawer via non-modal .show() so #previewModal[open] E2E selector works while keeping sidebar & grid interactive!
  if (!els.previewModal.open) {
    els.previewModal.show();
  }
  renderFiles();
}

function closePreviewDrawer() {
  if (els.previewModal.open) {
    els.previewModal.close();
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
    showToast('Deep-linked item was not found in Snapshot', true);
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
      showToast('Unauthorized (401): configure X-API-Key in settings', true);
      return;
    }
    if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`);

    closePreviewDrawer();
    showToast(`Deleted "${file.Name}"`);
    showPendingSyncNotice(`Deleted "${file.Name}".`);
  } catch (err) {
    showToast(`Delete failed: ${err.message}`, true);
  }
}

// ============================================================================
// "Connect" Protocol Hub Modal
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

  const awsCliCmd = `aws --endpoint-url=${origin}/s3 s3 ls s3://silo/${s3Prefix}`;

  els.protocolsScopeBanner.innerHTML = `
    <div>
      <strong>Active Scope:</strong> <code>${escapeHtml(folderPath)}</code>
      ${qs ? ` · <code>?${escapeHtml(qs)}</code>` : ''}
    </div>
    <span>Zero-Syscall Snapshot Feeds</span>`;

  const dlnaOn = Boolean(state.health?.dlna);
  const subsonicOn = Boolean(state.health?.subsonic);
  const webdavOn = Boolean(state.health?.webdav);
  const s3ApiOn = Boolean(state.health?.s3Api);

  const cards = [
    {
      id: 'xspf',
      badge: 'VLC + Subtitles',
      title: 'VLC Playlist (.xspf)',
      desc: 'Preserves full nested folder tree and attaches paired remote WebVTT/SRT subtitles.',
      url: xspfUrl,
      actionLabel: 'Open .xspf',
      actionHref: xspfUrl,
    },
    {
      id: 'rss',
      badge: 'Podcasts',
      title: 'Podcast RSS 2.0',
      desc: 'Subscribe in Apple Podcasts, Pocket Casts, Overcast, or AntennaPod.',
      url: rssUrl,
      actionLabel: 'Open RSS',
      actionHref: rssUrl,
    },
    {
      id: 'opds',
      badge: 'E-readers',
      title: 'E-books OPDS 1.2',
      desc: 'Browse and download EPUB, PDF, and CBZ books in KOReader, Panels, or Thorium.',
      url: opdsUrl,
      actionLabel: 'Open OPDS',
      actionHref: opdsUrl,
    },
    {
      id: 'subsonic',
      badge: subsonicOn ? 'Active' : 'Off (-subsonic)',
      title: 'Music Subsonic (/rest/)',
      desc: 'Connect Symfonium, Feishin, Supersonic, Amperfy, or DSub to this server URL.',
      url: origin,
      actionLabel: subsonicOn ? 'Ping' : '',
      actionHref: subsonicOn ? `${origin}/rest/ping.view?v=1.16.1&c=silo&f=json` : '',
    },
    {
      id: 'webdav',
      badge: webdavOn ? 'Active' : 'Off (-webdav)',
      title: 'WebDAV Network Drive',
      desc: 'Mount read-only in macOS Finder (⌘K), Windows Explorer, Infuse, or Kodi.',
      url: webdavUrl,
    },
    {
      id: 's3',
      badge: s3ApiOn ? 'Active' : 'Off (-s3-api)',
      title: 'S3 Gateway',
      desc: 'Point AWS CLI, rclone, or downstream tools at Silo.',
      url: s3EndpointUrl,
      snippets: [awsCliCmd],
    },
    {
      id: 'dlna',
      badge: dlnaOn ? 'Active' : 'Off (-dlna)',
      title: 'Smart TV DLNA / UPnP',
      desc: 'Auto-discovered on Wi-Fi by LG webOS, Samsung Tizen, Sony/Google TV, Roku, and VLC.',
      url: `${origin}/dlna/device.xml`,
      actionLabel: dlnaOn ? 'Device XML' : '',
      actionHref: dlnaOn ? `${origin}/dlna/device.xml` : '',
    },
    {
      id: 'm3u',
      badge: 'Stream Queue',
      title: 'M3U8 Stream Playlist & Autoindex',
      desc: 'Universal stream playlist for mpv/IINA, plus /items HTML autoindex.',
      url: m3uUrl,
      actionLabel: 'Open /items',
      actionHref: autoindexUrl,
    },
  ];

  els.protocolsList.innerHTML = cards
    .map(
      (c) => `
      <article class="proto-card${highlightId === c.id ? ' highlighted' : ''}" id="proto-card-${c.id}">
        <div class="proto-card-head">
          <h3 class="proto-card-title">${escapeHtml(c.title)}</h3>
          <span class="neutral-chip">${escapeHtml(c.badge)}</span>
        </div>
        <p class="proto-card-desc">${escapeHtml(c.desc)}</p>
        <div class="proto-url-row">
          <input class="proto-url-input" type="text" readonly value="${escapeHtml(c.url)}" aria-label="${escapeHtml(c.title)} URL" />
          <button type="button" class="btn btn-outline btn-compact" data-copy-text="${escapeHtml(c.url)}">Copy</button>
          ${
            c.actionHref
              ? `<a class="btn btn-outline-strong btn-compact" href="${escapeHtml(c.actionHref)}" target="_blank" rel="noopener">${escapeHtml(c.actionLabel)}</a>`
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
                  <button type="button" class="proto-cli-copy" data-copy-text="${escapeHtml(cmd)}">Copy</button>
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
    $(`proto-card-${highlightId}`)?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  }
}

// ============================================================================
// Upload & Write-Only Inbox Modal (POST /upload/ & POST /inbox/)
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
      ? `<strong>Write-Only Inbox:</strong> Archive is Read-only, allowing drops into <code>${escapeHtml(inboxPath)}</code>.`
      : `<strong>Inbox Dropbox:</strong> Drops files into <code>${escapeHtml(inboxPath)}</code> via <code>POST /inbox/</code>.`;
    els.startUploadBtn.textContent = 'Drop into Inbox';
  } else {
    const targetLabel = state.dirs.length ? `/${state.dirs.join('/')}` : 'Root (/)';
    els.uploadTargetPill.textContent = targetLabel;
    els.uploadModeDescription.innerHTML = `<strong>Archive Upload:</strong> Uploads files into <code>${escapeHtml(targetLabel)}</code> via <code>POST /upload/</code>.`;
    els.startUploadBtn.textContent = 'Upload Files';
  }

  renderUploadQueue();
}

function openUploadModal(preferredTab = '') {
  if (!canIngestAny()) {
    showToast('Server is in Read-only mode', true);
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
        reject(new Error('401 Unauthorized — configure X-API-Key'));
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

    showToast(`Uploaded ${total} ${total === 1 ? 'file' : 'files'} ${destText}`);
    showPendingSyncNotice(`Uploaded ${total} ${total === 1 ? 'file' : 'files'} ${destText}.`);
  } catch (err) {
    showToast(`Upload failed: ${err.message}`, true);
  } finally {
    state.isUploading = false;
    renderUploadQueue();
  }
}

// ============================================================================
// Event Bindings & Initialization
// ============================================================================

function setSidebarOpen(open) {
  els.sidebar.classList.toggle('open', open);
  els.sidebarBackdrop.classList.toggle('open', open);
}

function bindEvents() {
  // Theme & View Mode
  els.themeToggleBtn.addEventListener('click', () => {
    const isDark =
      document.documentElement.getAttribute('data-theme') === 'dark' ||
      (!document.documentElement.getAttribute('data-theme') &&
        window.matchMedia('(prefers-color-scheme: dark)').matches);
    applyTheme(isDark ? 'light' : 'dark', true);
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
    syncControlsFromState();
    renderFolderTree();
    syncUrlState(true);
    fetchFiles();
  });

  // Sidebar Media Library Filter Delegation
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

  // Collapsible Folder Tree Delegation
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

  // Sidebar Connect Endpoints Delegation
  els.sidebarProtocolPills.addEventListener('click', (e) => {
    const item = e.target.closest('[data-open-proto]');
    if (!item) return;
    setSidebarOpen(false);
    openProtocolsModal(item.dataset.openProto);
  });

  // Breadcrumbs Delegation
  els.breadcrumbs.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-crumb]');
    if (!btn) return;
    const idx = Number(btn.dataset.crumb);
    if (idx < 0) {
      state.type = 'all';
      syncControlsFromState();
      navigateToDirs([], true);
      return;
    }
    const nextDirs = state.dirs.slice(0, idx + 1);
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
    } else if (spec === 'filter') {
      state.filter = '';
    } else if (spec === 'typeahead') {
      state.typeahead = false;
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

  // Search Input + Filter Popover
  let searchTimer;
  els.searchInput.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      state.filter = els.searchInput.value;
      state.page = 1;
      syncUrlState(false);
      fetchFiles();
    }, 160);
  });

  els.prefixModeCheck?.addEventListener('change', () => {
    state.typeahead = Boolean(els.prefixModeCheck.checked);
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
      syncControlsFromState();
      syncUrlState(false);
      fetchFiles();
    }, 200);
  });

  els.clearExcludeBtn.addEventListener('click', () => {
    state.exclude = '';
    state.typeahead = false;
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
    copyTextToClipboard(window.location.href, 'View link copied');
  });

  els.openProtocolsBtn.addEventListener('click', () => openProtocolsModal(''));

  els.dismissSyncBannerBtn.addEventListener('click', () => {
    els.pendingSyncBanner.hidden = true;
  });

  // File Container Delegation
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
    if (e.target.closest('[data-retry-fetch]')) {
      fetchFiles();
      return;
    }
    const item = e.target.closest('[data-idx]');
    if (!item) return;
    handleItemOpen(state.files[Number(item.dataset.idx)]);
  });

  els.fileContainer.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    const item = e.target.closest('[data-idx]');
    if (!item) return;
    e.preventDefault();
    handleItemOpen(state.files[Number(item.dataset.idx)]);
  });

  // Preview Drawer Actions
  els.viewerModeTabs.addEventListener('click', (e) => {
    const tab = e.target.closest('[data-viewer-mode]');
    if (!tab || tab.disabled) return;
    renderPreviewStage(tab.dataset.viewerMode);
  });

  els.previewRemuxBtn?.addEventListener('click', () => {
    if (!state.remux || !state.activeFile) return;
    const nextMode = state.viewerMode === 'remux' ? 'video' : 'remux';
    renderPreviewStage(nextMode);
  });

  els.previewShadowContent.addEventListener('click', (e) => {
    const copyEl = e.target.closest('[data-copy-text]');
    if (copyEl) {
      copyTextToClipboard(copyEl.dataset.copyText, 'SHA-256 copied');
    }
  });

  els.previewDeepLinkBtn.addEventListener('click', () => {
    if (!state.activeFile) return;
    const params = buildViewSearchParams(state.activeFile.DetailURL || '');
    const url = `${window.location.origin}${window.location.pathname}?${params.toString()}`;
    copyTextToClipboard(url, 'Share link copied');
  });

  els.previewCopyBtn.addEventListener('click', () => {
    if (!state.activeFile) return;
    const absUrl = new URL(state.activeFile.ContentURL || '', window.location.origin).href;
    copyTextToClipboard(absUrl, 'Direct file URL copied');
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
    renderFiles();
  });

  // Protocol Hub Copy Delegation
  els.protocolsList.addEventListener('click', (e) => {
    const btn = e.target.closest('[data-copy-text]');
    if (!btn) return;
    copyTextToClipboard(btn.dataset.copyText, 'Copied to clipboard');
  });

  // Upload & Inbox Modal
  els.openUploadBtn.addEventListener('click', () => openUploadModal());

  els.uploadModeTabs.addEventListener('click', (e) => {
    const tab = e.target.closest('[data-upload-tab]');
    if (!tab || tab.disabled) return;
    state.uploadTab = tab.dataset.uploadTab;
    syncUploadModalTabs();
  });

  els.inboxSenderInput.addEventListener('input', () => {
    state.inboxSender = els.inboxSenderInput.value;
    try {
      localStorage.setItem('silo_modern_inbox_sender', state.inboxSender);
    } catch {}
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
    try {
      if (state.apiKey) {
        localStorage.setItem('silo_modern_apikey', state.apiKey);
        showToast('X-API-Key saved');
      } else {
        localStorage.removeItem('silo_modern_apikey');
        showToast('X-API-Key cleared');
      }
    } catch {}
    updateApiKeyIndicator();
    els.apiKeyModal.close();
  });

  els.clearApiKeyBtn.addEventListener('click', () => {
    state.apiKey = '';
    els.apiKeyInput.value = '';
    try {
      localStorage.removeItem('silo_modern_apikey');
    } catch {}
    updateApiKeyIndicator();
    els.apiKeyModal.close();
    showToast('X-API-Key cleared');
  });

  // Backdrop Click Close on Modal Dialogs
  [els.protocolsModal, els.uploadModal, els.apiKeyModal].forEach((dlg) => {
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
    if (!canIngestAny() || !e.dataTransfer?.types?.includes('Files')) return;
    e.preventDefault();
  });
  window.addEventListener('dragleave', () => {
    if (dragDepth <= 0) return;
    dragDepth -= 1;
    if (dragDepth === 0) els.dropOverlay.hidden = true;
  });
  window.addEventListener('drop', (e) => {
    if (!canIngestAny() || !e.dataTransfer?.files?.length) return;
    if (els.uploadModal.open) return;
    e.preventDefault();
    dragDepth = 0;
    els.dropOverlay.hidden = true;
    addFilesToQueue(e.dataTransfer.files);
    openUploadModal();
  });

  // Keyboard Shortcuts: '/' or Cmd/Ctrl+K focuses search; Escape closes drawer
  window.addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      els.searchInput.focus();
      els.searchInput.select();
      return;
    }
    const tag = document.activeElement?.tagName;
    if (e.key === '/' && tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT') {
      e.preventDefault();
      els.searchInput.focus();
      els.searchInput.select();
      return;
    }
    if (e.key === 'Escape' && els.previewModal.open && !els.protocolsModal.open && !els.uploadModal.open && !els.apiKeyModal.open) {
      closePreviewDrawer();
    }
  });

  // Browser Back / Forward Navigation
  window.addEventListener('popstate', async () => {
    readStateFromUrl();
    renderFolderTree();
    await fetchFiles();
    if (state.openDetailUrl) {
      await resolveDeepLinkedOpenFile();
    } else if (els.previewModal.open) {
      closePreviewDrawer();
    }
  });
}

async function init() {
  if (document.documentElement.getAttribute('data-theme')) {
    state.theme = document.documentElement.getAttribute('data-theme');
  }
  els.gridViewBtn.classList.toggle('active', state.view === 'grid');
  els.tableViewBtn.classList.toggle('active', state.view === 'table');
  updateApiKeyIndicator();
  readStateFromUrl();
  bindEvents();

  await Promise.all([fetchHealth(), fetchTree(), fetchFiles()]);
  if (state.openDetailUrl) {
    await resolveDeepLinkedOpenFile();
  }

  setInterval(pollCyclePassively, CYCLE_POLL_MS);
}

init();
