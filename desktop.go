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
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const desktopSessionCookie = "silo_desktop_session"

// DesktopConfig stores the user's persistent Desktop Wrapper preferences in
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

// DesktopApplyRequest wraps DesktopConfig with an optional Restart flag.
type DesktopApplyRequest struct {
	DesktopConfig
	Restart *bool `json:"restart,omitempty"`
}

// DesktopQuickDir represents a 1-click user folder shortcut (Downloads, Movies, Music, etc.).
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
	Version      string            `json:"version"`
	OS           string            `json:"os"`
	Config       DesktopConfig     `json:"config"`
	Running      bool              `json:"running"`
	PID          int               `json:"pid"`
	LastError    string            `json:"lastError,omitempty"`
	ServerURL    string            `json:"serverUrl"`
	LANURL       string            `json:"lanUrl,omitempty"`
	LANIP        string            `json:"lanIp,omitempty"`
	HasFFmpeg    bool              `json:"hasFfmpeg"`
	HasFFprobe   bool              `json:"hasFfprobe"`
	NativePicker bool              `json:"nativePicker"`
	QuickDirs    []DesktopQuickDir `json:"quickDirs"`
	Health       map[string]any    `json:"health,omitempty"`
	CLIPreview   string            `json:"cliPreview"`
	Logs         []string          `json:"logs"`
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
	_, _ = r.Write([]byte(fmt.Sprintf(format, args...) + "\n"))
}

type managedChild struct {
	cmd      *exec.Cmd
	done     chan struct{}
	stopping bool
}

type desktopServer struct {
	mu           sync.Mutex
	configDir    string
	binaryPath   string
	token        string
	controlPort  int
	cfg          DesktopConfig
	child        *managedChild
	lastError    string
	logs         *desktopLogRing
	quitFn       func()
	folderPicker func(initialDir string) (path string, cancelled bool, supported bool, err error)
	httpClient   *http.Client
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

func newDesktopServer(configDir, binaryPath string, quitFn func()) (*desktopServer, error) {
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, err
	}
	tok, err := generateDesktopToken()
	if err != nil {
		return nil, err
	}
	ds := &desktopServer{
		configDir:    configDir,
		binaryPath:   binaryPath,
		token:        tok,
		cfg:          defaultDesktopConfig(),
		logs:         newDesktopLogRing(140),
		quitFn:       quitFn,
		folderPicker: pickFolderNativeOS,
		httpClient:   &http.Client{Timeout: 800 * time.Millisecond},
	}
	ds.loadSavedConfig()
	return ds, nil
}

func (d *desktopServer) configFilePath() string {
	return filepath.Join(d.configDir, "desktop.json")
}

func (d *desktopServer) instanceFilePath() string {
	return filepath.Join(d.configDir, "desktop-instance.json")
}

func (d *desktopServer) loadSavedConfig() {
	raw, err := os.ReadFile(d.configFilePath())
	if err != nil {
		return
	}
	var loaded DesktopConfig
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if norm, err := normalizeDesktopConfig(loaded, nil); err == nil {
		d.cfg = norm
		return
	}
	// If the previously saved folder was moved/unmounted, keep other settings
	// and fall back safely to defaultDesktopBaseDir.
	loaded.BaseDir = defaultDesktopBaseDir()
	if norm, err := normalizeDesktopConfig(loaded, nil); err == nil {
		d.cfg = norm
	}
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
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			if !ip4.IsPrivate() {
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

func buildChildArgs(cfg DesktopConfig, lanIP string) []string {
	bindHost := "127.0.0.1"
	if cfg.AllowLAN {
		bindHost = "0.0.0.0"
	}
	args := []string{
		"-desktop=false",
		"-base=" + cfg.BaseDir,
		fmt.Sprintf("-host=%s:%d", bindHost, cfg.Port),
		fmt.Sprintf("-readonly=%t", cfg.ReadOnly),
		fmt.Sprintf("-dlna=%t", cfg.DLNA),
		fmt.Sprintf("-subsonic=%t", cfg.Subsonic),
		fmt.Sprintf("-webdav=%t", cfg.WebDAV),
		fmt.Sprintf("-inbox=%t", cfg.Inbox),
		fmt.Sprintf("-remux=%t", cfg.Remux),
		fmt.Sprintf("-probe=%t", cfg.Probe),
		fmt.Sprintf("-s3-api=%t", cfg.S3API),
		fmt.Sprintf("-sync=%d", cfg.SyncSec),
	}
	if cfg.DLNAName != "" {
		args = append(args, "-dlna-name="+cfg.DLNAName)
	}
	if cfg.APIKey != "" {
		args = append(args, "-apikey="+cfg.APIKey)
	}
	if cfg.AllowLAN && lanIP != "" {
		args = append(args, fmt.Sprintf("-external-url=http://%s:%d", lanIP, cfg.Port))
	}
	return args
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

func (d *desktopServer) stopChildLocked() {
	mc := d.child
	if mc == nil {
		return
	}
	mc.stopping = true
	d.child = nil
	d.mu.Unlock()

	if mc.cmd.Process != nil {
		_ = signalGracefulStop(mc.cmd.Process)
		select {
		case <-mc.done:
		case <-time.After(1500 * time.Millisecond):
			_ = mc.cmd.Process.Kill()
			<-mc.done
		}
	} else {
		<-mc.done
	}

	d.mu.Lock()
}

func (d *desktopServer) restartChild() error {
	d.mu.Lock()
	d.stopChildLocked()

	cfg := d.cfg
	lanIP := detectPrimaryLANIP()
	args := buildChildArgs(cfg, lanIP)
	cmd := exec.Command(d.binaryPath, args...)
	configureChildProcAttr(cmd)
	cmd.Env = augmentDesktopEnv(os.Environ())
	cmd.Stdout = d.logs
	cmd.Stderr = d.logs

	d.logs.Addf("[desktop] Starting silo on port %d -> %s", cfg.Port, cfg.BaseDir)
	if err := cmd.Start(); err != nil {
		d.lastError = err.Error()
		d.logs.Addf("[desktop] Failed to start silo: %v", err)
		d.mu.Unlock()
		return err
	}

	mc := &managedChild{
		cmd:  cmd,
		done: make(chan struct{}),
	}
	d.child = mc
	d.lastError = ""
	d.mu.Unlock()

	go func(tracked *managedChild) {
		waitErr := tracked.cmd.Wait()
		close(tracked.done)

		d.mu.Lock()
		defer d.mu.Unlock()
		if d.child == tracked {
			d.child = nil
			if !tracked.stopping && waitErr != nil {
				d.lastError = fmt.Sprintf("silo exited: %v", waitErr)
				d.logs.Addf("[desktop] silo exited unexpectedly: %v", waitErr)
			}
		}
	}(mc)

	healthURL := fmt.Sprintf("http://127.0.0.1:%d/health", cfg.Port)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-mc.done:
			d.mu.Lock()
			errMsg := d.lastError
			if errMsg == "" {
				errMsg = "silo exited immediately (check if port is already in use)"
				d.lastError = errMsg
			}
			d.mu.Unlock()
			return errors.New(errMsg)
		default:
		}
		if _, ok := d.fetchChildHealth(healthURL); ok {
			return nil
		}
		time.Sleep(40 * time.Millisecond)
	}
	return nil
}

func (d *desktopServer) stopChild() {
	d.mu.Lock()
	d.stopChildLocked()
	d.logs.Addf("[desktop] Stopped silo server")
	d.mu.Unlock()
}

func (d *desktopServer) fetchChildHealth(healthURL string) (map[string]any, bool) {
	resp, err := d.httpClient.Get(healthURL)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var payload map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return nil, false
	}
	return payload, true
}

func (d *desktopServer) buildStatus() DesktopStatusResponse {
	d.mu.Lock()
	cfg := d.cfg
	running := d.child != nil && d.child.cmd != nil && d.child.cmd.Process != nil
	pid := 0
	if running {
		pid = d.child.cmd.Process.Pid
	}
	lastErr := d.lastError
	d.mu.Unlock()

	lanIP := detectPrimaryLANIP()
	serverURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	lanURL := ""
	if cfg.AllowLAN && lanIP != "" {
		lanURL = fmt.Sprintf("http://%s:%d", lanIP, cfg.Port)
	}

	var health map[string]any
	if running {
		if h, ok := d.fetchChildHealth(serverURL + "/health"); ok {
			health = h
		}
	}

	return DesktopStatusResponse{
		Version:      Version(),
		OS:           runtime.GOOS,
		Config:       cfg,
		Running:      running,
		PID:          pid,
		LastError:    lastErr,
		ServerURL:    serverURL,
		LANURL:       lanURL,
		LANIP:        lanIP,
		HasFFmpeg:    hasFFmpeg(),
		HasFFprobe:   hasFFprobe(),
		NativePicker: nativePickerAvailable(),
		QuickDirs:    discoverQuickDirs(),
		Health:       health,
		CLIPreview:   formatCLIPreview(cfg),
		Logs:         d.logs.Snapshot(),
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
	writeDesktopJSON(w, status, map[string]any{
		"error": msg,
	})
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
		writeDesktopJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"pid":     os.Getpid(),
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

	mux.HandleFunc("/api/desktop/apply", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var req DesktopApplyRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeDesktopError(w, http.StatusBadRequest, "Invalid JSON configuration payload")
			return
		}
		d.mu.Lock()
		prevRecent := d.cfg.RecentDirs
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

		shouldRestart := true
		if req.Restart != nil {
			shouldRestart = *req.Restart
		}
		if shouldRestart {
			_ = d.restartChild()
		}
		writeDesktopJSON(w, http.StatusOK, d.buildStatus())
	}))

	mux.HandleFunc("/api/desktop/start", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		_ = d.restartChild()
		writeDesktopJSON(w, http.StatusOK, d.buildStatus())
	}))

	mux.HandleFunc("/api/desktop/stop", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		d.stopChild()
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

		var urlOrPath string
		switch body.Target {
		case "folder":
			urlOrPath = cfg.BaseDir
		case "webdav":
			urlOrPath = fmt.Sprintf("http://127.0.0.1:%d/webdav/", cfg.Port)
		default:
			urlOrPath = fmt.Sprintf("http://127.0.0.1:%d%s", cfg.Port, normalizeUIStyle(cfg.UIStyle))
		}
		if err := openSystemURL(urlOrPath); err != nil {
			writeDesktopError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": urlOrPath})
	}))

	mux.HandleFunc("/api/desktop/quit", requireAuth(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		d.stopChild()
		_ = os.Remove(d.instanceFilePath())
		writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
		if d.quitFn != nil {
			go func() {
				time.Sleep(80 * time.Millisecond)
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
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if !d.isAuthenticated(r) {
			http.Error(w, "Silo Desktop Wrapper: launch Silo from the desktop app icon or run 'silo -desktop'.", http.StatusUnauthorized)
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
	resp, err := client.Get(rec.ControlURL + "/api/desktop/ping")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	_ = openSystemURL(rec.LaunchURL)
	return true
}

func applyAugmentedPathProcessWide() {
	for _, kv := range augmentDesktopEnv(os.Environ()) {
		if strings.HasPrefix(kv, "PATH=") {
			_ = os.Setenv("PATH", strings.TrimPrefix(kv, "PATH="))
			break
		}
	}
}

func runDesktopApp(ctx context.Context) error {
	applyAugmentedPathProcessWide()

	cfgDir, err := defaultDesktopConfigDir()
	if err != nil {
		return err
	}
	instanceFile := filepath.Join(cfgDir, "desktop-instance.json")
	if tryHandoffExistingDesktopInstance(instanceFile) {
		fmt.Println("Silo Desktop is already running; focused existing control panel.")
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("unable to locate silo executable: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ds, err := newDesktopServer(cfgDir, exePath, cancel)
	if err != nil {
		return err
	}
	defer func() {
		ds.stopChild()
		_ = os.Remove(instanceFile)
	}()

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
		if err := ds.restartChild(); err != nil {
			log.Printf("initial silo server start warning: %v", err)
		}
	}

	srv := &http.Server{
		Handler:           ds.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		<-runCtx.Done()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}()

	fmt.Printf("Silo Desktop Wrapper v%s listening on %s\n", Version(), controlURL)
	_ = openSystemURL(launchURL)

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
