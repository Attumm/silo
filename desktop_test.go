package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freeLoopbackPort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestQRCodeGenerator_StandardsCompliantSVG(t *testing.T) {
	if _, err := RenderQRSVG(""); err == nil {
		t.Fatal("expected error on empty QR payload")
	}
	tooLong := strings.Repeat("https://example.com/", 10)
	if _, err := RenderQRSVG(tooLong); err == nil {
		t.Fatal("expected error on >134 byte QR payload")
	}

	for _, sample := range []string{
		"http://127.0.0.1:8000/modern/",
		"http://192.168.1.42:8000/modern/",
		"http://10.0.0.155:18443/themeforest/?q=movies",
	} {
		svg, err := RenderQRSVG(sample)
		if err != nil {
			t.Fatalf("RenderQRSVG(%q) failed: %v", sample, err)
		}
		if !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, "<path ") || !strings.HasSuffix(svg, "</svg>") {
			t.Fatalf("invalid SVG structure for %q", sample)
		}
	}
}

func TestDesktopWrapper_SecurityAndTokenAuth(t *testing.T) {
	t.Setenv("SILO_DESKTOP_NO_OPEN", "1")
	cfgDir := t.TempDir()
	ds, err := newDesktopServer(cfgDir, nil)
	if err != nil {
		t.Fatalf("newDesktopServer: %v", err)
	}
	ds.controlPort = 45123
	h := ds.handler()

	// 1. DNS-rebinding check: spoofed Host header must return 403 even with valid token.
	reqEvil := httptest.NewRequest(http.MethodGet, "/api/desktop/status", nil)
	reqEvil.Host = "evil.attacker.invalid:45123"
	reqEvil.Header.Set("X-Silo-Desktop-Token", ds.token)
	recEvil := httptest.NewRecorder()
	h.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on non-loopback Host header, got %d", recEvil.Code)
	}

	// 2. Unauthenticated requests must return 401.
	for _, target := range []string{"/", "/api/desktop/status", "/api/desktop/dirs", "/api/desktop/qr.svg"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = "127.0.0.1:45123"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s without token: got %d, want 401", target, rec.Code)
		}
	}

	// 3. Invalid launch token on /?token=... must return 403.
	reqBadTok := httptest.NewRequest(http.MethodGet, "/?token=wrong-token", nil)
	reqBadTok.Host = "127.0.0.1:45123"
	recBadTok := httptest.NewRecorder()
	h.ServeHTTP(recBadTok, reqBadTok)
	if recBadTok.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong launch token, got %d", recBadTok.Code)
	}

	// 4. Valid /?token=... sets HttpOnly SameSite=Strict cookie and directly serves 200 OK index.html.
	reqLaunch := httptest.NewRequest(http.MethodGet, "/?token="+ds.token, nil)
	reqLaunch.Host = "127.0.0.1:45123"
	recLaunch := httptest.NewRecorder()
	h.ServeHTTP(recLaunch, reqLaunch)
	if recLaunch.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on valid token launch, got %d", recLaunch.Code)
	}
	cookies := recLaunch.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != desktopSessionCookie || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly %s cookie, got %+v", desktopSessionCookie, cookies)
	}
	body := recLaunch.Body.String()
	for _, want := range []string{"Choose Folder", "Capabilities", "Phone Wi-Fi QR", "Mount Drive"} {
		if !strings.Contains(body, want) {
			t.Fatalf("Desktop Wrapper HTML missing %q", want)
		}
	}

	// 5. QR SVG endpoint returns valid image/svg+xml with session cookie.
	reqQR := httptest.NewRequest(http.MethodGet, "/api/desktop/qr.svg?text=http://192.168.1.25:8000/modern/", nil)
	reqQR.Host = "127.0.0.1:45123"
	reqQR.AddCookie(cookies[0])
	recQR := httptest.NewRecorder()
	h.ServeHTTP(recQR, reqQR)
	if recQR.Code != http.StatusOK || !strings.Contains(recQR.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("QR endpoint failed: %d %s", recQR.Code, recQR.Header().Get("Content-Type"))
	}

	// 6. Loopback /api/desktop/ping?focus=1 succeeds on GET and rejects POST.
	reqPing := httptest.NewRequest(http.MethodGet, "/api/desktop/ping?focus=1", nil)
	reqPing.Host = "localhost:45123"
	recPing := httptest.NewRecorder()
	h.ServeHTTP(recPing, reqPing)
	if recPing.Code != http.StatusOK || !strings.Contains(recPing.Body.String(), `"ok":true`) {
		t.Fatalf("GET /api/desktop/ping failed: %d %s", recPing.Code, recPing.Body.String())
	}
	reqPingPost := httptest.NewRequest(http.MethodPost, "/api/desktop/ping", nil)
	reqPingPost.Host = "localhost:45123"
	recPingPost := httptest.NewRecorder()
	h.ServeHTTP(recPingPost, reqPingPost)
	if recPingPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/desktop/ping: got %d, want 405", recPingPost.Code)
	}
}

func TestDesktopWrapper_DirectoryBrowserAndPersistence(t *testing.T) {
	t.Setenv("SILO_DESKTOP_NO_OPEN", "1")
	cfgDir := t.TempDir()
	rootDir := t.TempDir()
	moviesDir := filepath.Join(rootDir, "Movies")
	musicDir := filepath.Join(rootDir, "Music")
	hiddenDir := filepath.Join(rootDir, ".secret")
	plainFile := filepath.Join(rootDir, "notes.txt")

	for _, d := range []string{moviesDir, musicDir, hiddenDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(plainFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	ds, err := newDesktopServer(cfgDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(ds.handler())
	defer srv.Close()

	doAuth := func(method, path string, payload any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Silo-Desktop-Token", ds.token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	resp, raw := doAuth(http.MethodGet, "/api/desktop/dirs?path="+rootDir, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/desktop/dirs: %d %s", resp.StatusCode, string(raw))
	}
	var dirsRes DesktopDirsResponse
	if err := json.Unmarshal(raw, &dirsRes); err != nil {
		t.Fatal(err)
	}
	if len(dirsRes.Entries) != 2 || dirsRes.Entries[0].Name != "Movies" || dirsRes.Entries[1].Name != "Music" {
		t.Fatalf("unexpected visible subdirectories: %+v", dirsRes.Entries)
	}

	_, rawHidden := doAuth(http.MethodGet, "/api/desktop/dirs?path="+rootDir+"&showHidden=1", nil)
	var hiddenRes DesktopDirsResponse
	_ = json.Unmarshal(rawHidden, &hiddenRes)
	if len(hiddenRes.Entries) != 3 {
		t.Fatalf("expected 3 dirs with showHidden=1, got %+v", hiddenRes.Entries)
	}

	badFileResp, _ := doAuth(http.MethodPost, "/api/desktop/apply", map[string]any{
		"baseDir": plainFile,
		"port":    8000,
		"restart": false,
	})
	if badFileResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when baseDir is a file, got %d", badFileResp.StatusCode)
	}
	badPortResp, _ := doAuth(http.MethodPost, "/api/desktop/apply", map[string]any{
		"baseDir": moviesDir,
		"port":    70000,
		"restart": false,
	})
	if badPortResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid port 70000, got %d", badPortResp.StatusCode)
	}

	ds.folderPicker = func(initialDir string) (string, bool, bool, error) {
		return musicDir, false, true, nil
	}
	pickResp, pickRaw := doAuth(http.MethodPost, "/api/desktop/pick-dir", nil)
	if pickResp.StatusCode != http.StatusOK || !strings.Contains(string(pickRaw), "Music") {
		t.Fatalf("pick-dir failed: %d %s", pickResp.StatusCode, string(pickRaw))
	}
	ds.folderPicker = func(initialDir string) (string, bool, bool, error) {
		return "", false, true, errors.New("dialog unavailable")
	}
	pickErrResp, _ := doAuth(http.MethodPost, "/api/desktop/pick-dir", nil)
	if pickErrResp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 when picker errors, got %d", pickErrResp.StatusCode)
	}

	for _, target := range []string{"web", "folder", "webdav"} {
		openResp, _ := doAuth(http.MethodPost, "/api/desktop/open-external", map[string]string{"target": target})
		if openResp.StatusCode != http.StatusOK {
			t.Fatalf("open-external(%s) returned %d", target, openResp.StatusCode)
		}
	}

	restartFalse := false
	applyResp, applyRaw := doAuth(http.MethodPost, "/api/desktop/apply", DesktopApplyRequest{
		DesktopConfig: DesktopConfig{
			BaseDir:  moviesDir,
			Port:     18999,
			AllowLAN: true,
			ReadOnly: true,
			DLNA:     true,
			DLNAName: "Bedroom TV Silo",
			Subsonic: true,
			WebDAV:   true,
			Inbox:    true,
			Remux:    true,
			Probe:    true,
			S3API:    true,
			SyncSec:  120,
			APIKey:   "top-secret",
			UIStyle:  "/themeforest/",
		},
		Restart: &restartFalse,
	})
	if applyResp.StatusCode != http.StatusOK {
		t.Fatalf("apply failed: %d %s", applyResp.StatusCode, string(applyRaw))
	}

	dsReloaded, err := newDesktopServer(cfgDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dsReloaded.cfg.BaseDir != moviesDir || dsReloaded.cfg.Port != 18999 || dsReloaded.cfg.UIStyle != "/themeforest/" ||
		!dsReloaded.cfg.Inbox || !dsReloaded.cfg.S3API || dsReloaded.cfg.DLNAName != "Bedroom TV Silo" {
		t.Fatalf("reloaded DesktopConfig mismatch: %+v", dsReloaded.cfg)
	}

	instPath := filepath.Join(cfgDir, "desktop-instance.json")
	instBytes, _ := json.Marshal(desktopInstanceRecord{
		PID:        os.Getpid(),
		ControlURL: srv.URL,
		LaunchURL:  srv.URL + "/?token=" + ds.token,
	})
	if err := os.WriteFile(instPath, instBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if !tryHandoffExistingDesktopInstance(instPath) {
		t.Fatal("expected tryHandoffExistingDesktopInstance to detect running loopback instance")
	}
}

func TestDesktopWrapper_InProcessLifecycleE2E(t *testing.T) {
	t.Setenv("SILO_DESKTOP_NO_OPEN", "1")
	t.Setenv("SILO_DESKTOP_HEADLESS", "1")

	// Start the single background syncFiles loop in-process just as main() does,
	// and wait deterministically for it to exit on test cleanup so -race -shuffle=on
	// never races with subsequent tests.
	syncCtx, syncCancel := context.WithCancel(context.Background())
	syncDone := make(chan struct{})
	t.Cleanup(func() {
		syncCancel()
		<-syncDone
		desktopSyncPaused.Store(false)
	})

	dirA := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirA, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "Album", "01 - Track.mp3"), []byte("ID3-stub-audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirA, "notes.txt"), []byte("hello from dirA"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirB := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirB, "vacation.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9}, 0o644); err != nil {
		t.Fatal(err)
	}

	desktopSyncPaused.Store(true)
	setActiveStorage(&LocalStorage{Base: dirA})
	SETTINGS.Set("base", dirA, "test")
	SETTINGS.SetInt("sync", 600, "test")
	go func() {
		defer close(syncDone)
		syncFiles(syncCtx)
	}()

	var quitCalled atomic.Bool
	cfgDir := t.TempDir()
	ds, err := newDesktopServer(cfgDir, func() { quitCalled.Store(true) })
	if err != nil {
		t.Fatal(err)
	}
	defer ds.stopServer()

	controlSrv := httptest.NewServer(ds.handler())
	defer controlSrv.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	callDesktop := func(method, path string, body any) DesktopStatusResponse {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, controlSrv.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Silo-Desktop-Token", ds.token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s failed (%d): %s", method, path, resp.StatusCode, string(raw))
		}
		var st DesktopStatusResponse
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatalf("unmarshal status: %v (%s)", err, string(raw))
		}
		return st
	}

	siloPort := freeLoopbackPort(t)
	runTrue := true

	// 1. Start in-process silo on dirA with ReadOnly + WebDAV + OpenSubsonic + DLNA + S3.
	st1 := callDesktop(http.MethodPost, "/api/desktop/apply", DesktopApplyRequest{
		DesktopConfig: DesktopConfig{
			BaseDir:  dirA,
			Port:     siloPort,
			AllowLAN: false,
			ReadOnly: true,
			DLNA:     true,
			Subsonic: true,
			WebDAV:   true,
			S3API:    true,
			Remux:    true,
			SyncSec:  600,
			UIStyle:  "/modern/",
		},
		Restart: &runTrue,
	})
	if !st1.Running || !st1.InProcess || st1.PID != os.Getpid() {
		t.Fatalf("expected in-process silo running in PID %d, got running=%v inProcess=%v pid=%d err=%q",
			os.Getpid(), st1.Running, st1.InProcess, st1.PID, st1.LastError)
	}

	siloBase := fmt.Sprintf("http://127.0.0.1:%d", siloPort)
	listResp, err := client.Get(siloBase + "/list/")
	if err != nil {
		t.Fatalf("GET /list/: %v", err)
	}
	listBytes, _ := io.ReadAll(listResp.Body)
	listResp.Body.Close()
	if !strings.Contains(string(listBytes), "01 - Track.mp3") || !strings.Contains(string(listBytes), "notes.txt") {
		t.Fatalf("in-process /list/ missing dirA files: %s", string(listBytes))
	}

	propReq, _ := http.NewRequest("PROPFIND", siloBase+"/webdav/", nil)
	propReq.Header.Set("Depth", "1")
	propResp, err := client.Do(propReq)
	if err != nil {
		t.Fatal(err)
	}
	propResp.Body.Close()
	if propResp.StatusCode != http.StatusMultiStatus {
		t.Fatalf("WebDAV PROPFIND status=%d, want 207", propResp.StatusCode)
	}

	for _, ep := range []string{"/rest/ping.view?f=json", "/dlna/device.xml", "/s3/"} {
		r, err := client.Get(siloBase + ep)
		if err != nil {
			t.Fatalf("GET %s: %v", ep, err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status=%d, want 200", ep, r.StatusCode)
		}
	}

	upResp, err := client.Post(siloBase+"/upload/", "application/octet-stream", strings.NewReader("blocked"))
	if err != nil {
		t.Fatal(err)
	}
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on /upload/ when ReadOnly=true, got %d", upResp.StatusCode)
	}

	// 2. Switch directory in-process to dirB (same port, zero HTTP rebind!) and disable Subsonic/WebDAV.
	st2 := callDesktop(http.MethodPost, "/api/desktop/apply", DesktopApplyRequest{
		DesktopConfig: DesktopConfig{
			BaseDir:  dirB,
			Port:     siloPort,
			AllowLAN: false,
			ReadOnly: true,
			DLNA:     false,
			Subsonic: false,
			WebDAV:   false,
			S3API:    false,
			SyncSec:  600,
		},
		Restart: &runTrue,
	})
	if !st2.Running || st2.PID != os.Getpid() {
		t.Fatalf("expected in-process silo running on dirB, got %+v", st2)
	}

	listRespB, err := client.Get(siloBase + "/list/")
	if err != nil {
		t.Fatal(err)
	}
	listBytesB, _ := io.ReadAll(listRespB.Body)
	listRespB.Body.Close()
	if !strings.Contains(string(listBytesB), "vacation.jpg") || strings.Contains(string(listBytesB), "notes.txt") {
		t.Fatalf("expected dirB catalog immediately after in-process folder switch, got: %s", string(listBytesB))
	}

	subOffResp, err := client.Get(siloBase + "/rest/ping.view?f=json")
	if err != nil {
		t.Fatal(err)
	}
	subOffResp.Body.Close()
	if subOffResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on /rest/ping.view after toggling subsonic OFF in-process, got %d", subOffResp.StatusCode)
	}

	// 3. Exercise native tray menu callbacks in-process (folder switch + power toggle + mount/browser).
	ds.folderPicker = func(initialDir string) (string, bool, bool, error) {
		return dirA, false, true, nil
	}
	ds.trayPickAndApplyFolder()
	stAfterTrayPick := callDesktop(http.MethodGet, "/api/desktop/status", nil)
	if stAfterTrayPick.Config.BaseDir != dirA {
		t.Fatalf("expected trayPickAndApplyFolder to switch BaseDir to dirA, got %s", stAfterTrayPick.Config.BaseDir)
	}
	ds.trayMountWebDAV()
	ds.trayOpenBrowser()
	ds.trayTogglePower()
	stAfterTrayStop := callDesktop(http.MethodGet, "/api/desktop/status", nil)
	if stAfterTrayStop.Running {
		t.Fatal("expected trayTogglePower to stop running server")
	}

	// 4. Restart via /api/desktop/start, then quit cleanly.
	stRestart := callDesktop(http.MethodPost, "/api/desktop/start", nil)
	if !stRestart.Running {
		t.Fatal("expected Running=true after /api/desktop/start")
	}
	stManualStop := callDesktop(http.MethodPost, "/api/desktop/stop", nil)
	if stManualStop.Running {
		t.Fatal("expected Running=false after /api/desktop/stop")
	}
	if _, err := client.Get(siloBase + "/health"); err == nil {
		t.Fatal("expected in-process HTTP port to close after /api/desktop/stop")
	}

	reqQuit, _ := http.NewRequest(http.MethodPost, controlSrv.URL+"/api/desktop/quit", nil)
	reqQuit.Header.Set("X-Silo-Desktop-Token", ds.token)
	quitResp, err := client.Do(reqQuit)
	if err != nil {
		t.Fatal(err)
	}
	quitResp.Body.Close()
	if quitResp.StatusCode != http.StatusOK {
		t.Fatalf("quit returned %d", quitResp.StatusCode)
	}

	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) && !quitCalled.Load() {
		time.Sleep(20 * time.Millisecond)
	}
	if !quitCalled.Load() {
		t.Fatal("expected quitFn callback to fire after /api/desktop/quit")
	}

	// 5. Verify runDesktopApp + prepareDesktopInitialSettings clean lifecycle.
	runCfgDir := t.TempDir()
	t.Setenv("SILO_DESKTOP_CONFIG_DIR", runCfgDir)
	noAuto := defaultDesktopConfig()
	noAuto.BaseDir = dirB
	noAuto.AutoStart = false
	cfgBytes, _ := json.Marshal(noAuto)
	_ = os.WriteFile(filepath.Join(runCfgDir, "desktop.json"), cfgBytes, 0o600)

	prepareDesktopInitialSettings()
	t.Cleanup(func() {
		desktopSyncPaused.Store(false)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := runDesktopApp(ctx); err != nil {
		t.Fatalf("runDesktopApp returned error on clean context cancel: %v", err)
	}
}
