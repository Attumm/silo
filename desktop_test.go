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
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestDesktopWrapper_SecurityAndTokenAuth(t *testing.T) {
	t.Setenv("SILO_DESKTOP_NO_OPEN", "1")
	cfgDir := t.TempDir()
	ds, err := newDesktopServer(cfgDir, "/bin/echo", nil)
	if err != nil {
		t.Fatalf("newDesktopServer: %v", err)
	}
	ds.controlPort = 45123
	h := ds.handler()

	// 1. DNS-rebinding check: spoofed Host header must be rejected with 403 even with valid token.
	reqEvil := httptest.NewRequest(http.MethodGet, "/api/desktop/status", nil)
	reqEvil.Host = "evil.attacker.invalid:45123"
	reqEvil.Header.Set("X-Silo-Desktop-Token", ds.token)
	recEvil := httptest.NewRecorder()
	h.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on non-loopback Host header, got %d", recEvil.Code)
	}

	// 2. Unauthenticated requests to / and /api/desktop/* (except ping) must return 401.
	for _, target := range []string{"/", "/api/desktop/status", "/api/desktop/dirs"} {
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

	// 4. Valid /?token=... sets HttpOnly SameSite=Strict cookie and redirects to /.
	reqLaunch := httptest.NewRequest(http.MethodGet, "/?token="+ds.token, nil)
	reqLaunch.Host = "127.0.0.1:45123"
	recLaunch := httptest.NewRecorder()
	h.ServeHTTP(recLaunch, reqLaunch)
	if recLaunch.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on valid token launch, got %d", recLaunch.Code)
	}
	cookies := recLaunch.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != desktopSessionCookie || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly %s cookie, got %+v", desktopSessionCookie, cookies)
	}

	// 5. Subsequent GET / with session cookie serves embedded Desktop Wrapper UI.
	reqRoot := httptest.NewRequest(http.MethodGet, "/", nil)
	reqRoot.Host = "127.0.0.1:45123"
	reqRoot.AddCookie(cookies[0])
	recRoot := httptest.NewRecorder()
	h.ServeHTTP(recRoot, reqRoot)
	if recRoot.Code != http.StatusOK {
		t.Fatalf("GET / with cookie: got %d, want 200", recRoot.Code)
	}
	body := recRoot.Body.String()
	for _, want := range []string{"Silo Desktop", "Choose Folder", "Capabilities", "/app.js"} {
		if !strings.Contains(body, want) {
			t.Fatalf("Desktop UI HTML missing %q", want)
		}
	}

	// 6. Loopback /api/desktop/ping succeeds on GET and rejects POST.
	reqPing := httptest.NewRequest(http.MethodGet, "/api/desktop/ping", nil)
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

	ds, err := newDesktopServer(cfgDir, "/bin/echo", nil)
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

	// 1. Visual folder browser hides dot-folders by default and shows them with showHidden=1.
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

	// 2. Validation rejects regular file as BaseDir and out-of-range port.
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

	// 3. Native folder picker hook & open-external endpoint.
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

	// 4. Persist config (restart=false) and verify reload from disk + single-instance handoff.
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

	dsReloaded, err := newDesktopServer(cfgDir, "/bin/echo", nil)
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

func TestDesktopWrapper_RealSubprocessLifecycleE2E(t *testing.T) {
	t.Setenv("SILO_DESKTOP_NO_OPEN", "1")

	// Compile a real standalone Desktop-default silo binary (-X main.defaultDesktop=true)
	// to prove that packaged Desktop binaries spawn child silo servers (-desktop=false)
	// without recursing and respond on every toggled capability.
	binDir := t.TempDir()
	binName := "silo-desktop-test"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(binDir, binName)
	buildCmd := exec.Command("go", "build", "-ldflags=-X main.defaultDesktop=true", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build desktop test binary failed: %v\n%s", err, string(out))
	}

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

	var quitCalled atomic.Bool
	cfgDir := t.TempDir()
	ds, err := newDesktopServer(cfgDir, binPath, func() { quitCalled.Store(true) })
	if err != nil {
		t.Fatal(err)
	}
	defer ds.stopChild()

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

	childPort := freeLoopbackPort(t)

	// 1. Apply dirA with ReadOnly + WebDAV + OpenSubsonic + DLNA + S3 enabled.
	st1 := callDesktop(http.MethodPost, "/api/desktop/apply", DesktopConfig{
		BaseDir:  dirA,
		Port:     childPort,
		AllowLAN: false,
		ReadOnly: true,
		DLNA:     true,
		Subsonic: true,
		WebDAV:   true,
		S3API:    true,
		Remux:    true,
		SyncSec:  600,
		UIStyle:  "/modern/",
	})
	if !st1.Running || st1.PID <= 0 {
		t.Fatalf("expected child silo running after apply, got running=%v pid=%d err=%q logs=%v", st1.Running, st1.PID, st1.LastError, st1.Logs)
	}

	// Wait briefly for initial syncOnce inside child silo to populate Cache.
	childBase := fmt.Sprintf("http://127.0.0.1:%d", childPort)
	deadline := time.Now().Add(3 * time.Second)
	var listBody string
	for time.Now().Before(deadline) {
		resp, err := client.Get(childBase + "/list/")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if strings.Contains(string(b), "notes.txt") {
				listBody = string(b)
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !strings.Contains(listBody, "01 - Track.mp3") {
		t.Fatalf("child /list/ did not index dirA files: %s", listBody)
	}

	// Verify enabled protocol capabilities + ReadOnly lock on live child server.
	propReq, _ := http.NewRequest("PROPFIND", childBase+"/webdav/", nil)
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
		r, err := client.Get(childBase + ep)
		if err != nil {
			t.Fatalf("GET %s: %v", ep, err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status=%d, want 200", ep, r.StatusCode)
		}
	}

	upResp, err := client.Post(childBase+"/upload/", "application/octet-stream", strings.NewReader("blocked"))
	if err != nil {
		t.Fatal(err)
	}
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on /upload/ when ReadOnly=true, got %d", upResp.StatusCode)
	}

	// 2. Switch directory to dirB and toggle WebDAV/Subsonic OFF via /api/desktop/apply.
	st2 := callDesktop(http.MethodPost, "/api/desktop/apply", DesktopConfig{
		BaseDir:  dirB,
		Port:     childPort,
		AllowLAN: false,
		ReadOnly: true,
		DLNA:     false,
		Subsonic: false,
		WebDAV:   false,
		S3API:    false,
		SyncSec:  600,
	})
	if !st2.Running || st2.PID == 0 {
		t.Fatalf("expected child running on dirB, got %+v", st2)
	}

	var listBodyB string
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(childBase + "/list/")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if strings.Contains(string(b), "vacation.jpg") {
				listBodyB = string(b)
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !strings.Contains(listBodyB, "vacation.jpg") || strings.Contains(listBodyB, "notes.txt") {
		t.Fatalf("expected dirB catalog after folder switch, got: %s", listBodyB)
	}

	subOffResp, err := client.Get(childBase + "/rest/ping.view?f=json")
	if err != nil {
		t.Fatal(err)
	}
	subOffResp.Body.Close()
	if subOffResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on /rest/ping.view after toggling subsonic OFF, got %d", subOffResp.StatusCode)
	}

	// 3. Stop, Start, and Quit cleanly.
	stStopped := callDesktop(http.MethodPost, "/api/desktop/stop", nil)
	if stStopped.Running {
		t.Fatal("expected Running=false after /api/desktop/stop")
	}
	if _, err := client.Get(childBase + "/health"); err == nil {
		t.Fatal("expected child port to close after /api/desktop/stop")
	}

	stStarted := callDesktop(http.MethodPost, "/api/desktop/start", nil)
	if !stStarted.Running {
		t.Fatalf("expected Running=true after /api/desktop/start: %+v", stStarted)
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

	deadline = time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) && !quitCalled.Load() {
		time.Sleep(25 * time.Millisecond)
	}
	if !quitCalled.Load() {
		t.Fatal("expected quitFn callback to fire after /api/desktop/quit")
	}

	// Also verify runDesktopApp exits cleanly when its context is cancelled.
	runCfgDir := t.TempDir()
	t.Setenv("SILO_DESKTOP_CONFIG_DIR", runCfgDir)
	noAutoCfg := defaultDesktopConfig()
	noAutoCfg.BaseDir = dirB
	noAutoCfg.AutoStart = false
	cfgBytes, _ := json.Marshal(noAutoCfg)
	_ = os.WriteFile(filepath.Join(runCfgDir, "desktop.json"), cfgBytes, 0o600)

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Millisecond)
	defer cancel()
	if err := runDesktopApp(ctx); err != nil {
		t.Fatalf("runDesktopApp returned error on clean context cancel: %v", err)
	}
}
