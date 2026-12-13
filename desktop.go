package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const desktopSessionCookie = "silo_desktop_session"

// DesktopConfig stores the user's persistent Desktop preferences in
// os.UserConfigDir()/silo/desktop.json.
type DesktopConfig struct {
	BaseDir    string   `json:"baseDir"`
	Port       int      `json:"port"`
	AllowLAN   bool     `json:"allowLan"`
	ReadOnly   bool     `json:"readOnly"`
	DLNA       bool     `json:"dlna"`
	DLNAName   string   `json:"dlnaName"`
	Subsonic   bool     `json:"subsonic"`
	WebDAV     bool     `json:"webdav"`
	Inbox      bool     `json:"inbox"`
	Remux      bool     `json:"remux"`
	Probe      bool     `json:"probe"`
	S3API      bool     `json:"s3Api"`
	SyncSec    int      `json:"syncSec"`
	APIKey     string   `json:"apiKey"`
	AutoStart  bool     `json:"autoStart"`
	UIStyle    string   `json:"uiStyle"`
	RecentDirs []string `json:"recentDirs"`
}

// DesktopApplyRequest wraps DesktopConfig with an optional Restart/Start flag.
type DesktopApplyRequest struct {
	DesktopConfig
	Restart *bool `json:"restart,omitempty"`
}

// DesktopQuickDir represents a 1-click user folder shortcut.
type DesktopQuickDir struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// DesktopDirEntry represents a single child folder in the visual directory browser.
type DesktopDirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// DesktopDirsResponse is returned by GET /api/desktop/dirs.
type DesktopDirsResponse struct {
	CurrentPath string            `json:"currentPath"`
	ParentPath  string            `json:"parentPath"`
	Roots       []string          `json:"roots"`
	QuickDirs   []DesktopQuickDir `json:"quickDirs"`
	Entries     []DesktopDirEntry `json:"entries"`
}

// DesktopStatusResponse is returned by GET /api/desktop/status and apply/start/stop.
type DesktopStatusResponse struct {
	Version       string            `json:"version"`
	OS            string            `json:"os"`
	NativeWebView bool              `json:"nativeWebView"`
	InProcess     bool              `json:"inProcess"`
	Config        DesktopConfig     `json:"config"`
	Running       bool              `json:"running"`
	PID           int               `json:"pid"`
	StateSeq      uint64            `json:"stateSeq"`
	LastError     string            `json:"lastError,omitempty"`
	ServerURL     string            `json:"serverUrl"`
	LANURL        string            `json:"lanUrl,omitempty"`
	LANIP         string            `json:"lanIp,omitempty"`
	WiFiQRURL     string            `json:"wifiQrUrl"`
	HasFFmpeg     bool              `json:"hasFfmpeg"`
	HasFFprobe    bool              `json:"hasFfprobe"`
	NativePicker  bool              `json:"nativePicker"`
	QuickDirs     []DesktopQuickDir `json:"quickDirs"`
	Health        map[string]any    `json:"health,omitempty"`
	CLIPreview    string            `json:"cliPreview"`
	Logs          []string          `json:"logs"`
}

type desktopInstanceRecord struct {
	PID        int    `json:"pid"`
	ControlURL string `json:"controlUrl"`
	LaunchURL  string `json:"launchUrl"`
}

type desktopLogRing struct {
	mu      sync.Mutex
	lines   []string
	max     int
	partial string
}

func newDesktopLogRing(maxLines int) *desktopLogRing {
	return &desktopLogRing{max: maxLines}
}

func (r *desktopLogRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	chunk := r.partial + string(p)
	parts := strings.Split(chunk, "\n")
	r.partial = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		r.lines = append(r.lines, line)
		if len(r.lines) > r.max {
			r.lines = r.lines[len(r.lines)-r.max:]
		}
	}
	return len(p), nil
}

func (r *desktopLogRing) Snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.lines))
	copy(out, r.lines)
	return out
}

func (r *desktopLogRing) Addf(format string, args ...any) {
	ts := time.Now().Format("15:04:05")
	_, _ = r.Write([]byte(fmt.Sprintf("[%s] %s\n", ts, fmt.Sprintf(format, args...))))
}

// desktopServer runs silo 100% in-process (same Go process, zero child processes)
// and exposes the authenticated loopback control plane for the Native WebView & Tray.
type desktopServer struct {
	mu           sync.Mutex
	configDir    string
	token        string
	controlPort  int
	cfg          DesktopConfig
	running      bool
	activeAddr   string
	activeBase   string
	activeDLNA   string
	httpSrv      *http.Server
	dlnaCancel   context.CancelFunc
	dlnaDone     <-chan struct{}
	stateSeq     uint64
	lastError    string
	logs         *desktopLogRing
	quitFn       func()
	folderPicker func(initialDir string) (path string, cancelled bool, supported bool, err error)
}

func defaultDesktopBaseDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dl := filepath.Join(home, "Downloads")
		if st, err := os.Stat(dl); err == nil && st.IsDir() {
			return dl
		}
		if st, err := os.Stat(home); err == nil && st.IsDir() {
			return home
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	return "."
}

func defaultDesktopConfig() DesktopConfig {
	base := defaultDesktopBaseDir()
	return DesktopConfig{
		BaseDir:    base,
		Port:       8000,
		AllowLAN:   true,
		ReadOnly:   true,
		DLNA:       true,
		Subsonic:   true,
		WebDAV:     true,
		Inbox:      false,
		Remux:      true,
		Probe:      false,
		S3API:      false,
		SyncSec:    600,
		AutoStart:  true,
		UIStyle:    "/modern/",
		RecentDirs: []string{base},
	}
}

func normalizeUIStyle(s string) string {
	switch strings.TrimSpace(s) {
	case "/modern/", "/themeforest/", "/codrops/", "/classic/", "/legacy/":
		return strings.TrimSpace(s)
	default:
		return "/modern/"
	}
}

func normalizeDesktopConfig(cfg DesktopConfig, prevRecent []string) (DesktopConfig, error) {
	base := strings.TrimSpace(cfg.BaseDir)
	if base == "" {
		base = defaultDesktopBaseDir()
	}
	if strings.HasPrefix(base, "~/") || base == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if base == "~" {
				base = home
			} else {
				base = filepath.Join(home, base[2:])
			}
		}
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return cfg, fmt.Errorf("invalid folder path: %w", err)
	}
	st, err := os.Stat(absBase)
	if err != nil {
		return cfg, fmt.Errorf("folder does not exist: %s", absBase)
	}
	if !st.IsDir() {
		return cfg, fmt.Errorf("selected path is not a folder: %s", absBase)
	}
	cfg.BaseDir = absBase

	if cfg.Port <= 0 {
		cfg.Port = 8000
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return cfg, fmt.Errorf("port must be between 1 and 65535 (got %d)", cfg.Port)
	}
	if cfg.SyncSec <= 0 {
		cfg.SyncSec = 600
	}
	if cfg.SyncSec < 5 {
		cfg.SyncSec = 5
	}
	cfg.DLNAName = strings.TrimSpace(cfg.DLNAName)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.UIStyle = normalizeUIStyle(cfg.UIStyle)

	seen := map[string]bool{absBase: true}
	recent := []string{absBase}
	for _, r := range append(cfg.RecentDirs, prevRecent...) {
		r = strings.TrimSpace(r)
		if r == "" || seen[r] {
			continue
		}
		if info, err := os.Stat(r); err == nil && info.IsDir() {
			seen[r] = true
			recent = append(recent, r)
			if len(recent) >= 6 {
				break
			}
		}
	}
	cfg.RecentDirs = recent
	return cfg, nil
}

func generateDesktopToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func defaultDesktopConfigDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("SILO_DESKTOP_CONFIG_DIR")); override != "" {
		return override, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", fmt.Errorf("unable to locate user config dir: %w", err)
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "silo"), nil
}

func loadSavedDesktopConfigFromDir(configDir string) DesktopConfig {
	cfg := defaultDesktopConfig()
	raw, err := os.ReadFile(filepath.Join(configDir, "desktop.json"))
	if err != nil {
		return cfg
	}
	var loaded DesktopConfig
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return cfg
	}
	if norm, err := normalizeDesktopConfig(loaded, nil); err == nil {
		return norm
	}
	loaded.BaseDir = defaultDesktopBaseDir()
	if norm, err := normalizeDesktopConfig(loaded, nil); err == nil {
		return norm
	}
	return cfg
}

func applyDesktopConfigToSettings(cfg DesktopConfig) string {
	bindHost := "127.0.0.1"
	if cfg.AllowLAN {
		bindHost = "0.0.0.0"
	}
	bindAddr := fmt.Sprintf("%s:%d", bindHost, cfg.Port)

	SETTINGS.Set("backend", "local", "Storage backend")
	SETTINGS.Set("base", BasePathParser(cfg.BaseDir), "set the basedir")
	SETTINGS.Set("host", bindAddr, "enter host with port")
	SETTINGS.Set("readonly", strconv.FormatBool(cfg.ReadOnly), "Run in read-only mode")
	SETTINGS.Set("dlna", strconv.FormatBool(cfg.DLNA), "Enable DLNA/UPnP MediaServer")
	if cfg.DLNAName != "" {
		SETTINGS.Set("dlna-name", cfg.DLNAName, "Friendly name shown on Smart TVs")
	} else {
		SETTINGS.Set("dlna-name", "not-set", "Friendly name shown on Smart TVs")
	}
	SETTINGS.Set("subsonic", strconv.FormatBool(cfg.Subsonic), "Enable OpenSubsonic")
	SETTINGS.Set("webdav", strconv.FormatBool(cfg.WebDAV), "Enable WebDAV")
	SETTINGS.Set("inbox", strconv.FormatBool(cfg.Inbox), "Enable /inbox/ dropbox")
	SETTINGS.Set("remux", strconv.FormatBool(cfg.Remux), "Enable /remux/")
	SETTINGS.Set("probe", strconv.FormatBool(cfg.Probe), "Enable ffprobe media enrichment")
	SETTINGS.Set("s3-api", strconv.FormatBool(cfg.S3API), "Enable /s3/ endpoint")
	SETTINGS.SetInt("sync", cfg.SyncSec, "Pause between directory cache syncs")
	if cfg.APIKey != "" {
		SETTINGS.Set("apikey", cfg.APIKey, "Optional API key")
	} else {
		SETTINGS.Set("apikey", "not-set", "Optional API key")
	}
	// Leave external-url unset so dlna.go (localIPForPeer) and protocols.go (r.Host)
	// dynamically adapt when the laptop connects or roams across Wi-Fi networks.
	SETTINGS.Set("external-url", "not-set", "External LAN URL")
	return bindAddr
}

func applyAugmentedPathProcessWide() {
	for _, kv := range augmentDesktopEnv(os.Environ()) {
		if strings.HasPrefix(kv, "PATH=") {
			_ = os.Setenv("PATH", strings.TrimPrefix(kv, "PATH="))
			break
		}
	}
}

func findAvailableDesktopPort(preferred int, allowLAN bool) int {
	bindHost := "127.0.0.1"
	if allowLAN {
		bindHost = "0.0.0.0"
	}
	for offset := 0; offset <= 30; offset++ {
		candidate := preferred + offset
		if candidate > 65535 {
			break
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", bindHost, candidate))
		if err == nil {
			_ = ln.Close()
			return candidate
		}
	}
	return preferred
}

// prepareDesktopInitialSettings configures SETTINGS and ActiveStorage before main()
// launches the single background syncFiles(ctx) goroutine.
func prepareDesktopInitialSettings() {
	applyAugmentedPathProcessWide()
	cfgDir, err := defaultDesktopConfigDir()
	if err != nil {
		return
	}
	cfg := loadSavedDesktopConfigFromDir(cfgDir)
	if cfg.AutoStart {
		cfg.Port = findAvailableDesktopPort(cfg.Port, cfg.AllowLAN)
	}
	desktopSyncPaused.Store(!cfg.AutoStart)
	applyDesktopConfigToSettings(cfg)
	setActiveStorage(initStorage())
}

func newDesktopServer(configDir string, quitFn func()) (*desktopServer, error) {
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, err
	}
	tok, err := generateDesktopToken()
	if err != nil {
		return nil, err
	}
	ds := &desktopServer{
		configDir:    configDir,
		token:        tok,
		cfg:          loadSavedDesktopConfigFromDir(configDir),
		logs:         newDesktopLogRing(140),
		quitFn:       quitFn,
		folderPicker: pickFolderNativeModal,
	}
	return ds, nil
}

func (d *desktopServer) configFilePath() string {
	return filepath.Join(d.configDir, "desktop.json")
}

func (d *desktopServer) instanceFilePath() string {
	return filepath.Join(d.configDir, "desktop-instance.json")
}

func (d *desktopServer) saveConfigLocked() error {
	raw, err := json.MarshalIndent(d.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := d.configFilePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.configFilePath())
}

func detectPrimaryLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lowerName := strings.ToLower(iface.Name)
		isVirtual := strings.HasPrefix(lowerName, "docker") ||
			strings.HasPrefix(lowerName, "veth") ||
			strings.HasPrefix(lowerName, "br-") ||
			strings.HasPrefix(lowerName, "utun") ||
			strings.HasPrefix(lowerName, "tun")
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || !ip4.IsPrivate() {
				continue
			}
			if !isVirtual {
				return ip4.String()
			}
			if fallback == "" {
				fallback = ip4.String()
			}
		}
	}
	return fallback
}

func discoverQuickDirs() []DesktopQuickDir {
	var out []DesktopQuickDir
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return out
	}
	candidates := []struct {
		label string
		rel   string
	}{
		{"Downloads", "Downloads"},
		{"Movies", "Movies"},
		{"Videos", "Videos"},
		{"Music", "Music"},
		{"Pictures", "Pictures"},
		{"Documents", "Documents"},
		{"Desktop", "Desktop"},
		{"Home", ""},
	}
	seen := make(map[string]bool)
	for _, c := range candidates {
		p := home
		if c.rel != "" {
			p = filepath.Join(home, c.rel)
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			seen[p] = true
			out = append(out, DesktopQuickDir{Label: c.label, Path: p})
		}
	}
	return out
}

func formatCLIPreview(cfg DesktopConfig) string {
	bindHost := "127.0.0.1"
	if cfg.AllowLAN {
		bindHost = "0.0.0.0"
	}
	parts := []string{
		"silo",
		fmt.Sprintf("-base=%q", cfg.BaseDir),
		fmt.Sprintf("-host=%s:%d", bindHost, cfg.Port),
		fmt.Sprintf("-readonly=%t", cfg.ReadOnly),
	}
	if cfg.DLNA {
		parts = append(parts, "-dlna=true")
		if cfg.DLNAName != "" {
			parts = append(parts, fmt.Sprintf("-dlna-name=%q", cfg.DLNAName))
		}
	}
	if cfg.Subsonic {
		parts = append(parts, "-subsonic=true")
	}
	if cfg.WebDAV {
		parts = append(parts, "-webdav=true")
	}
	if cfg.Remux {
		parts = append(parts, "-remux=true")
	}
	if cfg.Probe {
		parts = append(parts, "-probe=true")
	}
	if cfg.Inbox {
		parts = append(parts, "-inbox=true")
	}
	if cfg.S3API {
		parts = append(parts, "-s3-api=true")
	}
	if cfg.SyncSec != 600 {
		parts = append(parts, fmt.Sprintf("-sync=%d", cfg.SyncSec))
	}
	if cfg.APIKey != "" {
		parts = append(parts, "-apikey=********")
	}
	return strings.Join(parts, " ")
}

func requestInProcessSyncAndWait(timeout time.Duration) {
	ack := make(chan struct{})
	select {
	case desktopSyncReqCh <- ack:
	default:
		// If a sync request is already queued, wait briefly for completion.
		time.Sleep(35 * time.Millisecond)
		return
	}
	select {
	case <-ack:
	case <-time.After(timeout):
	}
}

func (d *desktopServer) stopDLNALocked() {
	if d.dlnaCancel != nil {
		cancel := d.dlnaCancel
		done := d.dlnaDone
		d.dlnaCancel = nil
		d.dlnaDone = nil
		d.activeDLNA = ""
		d.mu.Unlock()
		cancel()
		if done != nil {
			select {
			case <-done:
			case <-time.After(800 * time.Millisecond):
			}
		}
		d.mu.Lock()
	}
}

func (d *desktopServer) stopHTTPServerLocked() {
	if d.httpSrv != nil {
		srv := d.httpSrv
		d.httpSrv = nil
		d.activeAddr = ""
		d.running = false
		d.mu.Unlock()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
		d.mu.Lock()
	}
}

// applyAndRunInProcess reconfigures silo directly inside the current Go process.
func (d *desktopServer) applyAndRunInProcess(shouldRun bool) error {
	d.mu.Lock()
	cfg := d.cfg
	prevBase := d.activeBase
	prevAddr := d.activeAddr
	wasRunning := d.running

	if !shouldRun {
		desktopSyncPaused.Store(true)
		d.stopDLNALocked()
		d.stopHTTPServerLocked()
		d.stateSeq++
		d.logs.Addf("Stopped in-process silo server")
		port := cfg.Port
		folder := filepath.Base(cfg.BaseDir)
		d.mu.Unlock()
		updateNativeTrayState(false, port, folder)
		return nil
	}

	bindAddr := applyDesktopConfigToSettings(cfg)
	needStorageSwap := prevBase != cfg.BaseDir || !wasRunning
	dlnaSig := fmt.Sprintf("%t|%s|%s", cfg.DLNA, cfg.DLNAName, bindAddr)
	needDLNARestart := dlnaSig != d.activeDLNA || !wasRunning
	needHTTPRebind := bindAddr != prevAddr || d.httpSrv == nil

	// Update ticker interval non-blockingly
	select {
	case desktopSyncTickCh <- time.Duration(cfg.SyncSec) * time.Second:
	default:
	}

	if needHTTPRebind {
		d.stopHTTPServerLocked()
		ln, err := net.Listen("tcp", bindAddr)
		if err != nil {
			d.lastError = fmt.Sprintf("unable to listen on %s: %v", bindAddr, err)
			d.logs.Addf("Failed to bind %s: %v", bindAddr, err)
			d.stateSeq++
			d.mu.Unlock()
			updateNativeTrayState(false, cfg.Port, filepath.Base(cfg.BaseDir))
			return err
		}
		srv := &http.Server{
			Addr:              bindAddr,
			Handler:           newRouter(),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		d.httpSrv = srv
		d.activeAddr = bindAddr
		d.running = true
		d.lastError = ""
		d.logs.Addf("In-process silo listening on %s -> %s", bindAddr, cfg.BaseDir)

		go func(tracked *http.Server, addr string) {
			if err := tracked.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				d.mu.Lock()
				if d.httpSrv == tracked {
					d.httpSrv = nil
					d.running = false
					d.activeAddr = ""
					d.lastError = err.Error()
					d.stateSeq++
					d.logs.Addf("Server error on %s: %v", addr, err)
				}
				d.mu.Unlock()
			}
		}(srv, bindAddr)
	} else {
		d.lastError = ""
		d.logs.Addf("Updated capabilities in-process on %s -> %s", bindAddr, cfg.BaseDir)
	}

	if needDLNARestart {
		d.stopDLNALocked()
		if cfg.DLNA {
			dlnaCtx, dlnaCancel := context.WithCancel(context.Background())
			done, _ := startDLNASSDPWithDone(dlnaCtx)
			d.dlnaCancel = dlnaCancel
			d.dlnaDone = done
		}
		d.activeDLNA = dlnaSig
	}

	d.activeBase = cfg.BaseDir
	d.stateSeq++
	port := cfg.Port
	folder := filepath.Base(cfg.BaseDir)
	d.mu.Unlock()

	if needStorageSwap {
		setActiveStorage(initStorage())
		desktopSyncPaused.Store(false)
		requestInProcessSyncAndWait(4 * time.Second)
	} else {
		desktopSyncPaused.Store(false)
	}

	updateNativeTrayState(true, port, folder)
	return nil
}

func (d *desktopServer) stopServer() {
	_ = d.applyAndRunInProcess(false)
}

// Native Tray Menu Helper Actions (callable directly from macOS/Windows/Linux Tray)
func (d *desktopServer) trayTogglePower() {
	d.mu.Lock()
	currentlyRunning := d.running
	d.mu.Unlock()
	_ = d.applyAndRunInProcess(!currentlyRunning)
}

func (d *desktopServer) trayPickAndApplyFolder() {
	d.mu.Lock()
	startDir := d.cfg.BaseDir
	picker := d.folderPicker
	prevRecent := d.cfg.RecentDirs
	nextCfg := d.cfg
	d.mu.Unlock()

	chosen, cancelled, supported, err := picker(startDir)
	if err != nil || !supported || cancelled || chosen == "" {
		return
	}
	nextCfg.BaseDir = chosen
	norm, err := normalizeDesktopConfig(nextCfg, prevRecent)
	if err != nil {
		return
	}
	d.mu.Lock()
	d.cfg = norm
	_ = d.saveConfigLocked()
	d.mu.Unlock()
	_ = d.applyAndRunInProcess(true)
}

func (d *desktopServer) trayMountWebDAV() {
	d.mu.Lock()
	port := d.cfg.Port
	webdavOn := d.cfg.WebDAV
	running := d.running
	d.mu.Unlock()
	if !running || !webdavOn {
		return
	}
	_ = mountWebDAVSystem(port)
}

func (d *desktopServer) trayOpenBrowser() {
	d.mu.Lock()
	url := fmt.Sprintf("http://127.0.0.1:%d%s", d.cfg.Port, normalizeUIStyle(d.cfg.UIStyle))
	d.mu.Unlock()
	_ = openSystemURL(url)
}

func (d *desktopServer) inProcessHealthMap() map[string]any {
	return map[string]any{
		"status":    "ok",
		"version":   Version(),
		"backend":   SETTINGS.Get("backend"),
		"items":     Cache.Length(),
		"lastCycle": Cache.LastCycleSec(),
		"readonly":  SETTINGS.Get("readonly") == "true",
		"inbox":     SETTINGS.Get("inbox") == "true",
		"remux":     SETTINGS.Get("remux") == "true" && hasFFmpeg(),
		"dlna":      SETTINGS.Get("dlna") == "true",
		"dlnaName":  dlnaFriendlyName(),
		"subsonic":  SETTINGS.Get("subsonic") == "true",
		"webdav":    SETTINGS.Get("webdav") == "true",
		"s3Api":     SETTINGS.Get("s3-api") == "true",
	}
}

func (d *desktopServer) buildStatus() DesktopStatusResponse {
	d.mu.Lock()
	cfg := d.cfg
	running := d.running
	seq := d.stateSeq
	lastErr := d.lastError
	d.mu.Unlock()

	lanIP := detectPrimaryLANIP()
	serverURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	lanURL := ""
	if cfg.AllowLAN && lanIP != "" {
		lanURL = fmt.Sprintf("http://%s:%d", lanIP, cfg.Port)
	}
	qrTarget := serverURL + cfg.UIStyle
	if lanURL != "" {
		qrTarget = lanURL + cfg.UIStyle
	}

	var health map[string]any
	if running {
		health = d.inProcessHealthMap()
	}

	return DesktopStatusResponse{
		Version:       Version(),
		OS:            runtime.GOOS,
		NativeWebView: hasEmbeddedNativeWebView(),
		InProcess:     true,
		Config:        cfg,
		Running:       running,
		PID:           os.Getpid(),
		StateSeq:      seq,
		LastError:     lastErr,
		ServerURL:     serverURL,
		LANURL:        lanURL,
		LANIP:         lanIP,
		WiFiQRURL:     qrTarget,
		HasFFmpeg:     hasFFmpeg(),
		HasFFprobe:    hasFFprobe(),
		NativePicker:  nativePickerAvailable(),
		QuickDirs:     discoverQuickDirs(),
		Health:        health,
		CLIPreview:    formatCLIPreview(cfg),
		Logs:          d.logs.Snapshot(),
	}
}

func (d *desktopServer) validHostHeader(host string) bool {
	if d.controlPort <= 0 {
		return host == "127.0.0.1" || host == "localhost" ||
			strings.HasPrefix(host, "127.0.0.1:") || strings.HasPrefix(host, "localhost:")
	}
	p := strconv.Itoa(d.controlPort)
	return host == "127.0.0.1:"+p || host == "localhost:"+p
}

func (d *desktopServer) isAuthenticated(r *http.Request) bool {
	if hdr := strings.TrimSpace(r.Header.Get("X-Silo-Desktop-Token")); hdr != "" {
		if secretEqual(hdr, d.token) {
			return true
		}
	}
	if c, err := r.Cookie(desktopSessionCookie); err == nil && secretEqual(c.Value, d.token) {
		return true
	}
	return false
}

func writeDesktopJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeDesktopError(w http.ResponseWriter, status int, msg string) {
	writeDesktopJSON(w, status, map[string]any{"error": msg})
}

func (d *desktopServer) handler() http.Handler {
	desktopSub, err := fs.Sub(webFS, "web/desktop")
	if err != nil {
		log.Fatalf("unable to load embedded desktop UI assets: %v", err)
	}
	staticServer := http.FileServer(http.FS(desktopSub))

	mux := http.NewServeMux()

	mux.HandleFunc("/api/desktop/ping", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeDesktopError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		if r.URL.Query().Get("focus") == "1" {
			focusNativeDesktopWindow()
		}
		writeDesktopJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"pid":     os.Getpid(),
			"native":  hasEmbeddedNativeWebView(),
			"version": Version(),
		})
	})

	requireAuth := func(method string, fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !d.isAuthenticated(r) {
				writeDesktopError(w, http.StatusUnauthorized, "Unauthorized desktop session")
				return
			}
			if method != "" && r.Method != method {
				writeDesktopError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			fn(w, r)
		}
	}

	mux.HandleFunc("/api/desktop/status", requireAuth(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeDesktopJSON(w, http.StatusOK, d.buildStatus())
	}))

	mux.HandleFunc("/api/desktop/qr.svg", requireAuth(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		target := strings.TrimSpace(r.URL.Query().Get("text"))
		if target == "" {
			st := d.buildStatus()
			target = st.WiFiQRURL
		}
		svg, err := RenderQRSVG(target)
		if err != nil {
			writeDesktopError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(svg))
	}))

	mux.HandleFunc("/api/desktop/apply", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var req DesktopApplyRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeDesktopError(w, http.StatusBadRequest, "Invalid JSON configuration payload")
			return
		}
		d.mu.Lock()
		prevRecent := d.cfg.RecentDirs
		wasRunning := d.running
		d.mu.Unlock()

		norm, err := normalizeDesktopConfig(req.DesktopConfig, prevRecent)
		if err != nil {
			writeDesktopError(w, http.StatusBadRequest, err.Error())
			return
		}

		d.mu.Lock()
		d.cfg = norm
		saveErr := d.saveConfigLocked()
		d.mu.Unlock()
		if saveErr != nil {
			writeDesktopError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save desktop config: %v", saveErr))
			return
		}

		shouldRun := wasRunning
		if req.Restart != nil {
			shouldRun = *req.Restart
		} else if !wasRunning {
			shouldRun = true
		}
		_ = d.applyAndRunInProcess(shouldRun)
		writeDesktopJSON(w, http.StatusOK, d.buildStatus())
	}))

	mux.HandleFunc("/api/desktop/start", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		_ = d.applyAndRunInProcess(true)
		writeDesktopJSON(w, http.StatusOK, d.buildStatus())
	}))

	mux.HandleFunc("/api/desktop/stop", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		d.stopServer()
		writeDesktopJSON(w, http.StatusOK, d.buildStatus())
	}))

	mux.HandleFunc("/api/desktop/pick-dir", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		startDir := d.cfg.BaseDir
		picker := d.folderPicker
		d.mu.Unlock()

		chosen, cancelled, supported, err := picker(startDir)
		if err != nil {
			writeDesktopError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeDesktopJSON(w, http.StatusOK, map[string]any{
			"path":      chosen,
			"cancelled": cancelled,
			"supported": supported,
		})
	}))

	mux.HandleFunc("/api/desktop/dirs", requireAuth(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
		showHidden := r.URL.Query().Get("showHidden") == "1"
		if reqPath == "" {
			d.mu.Lock()
			reqPath = d.cfg.BaseDir
			d.mu.Unlock()
		}
		if strings.HasPrefix(reqPath, "~/") || reqPath == "~" {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				if reqPath == "~" {
					reqPath = home
				} else {
					reqPath = filepath.Join(home, reqPath[2:])
				}
			}
		}
		absPath, err := filepath.Abs(reqPath)
		if err != nil {
			writeDesktopError(w, http.StatusBadRequest, "Invalid path")
			return
		}
		dirEntries, err := os.ReadDir(absPath)
		if err != nil {
			writeDesktopError(w, http.StatusBadRequest, fmt.Sprintf("Cannot open folder: %v", err))
			return
		}

		entries := make([]DesktopDirEntry, 0, len(dirEntries))
		for _, de := range dirEntries {
			name := de.Name()
			if !showHidden && strings.HasPrefix(name, ".") {
				continue
			}
			isDir := de.IsDir()
			if !isDir && de.Type()&os.ModeSymlink != 0 {
				if st, err := os.Stat(filepath.Join(absPath, name)); err == nil && st.IsDir() {
					isDir = true
				}
			}
			if !isDir {
				continue
			}
			entries = append(entries, DesktopDirEntry{
				Name: name,
				Path: filepath.Join(absPath, name),
			})
		}
		sort.Slice(entries, func(i, j int) bool {
			return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
		})
		if len(entries) > 500 {
			entries = entries[:500]
		}

		parent := filepath.Dir(absPath)
		if parent == absPath {
			parent = ""
		}

		writeDesktopJSON(w, http.StatusOK, DesktopDirsResponse{
			CurrentPath: absPath,
			ParentPath:  parent,
			Roots:       filesystemRoots(),
			QuickDirs:   discoverQuickDirs(),
			Entries:     entries,
		})
	}))

	mux.HandleFunc("/api/desktop/open-external", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target string `json:"target"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
		d.mu.Lock()
		cfg := d.cfg
		d.mu.Unlock()

		switch body.Target {
		case "folder":
			if err := openSystemURL(cfg.BaseDir); err != nil {
				writeDesktopError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": cfg.BaseDir})
		case "webdav":
			if err := mountWebDAVSystem(cfg.Port); err != nil {
				writeDesktopError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": fmt.Sprintf("http://127.0.0.1:%d/webdav/", cfg.Port)})
		default:
			webURL := fmt.Sprintf("http://127.0.0.1:%d%s", cfg.Port, normalizeUIStyle(cfg.UIStyle))
			if err := openSystemURL(webURL); err != nil {
				writeDesktopError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": webURL})
		}
	}))

	mux.HandleFunc("/api/desktop/quit", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		d.stopServer()
		_ = os.Remove(d.instanceFilePath())
		writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
		if d.quitFn != nil {
			go func() {
				time.Sleep(60 * time.Millisecond)
				d.quitFn()
			}()
		}
	}))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if tok := r.URL.Query().Get("token"); tok != "" {
			if !secretEqual(tok, d.token) {
				http.Error(w, "Invalid desktop launch token", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     desktopSessionCookie,
				Value:    d.token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			// Serve index.html directly (200 OK) with no 302 redirect roundtrip;
			// app.js scrubs ?token= from location via history.replaceState.
			r2 := r.Clone(r.Context())
			r2.URL.RawQuery = ""
			w.Header().Set("Cache-Control", "no-store")
			staticServer.ServeHTTP(w, r2)
			return
		}
		if !d.isAuthenticated(r) {
			http.Error(w, "Silo Desktop: unauthorized session.", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		staticServer.ServeHTTP(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !d.validHostHeader(r.Host) {
			http.Error(w, "Forbidden Host header", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func tryHandoffExistingDesktopInstance(instanceFile string) bool {
	raw, err := os.ReadFile(instanceFile)
	if err != nil {
		return false
	}
	var rec desktopInstanceRecord
	if err := json.Unmarshal(raw, &rec); err != nil || rec.ControlURL == "" || rec.LaunchURL == "" {
		return false
	}
	client := &http.Client{Timeout: 450 * time.Millisecond}
	resp, err := client.Get(rec.ControlURL + "/api/desktop/ping?focus=1")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var pingPayload struct {
		Native bool `json:"native"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&pingPayload)
	if !pingPayload.Native && !hasEmbeddedNativeWebView() {
		_ = openSystemURL(rec.LaunchURL)
	}
	return true
}

func runDesktopApp(ctx context.Context) error {
	applyAugmentedPathProcessWide()

	cfgDir, err := defaultDesktopConfigDir()
	if err != nil {
		return err
	}
	instanceFile := filepath.Join(cfgDir, "desktop-instance.json")
	if tryHandoffExistingDesktopInstance(instanceFile) {
		return nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	quitAll := func() {
		requestNativeDesktopQuit()
		cancel()
	}

	ds, err := newDesktopServer(cfgDir, quitAll)
	if err != nil {
		return err
	}
	cleanupOnce := sync.OnceFunc(func() {
		ds.stopServer()
		_ = os.Remove(instanceFile)
	})
	defer cleanupOnce()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("unable to bind local desktop control port: %w", err)
	}
	ds.controlPort = ln.Addr().(*net.TCPAddr).Port

	controlURL := fmt.Sprintf("http://127.0.0.1:%d", ds.controlPort)
	launchURL := fmt.Sprintf("%s/?token=%s", controlURL, ds.token)

	recBytes, _ := json.MarshalIndent(desktopInstanceRecord{
		PID:        os.Getpid(),
		ControlURL: controlURL,
		LaunchURL:  launchURL,
	}, "", "  ")
	_ = os.WriteFile(instanceFile, recBytes, 0o600)

	if ds.cfg.AutoStart {
		ds.mu.Lock()
		freePort := findAvailableDesktopPort(ds.cfg.Port, ds.cfg.AllowLAN)
		if freePort != ds.cfg.Port {
			ds.logs.Addf("Port %d was busy; switched automatically to port %d", ds.cfg.Port, freePort)
			ds.cfg.Port = freePort
			_ = ds.saveConfigLocked()
		}
		ds.mu.Unlock()
		_ = ds.applyAndRunInProcess(true)
	} else {
		updateNativeTrayState(false, ds.cfg.Port, filepath.Base(ds.cfg.BaseDir))
	}

	controlSrv := &http.Server{
		Handler:           ds.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		<-runCtx.Done()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = controlSrv.Shutdown(shutCtx)
	}()

	if hasEmbeddedNativeWebView() && os.Getenv("SILO_DESKTOP_HEADLESS") != "1" {
		go func() {
			if err := controlSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("desktop control server error: %v", err)
				requestNativeDesktopQuit()
			}
		}()
		return runNativeDesktopUI(runCtx, launchURL, ds, cleanupOnce)
	}

	if err := controlSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
