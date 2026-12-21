package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/desktop/nativeui"
)

type failOnTouchStorage struct {
	calls atomic.Int64
	t     testing.TB
}

func (f *failOnTouchStorage) fail(op string) error {
	f.calls.Add(1)
	if f.t != nil {
		f.t.Errorf("ARCHITECTURAL VIOLATION: desktop explorer request invoked Storage.%s (must read 100%% from Snapshot)", op)
	}
	return errors.New("storage touch forbidden on Snapshot explorer path")
}

func (f *failOnTouchStorage) Walk(context.Context) (<-chan *catalog.File, error) {
	return nil, f.fail("Walk")
}
func (f *failOnTouchStorage) Open(context.Context, *catalog.File) (io.ReadSeekCloser, error) {
	return nil, f.fail("Open")
}
func (f *failOnTouchStorage) Put(context.Context, []string, string, io.Reader) (string, []string, error) {
	return "", nil, f.fail("Put")
}
func (f *failOnTouchStorage) Create(context.Context, []string, string, io.Reader) (string, []string, error) {
	return "", nil, f.fail("Create")
}
func (f *failOnTouchStorage) Delete(context.Context, *catalog.File) error {
	return f.fail("Delete")
}

func TestGranaryAmber_AuthReadonlyTraversalAndZeroSyscallSnapshot(t *testing.T) {
	t.Setenv("SILO_DESKTOP_NO_OPEN", "1")
	t.Setenv("SILO_DESKTOP_HEADLESS", "1")

	cfgDir := t.TempDir()
	shareDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(shareDir, "Movies"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shareDir, "Movies", "Solaris.mp4"), []byte("video-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shareDir, "notes.pdf"), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}

	ds, err := newDesktopServer(cfgDir, nil)
	if err != nil {
		t.Fatalf("newDesktopServer: %v", err)
	}
	defer ds.stopServer()
	ds.controlPort = 45234
	h := ds.handler()

	// 1. Fresh config starts in Empty State (BaseDir == "", Running == false).
	if ds.cfg.BaseDir != "" || ds.running {
		t.Fatalf("expected fresh desktop config to start in empty state, got baseDir=%q running=%v", ds.cfg.BaseDir, ds.running)
	}

	// 2. Auth required: all explorer & desktop endpoints reject unauthenticated requests with 401.
	unauthTargets := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/files"},
		{http.MethodGet, "/api/files/group"},
		{http.MethodGet, "/list/"},
		{http.MethodGet, "/detail/%2FMovies%2FSolaris.mp4"},
		{http.MethodGet, "/content/%2FMovies%2FSolaris.mp4"},
		{http.MethodGet, "/cycle/"},
		{http.MethodPost, "/api/desktop/theme"},
		{http.MethodPost, "/api/desktop/open-external"},
	}
	for _, tc := range unauthTargets {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Host = "127.0.0.1:45234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without auth: got %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	// 2b. Same-origin CSRF check on cookie-authenticated POST/DELETE:
	// Cross-port localhost (e.g. media port 8000), external origins, null Origin, cross-site Sec-Fetch-Site,
	// and missing Origin+Referer must all be rejected with 403 Forbidden, while same-origin control port succeeds.
	sessionCookie := &http.Cookie{Name: desktopSessionCookie, Value: ds.token}
	crossOriginCases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"cross-port localhost Origin", map[string]string{"Origin": "http://127.0.0.1:8000"}, http.StatusForbidden},
		{"external Origin", map[string]string{"Origin": "https://evil.attacker.invalid"}, http.StatusForbidden},
		{"null Origin", map[string]string{"Origin": "null"}, http.StatusForbidden},
		{"same-site cross-port Sec-Fetch-Site", map[string]string{"Origin": "http://127.0.0.1:45234", "Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"cross-site Sec-Fetch-Site", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"cross-port Referer without Origin", map[string]string{"Referer": "http://127.0.0.1:8000/"}, http.StatusForbidden},
		{"missing Origin and Referer", map[string]string{}, http.StatusForbidden},
		{"same-origin Origin header", map[string]string{"Origin": "http://127.0.0.1:45234", "Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"same-origin localhost Referer fallback", map[string]string{"Referer": "http://localhost:45234/"}, http.StatusOK},
	}
	for _, tc := range crossOriginCases {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/theme", strings.NewReader(`{"theme":"light"}`))
		req.Host = "127.0.0.1:45234"
		req.AddCookie(sessionCookie)
		for k, v := range tc.headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("cookie POST /api/desktop/theme (%s): got %d, want %d (%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}

	doReq := func(method, path string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rdr = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Host = "127.0.0.1:45234"
		req.Header.Set("X-Silo-Desktop-Token", ds.token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 3. Apply shared folder in ReadOnly mode with APIKey and populate Snapshot once.
	mediaPort := freeLoopbackPort(t)
	restartFalse := false
	applyRec := doReq(http.MethodPost, "/api/desktop/apply", DesktopApplyRequest{
		DesktopConfig: DesktopConfig{
			BaseDir:  shareDir,
			Port:     mediaPort,
			AllowLAN: false,
			ReadOnly: true,
			APIKey:   "granary-secret",
			WebUI:    boolPtr(true),
			DLNA:     false,
			WebDAV:   true,
			RSS:      boolPtr(true),
			OPDS:     boolPtr(true),
			S3API:    false,
		},
		Restart: &restartFalse,
	}, nil)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", applyRec.Code, applyRec.Body.String())
	}

	// Run exactly ONE SyncOnce pass to build the Snapshot.
	realStore := ds.srv.Store()
	ds.syncer.SetStorage(realStore)
	ds.syncer.SyncOnce(context.Background())
	if ds.cat.Length() == 0 {
		t.Fatal("expected populated Snapshot after SyncOnce")
	}

	// 4. Readonly respected: DELETE /content/ on control plane must be blocked with 403 even with valid APIKey.
	delRO := doReq(http.MethodDelete, "/content/%2Fnotes.pdf", nil, map[string]string{"X-API-Key": "granary-secret"})
	if delRO.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on DELETE when ReadOnly=true, got %d (%s)", delRO.Code, delRO.Body.String())
	}

	// Switch ReadOnly=false while keeping APIKey="granary-secret": missing key -> 401, valid key -> allowed.
	ds.settings.PutString("readonly", "false")
	delNoKey := doReq(http.MethodDelete, "/content/%2Fnotes.pdf", nil, nil)
	if delNoKey.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on DELETE when APIKey is required and missing, got %d", delNoKey.Code)
	}
	ds.settings.PutString("readonly", "true")

	// 5. ZERO-SYSCALL SNAPSHOT PROOF:
	// Mutate the backing directory on disk (create unindexed_after_sync.txt and delete Solaris.mp4)
	// AND arm failOnTouchStorage so ANY per-request filesystem/storage call fails immediately.
	if err := os.WriteFile(filepath.Join(shareDir, "unindexed_after_sync.txt"), []byte("new-on-disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(shareDir, "Movies", "Solaris.mp4")); err != nil {
		t.Fatal(err)
	}

	trap := &failOnTouchStorage{t: t}
	ds.srv.SetStorage(trap)
	ds.syncer.SetStorage(trap)

	// Explorer endpoints must still serve Solaris.mp4 from Snapshot and NOT show unindexed_after_sync.txt!
	filesRec := doReq(http.MethodGet, "/api/files?orderby=name", nil, nil)
	if filesRec.Code != http.StatusOK {
		t.Fatalf("GET /api/files failed: %d", filesRec.Code)
	}
	filesBody := filesRec.Body.String()
	if !strings.Contains(filesBody, "Solaris.mp4") || !strings.Contains(filesBody, "notes.pdf") {
		t.Fatalf("Snapshot /api/files missing expected items: %s", filesBody)
	}
	if strings.Contains(filesBody, "unindexed_after_sync.txt") {
		t.Fatalf("/api/files leaked unindexed disk file before next sync cycle: %s", filesBody)
	}

	detailRec := doReq(http.MethodGet, "/detail/%2FMovies%2FSolaris.mp4", nil, nil)
	if detailRec.Code != http.StatusOK || !strings.Contains(detailRec.Body.String(), "Solaris.mp4") {
		t.Fatalf("Snapshot /detail/ failed: %d %s", detailRec.Code, detailRec.Body.String())
	}

	headRec := doReq(http.MethodHead, "/content/%2FMovies%2FSolaris.mp4", nil, nil)
	if headRec.Code != http.StatusOK {
		t.Fatalf("Snapshot HEAD /content/ failed: %d", headRec.Code)
	}

	// Reveal in Finder resolves through Snapshot with zero syscalls, and rejects path traversal!
	revealOK := doReq(http.MethodPost, "/api/desktop/open-external", map[string]string{
		"target": "reveal",
		"relKey": "/Movies/Solaris.mp4",
	}, nil)
	if revealOK.Code != http.StatusOK {
		t.Fatalf("reveal valid Snapshot key failed: %d %s", revealOK.Code, revealOK.Body.String())
	}

	for _, badRel := range []string{"../../etc/passwd", "/Movies/../../../etc/passwd", `..\..\Windows\System32`} {
		revBad := doReq(http.MethodPost, "/api/desktop/open-external", map[string]string{
			"target": "reveal",
			"relKey": badRel,
		}, nil)
		if revBad.Code != http.StatusBadRequest && revBad.Code != http.StatusNotFound {
			t.Fatalf("reveal traversal %q: got %d, want 400/404", badRel, revBad.Code)
		}
	}

	revUnindexed := doReq(http.MethodPost, "/api/desktop/open-external", map[string]string{
		"target": "reveal",
		"relKey": "/unindexed_after_sync.txt",
	}, nil)
	if revUnindexed.Code != http.StatusNotFound {
		t.Fatalf("reveal unindexed file must return 404 from Snapshot without os.Stat, got %d", revUnindexed.Code)
	}

	for _, travURL := range []string{"/detail/..%2F..%2Fetc%2Fpasswd", "/content/..%2F..%2Fetc%2Fpasswd"} {
		trRec := doReq(http.MethodGet, travURL, nil, nil)
		if trRec.Code != http.StatusNotFound {
			t.Fatalf("GET %s: got %d, want 404", travURL, trRec.Code)
		}
	}

	if gotCalls := trap.calls.Load(); gotCalls != 0 {
		t.Fatalf("expected 0 Storage calls across explorer & reveal requests, got %d", gotCalls)
	}

	// Restore real storage and run the next sync cycle: Snapshot now reflects the disk changes!
	ds.srv.SetStorage(realStore)
	ds.syncer.SetStorage(realStore)
	ds.syncer.SyncOnce(context.Background())

	afterSyncRec := doReq(http.MethodGet, "/api/files", nil, nil)
	afterBody := afterSyncRec.Body.String()
	if !strings.Contains(afterBody, "unindexed_after_sync.txt") || strings.Contains(afterBody, "Solaris.mp4") {
		t.Fatalf("expected Snapshot to update after SyncOnce, got: %s", afterBody)
	}

	// 6. Verify manual theme override persistence, Sharing feed toggles (webUi, rss, opds), QR SVG colors, and embedded icons.
	themeRec := doReq(http.MethodPost, "/api/desktop/theme", map[string]string{"theme": "dark"}, nil)
	if themeRec.Code != http.StatusOK {
		t.Fatalf("POST /api/desktop/theme failed: %d", themeRec.Code)
	}
	reloaded, err := newDesktopServer(cfgDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.cfg.Theme != "dark" {
		t.Fatalf("expected persisted theme 'dark', got %q", reloaded.cfg.Theme)
	}

	qrLight := doReq(http.MethodGet, "/api/desktop/qr.svg?text=http://192.168.1.20:8000/&theme=light", nil, nil)
	qrDark := doReq(http.MethodGet, "/api/desktop/qr.svg?text=http://192.168.1.20:8000/&theme=dark", nil, nil)
	if !strings.Contains(qrLight.Body.String(), `fill="#FFFFFF"`) || !strings.Contains(qrLight.Body.String(), `fill="#1C1917"`) {
		t.Fatalf("light QR SVG missing Granary Amber colors: %s", qrLight.Body.String())
	}
	if !strings.Contains(qrDark.Body.String(), `fill="#F5F0E8"`) || !strings.Contains(qrDark.Body.String(), `fill="#1C1917"`) {
		t.Fatalf("dark QR SVG missing #F5F0E8/#1C1917 colors: %s", qrDark.Body.String())
	}

	// Toggle WebUI, RSS, OPDS off and verify d.srv enforces 404 on /, /list/rss/, /list/opds/.
	ds.settings.PutString("webui", "false")
	ds.settings.PutString("rss", "false")
	ds.settings.PutString("opds", "false")
	for _, ep := range []string{"/", "/legacy/", "/list/rss/", "/list/opds/"} {
		rec := httptest.NewRecorder()
		ds.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ep, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on %s when toggled off, got %d", ep, rec.Code)
		}
	}

	// Verify embedded tray templates & white Windows tray decoding.
	if len(nativeui.Tray16PNG) == 0 || len(nativeui.Tray22PNG) == 0 || len(nativeui.Tray32PNG) == 0 || len(nativeui.Icon16PNG) == 0 {
		t.Fatal("expected non-empty embedded tray and 16px icon assets in nativeui")
	}
	w, hPx, whitePixels, err := nativeui.DecodeIconBGRA(nativeui.Tray22PNG, true)
	if err != nil || w != 22 || hPx != 22 {
		t.Fatalf("DecodeIconBGRA(Tray22PNG): w=%d h=%d err=%v", w, hPx, err)
	}
	foundOpaqueWhite := false
	for _, px := range whitePixels {
		if (px >> 24) >= 200 {
			r := (px >> 16) & 0xFF
			g := (px >> 8) & 0xFF
			b := px & 0xFF
			if r == g && g == b && r >= 200 {
				foundOpaqueWhite = true
			}
		}
	}
	if !foundOpaqueWhite {
		t.Fatal("expected white pixels in Windows white tray template decode")
	}
}
