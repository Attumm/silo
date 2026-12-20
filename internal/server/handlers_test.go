package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/protocol/subsonic"
	"github.com/Attumm/silo/internal/storage"
	"github.com/Attumm/silo/internal/syncer"
)

type testEnv struct {
	cfg   *config.Settings
	cat   *catalog.CacheFiles
	store storage.Storage
	syn   *syncer.Syncer
	srv   *Server
	dir   string
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := config.NewDefault()
	cfg.Set("backend", "local", "test backend")
	cfg.Set("base", dir, "test base")
	cfg.Set("readonly", "false", "test readonly")
	cfg.Set("inbox", "false", "test inbox")
	cfg.Set("remux", "false", "test remux")
	cfg.Set("dlna", "false", "test dlna")
	cfg.Set("subsonic", "false", "test subsonic")
	cfg.Set("webdav", "false", "test webdav")
	cfg.Set("s3-api", "false", "test s3-api")
	cfg.Set("probe", "false", "test probe")
	cfg.Set("external-url", "not-set", "test external-url")
	cfg.Set("dlna-name", "not-set", "test dlna-name")
	cfg.Set("apikey", "not-set", "test apikey")
	cfg.Set("cors", "not-set", "test cors")

	cat := catalog.NewCacheFiles()
	store := &storage.LocalStorage{Base: dir, Cfg: cfg}
	syn := syncer.New(cfg, cat, store)
	srv := New(cfg, cat, store)
	return &testEnv{
		cfg:   cfg,
		cat:   cat,
		store: store,
		syn:   syn,
		srv:   srv,
		dir:   dir,
	}
}

func TestVersionAndHealthSurface(t *testing.T) {
	v := config.Version()
	if v == "" || v == "dev" {
		t.Fatalf("expected embedded semantic version, got %q", v)
	}
	banner := config.VersionBanner()
	if !strings.Contains(banner, "silo v"+v) || !strings.Contains(banner, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("unexpected VersionBanner: %q", banner)
	}

	prev := config.BuildVersionOverride()
	config.SetBuildVersion("v9.8.7")
	if got := config.Version(); got != "9.8.7" {
		config.SetBuildVersion(prev)
		t.Fatalf("Version() override = %q, want 9.8.7", got)
	}
	config.SetBuildVersion(prev)

	env := setupTestEnv(t)
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health status = %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal /health: %v", err)
	}
	if payload["version"] != v {
		t.Fatalf("/health version = %v, want %q", payload["version"], v)
	}
}

func TestReadOnlyCacheInvariantAndSyncLifecycle(t *testing.T) {
	env := setupTestEnv(t)

	// Upload a file via /upload/
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("uploadfile", "hello.txt")
	fw.Write([]byte("hello silo"))
	mw.WriteField("dirs[]", "notes")
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/upload/", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}

	// Strict read-only Cache invariant: HTTP upload MUST NOT mutate Cache directly!
	if env.cat.Length() != 0 {
		t.Fatalf("expected Cache to remain untouched (0) before SyncOnce, got %d", env.cat.Length())
	}

	// Background sync indexes storage into Cache
	env.syn.SyncOnce(context.Background())
	if env.cat.Length() == 0 {
		t.Fatal("expected Cache to be populated after SyncOnce")
	}

	// Verify /list/ returns flat %2F-encoded ContentURL and pre-slice Total-Items header
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/list/?page=1&pagesize=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	if gotTotal := rec.Header().Get("Total-Items"); gotTotal != "2" { // "notes" dir + "hello.txt"
		t.Fatalf("Total-Items = %q, want \"2\"", gotTotal)
	}

	// Delete file via DELETE /content/%2Fnotes%2Fhello.txt
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/content/%2Fnotes%2Fhello.txt", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204; body = %s", rec.Code, rec.Body.String())
	}

	// After next sync, file is gone
	env.syn.SyncOnce(context.Background())
	if _, ok := env.cat.Get("/notes/hello.txt"); ok {
		t.Fatal("expected /notes/hello.txt removed from Cache after SyncOnce")
	}
}

func TestPercentFilenameRangeAndShadowMeta(t *testing.T) {
	env := setupTestEnv(t)

	moviesDir := filepath.Join(env.dir, "movies")
	os.MkdirAll(moviesDir, 0o755)
	videoPath := filepath.Join(moviesDir, "100% real clip.mp4")
	os.WriteFile(videoPath, []byte("0123456789abcdef"), 0o644)
	os.WriteFile(videoPath+catalog.ShadowSuffix, []byte(`{"Title":"Real Clip","Tags":["demo","hd"]}`), 0o644)
	os.WriteFile(filepath.Join(moviesDir, "100% real clip.srt"), []byte("1\r\n00:00:01,250 --> 00:00:03,500\r\nHello world!\r\n"), 0o644)

	env.syn.SyncOnce(context.Background())

	f, ok := env.cat.Get("/movies/100% real clip.mp4")
	if !ok {
		t.Fatal("expected file with literal '%' in Cache")
	}
	lf := f.ListFile(env.cat.Load())
	if lf.Meta == nil || lf.Meta.Title != "Real Clip" {
		t.Fatalf("expected ShadowMeta loaded, got %+v", lf.Meta)
	}
	if lf.SubtitleURL == "" {
		t.Fatal("expected paired SubtitleURL on ListFile")
	}

	// Detail lookup via %2F-encoded URL with %25 literal percent
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, lf.DetailURL, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail %s failed: %d %s", lf.DetailURL, rec.Code, rec.Body.String())
	}

	// Byte-range request (VLC seeking probe)
	req := httptest.NewRequest(http.MethodGet, lf.ContentURL, nil)
	req.Header.Set("Range", "bytes=4-9")
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "456789" {
		t.Fatalf("range status=%d body=%q, want 206 \"456789\"", rec.Code, rec.Body.String())
	}

	// On-the-fly .srt -> WebVTT conversion
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, lf.SubtitleURL, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "WEBVTT") || !strings.Contains(rec.Body.String(), "00:00:01.250 --> 00:00:03.500") {
		t.Fatalf("unexpected vtt response: %d %q", rec.Code, rec.Body.String())
	}

	// VLC M3U8, XSPF (with <vlc:node> and sub-file), Single VLC, RSS, OPDS, and opt-in WebDAV
	env.cfg.Set("webdav", "true", "enable webdav for test")
	for _, tc := range []struct {
		method string
		url    string
		want   int
		substr string
	}{
		{http.MethodGet, "/list/m3u/?dirs=movies", http.StatusOK, "#EXTVLCOPT:sub-file="},
		{http.MethodGet, "/list/xspf/", http.StatusOK, `<vlc:node title="movies">`},
		{http.MethodGet, lf.VlcURL, http.StatusOK, "<vlc:option>sub-file="},
		{http.MethodGet, "/list/rss/?dirs=movies", http.StatusOK, "<enclosure"},
		{http.MethodGet, "/list/opds/", http.StatusOK, "http://opds-spec.org/acquisition"},
		{"PROPFIND", "/webdav/movies/", http.StatusMultiStatus, "100% real clip.mp4"},
	} {
		rec = httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.url, nil)
		r.Host = "silo.local:8000"
		env.srv.ServeHTTP(rec, r)
		if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.substr) {
			t.Fatalf("%s %s: status=%d (want %d), missing %q in:\n%s", tc.method, tc.url, rec.Code, tc.want, tc.substr, rec.Body.String())
		}
	}
}

func TestInboxAllowsDropboxWhileReadOnly(t *testing.T) {
	env := setupTestEnv(t)
	env.cfg.Set("readonly", "true", "ro")
	env.cfg.Set("inbox", "true", "inbox enabled")

	// Normal /upload/ blocked in read-only mode
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/upload/", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("/upload/ status = %d, want 403", rec.Code)
	}

	// /inbox/ permitted in read-only mode when -inbox=true
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("uploadfile", "drop.txt")
	fw.Write([]byte("drop payload"))
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/inbox/?user=alice", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("/inbox/ status = %d, want 201: %s", rec.Code, rec.Body.String())
	}

	env.syn.SyncOnce(context.Background())
	if _, ok := env.cat.Get("/inbox/alice/drop.txt"); !ok {
		t.Fatal("expected /inbox/alice/drop.txt indexed after SyncOnce")
	}
}

func TestBidirectionalS3AndReadThroughCacheLayer(t *testing.T) {
	// 1. Populate Silo and snapshot its outbound /s3/ responses (ListObjectsV2 + GetObject)
	upEnv := setupTestEnv(t)
	upEnv.cfg.Set("s3-api", "true", "enable s3-api for test")
	os.MkdirAll(filepath.Join(upEnv.dir, "docs"), 0o755)
	os.WriteFile(filepath.Join(upEnv.dir, "docs", "guide.txt"), []byte("cached from upstream s3"), 0o644)
	upEnv.syn.SyncOnce(context.Background())

	listRec := httptest.NewRecorder()
	upEnv.srv.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/s3/silo?list-type=2", nil))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), "<Key>docs/guide.txt</Key>") {
		t.Fatalf("outbound S3 ListObjectsV2 failed: %d %s", listRec.Code, listRec.Body.String())
	}

	objRec := httptest.NewRecorder()
	upEnv.srv.ServeHTTP(objRec, httptest.NewRequest(http.MethodGet, "/s3/silo/docs/guide.txt", nil))
	if objRec.Code != http.StatusOK || objRec.Body.String() != "cached from upstream s3" {
		t.Fatalf("outbound S3 GetObject failed: %d %s", objRec.Code, objRec.Body.String())
	}

	// Serve those exact Silo /s3/ responses from an external upstream HTTP server
	listXML := listRec.Body.Bytes()
	objBytes := objRec.Body.Bytes()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "2" {
			w.Header().Set("Content-Type", "application/xml")
			w.Write(listXML)
			return
		}
		if r.URL.Path == "/s3/silo/docs/guide.txt" {
			w.WriteHeader(http.StatusOK)
			w.Write(objBytes)
		}
	}))
	defer upstream.Close()

	// 2. Configure downstream S3Storage pointing at upstream's /s3 endpoint + Layer 2 CacheDir
	layer2Dir := t.TempDir()
	downCfg := config.NewDefault()
	downCat := catalog.NewCacheFiles()
	downStore := &storage.S3Storage{
		Endpoint:   upstream.URL + "/s3",
		Bucket:     "silo",
		CacheDir:   layer2Dir,
		CacheMaxMB: 16,
		Client:     upstream.Client(),
		Catalog:    downCat,
	}
	downSyn := syncer.New(downCfg, downCat, downStore)
	downSrv := New(downCfg, downCat, downStore)

	// Sync downstream Layer-1 in-memory Cache from upstream S3 ListObjectsV2
	downSyn.SyncOnce(context.Background())
	f, ok := downCat.Get("/docs/guide.txt")
	if !ok {
		t.Fatalf("expected /docs/guide.txt synced from upstream S3, got Cache len=%d", downCat.Length())
	}
	contentURL := f.ListFile(downCat.Load()).ContentURL

	// First GET populates Layer-2 read-through disk cache
	rec := httptest.NewRecorder()
	downSrv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, contentURL, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "cached from upstream s3" {
		t.Fatalf("first S3 GET failed: %d %q", rec.Code, rec.Body.String())
	}

	// Shut down upstream completely — second GET MUST succeed from Layer-2 disk cache!
	upstream.Close()
	rec = httptest.NewRecorder()
	downSrv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, contentURL, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "cached from upstream s3" {
		t.Fatalf("Layer-2 cached GET after upstream shutdown failed: %d %q", rec.Code, rec.Body.String())
	}
}

func TestListFileToGroupedNoRootOrSeparatorCollision(t *testing.T) {
	items := []catalog.ListFile{
		{Name: "root", IsDir: true, Directories: []string{}},
		{Name: "inside_root.txt", IsDir: false, Directories: []string{"root"}},
		{Name: "a", IsDir: true, Directories: []string{}},
		{Name: "ab", IsDir: true, Directories: []string{}},
		{Name: "bc", IsDir: true, Directories: []string{"a"}},
		{Name: "c", IsDir: true, Directories: []string{"ab"}},
		{Name: "in_a_bc.txt", IsDir: false, Directories: []string{"a", "bc"}},
		{Name: "in_ab_c.txt", IsDir: false, Directories: []string{"ab", "c"}},
	}
	tree := catalog.ListFileToGrouped(items)
	if len(tree.Grouped) != 3 || tree.Grouped[0].Name != "root" {
		t.Fatalf("expected 3 top-level folders starting with 'root', got %+v", tree.Grouped)
	}
	if len(tree.Grouped[0].Grouped) != 1 || tree.Grouped[0].Grouped[0].Name != "inside_root.txt" {
		t.Fatalf("expected inside_root.txt nested under 'root', got %+v", tree.Grouped[0].Grouped)
	}
	// Verify a/bc and ab/c did not collide
	aNode := tree.Grouped[1]
	abNode := tree.Grouped[2]
	if len(aNode.Grouped[0].Grouped) != 1 || aNode.Grouped[0].Grouped[0].Name != "in_a_bc.txt" {
		t.Fatalf("expected in_a_bc.txt under a/bc, got %+v", aNode.Grouped[0].Grouped)
	}
	if len(abNode.Grouped[0].Grouped) != 1 || abNode.Grouped[0].Grouped[0].Name != "in_ab_c.txt" {
		t.Fatalf("expected in_ab_c.txt under ab/c, got %+v", abNode.Grouped[0].Grouped)
	}
}

func TestVideoView404DoesNotCrash(t *testing.T) {
	env := setupTestEnv(t)
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/video/%2Fnonexistent.mp4", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHealthAndEmbeddedFrontend(t *testing.T) {
	env := setupTestEnv(t)

	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health unexpected: %d %s", rec.Code, rec.Body.String())
	}

	for _, p := range []string{"/", "/modern/", "/codrops/", "/themeforest/", "/classic/"} {
		rec = httptest.NewRecorder()
		env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || !strings.Contains(strings.ToLower(rec.Body.String()), "silo") {
			t.Fatalf("frontend %s unexpected: %d", p, rec.Code)
		}
	}
}

func TestDLNASmartTVBrowseSubtitlesAndHeaders(t *testing.T) {
	env := setupTestEnv(t)

	// Verify opt-in protocol surfaces are 404 disabled by default
	for _, disabledPath := range []string{"/dlna/device.xml", "/rest/ping.view", "/webdav/", "/s3/"} {
		rec := httptest.NewRecorder()
		env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, disabledPath, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected %s disabled (404) by default, got %d", disabledPath, rec.Code)
		}
	}

	env.cfg.Set("dlna", "true", "enable dlna for test")
	tvDir := filepath.Join(env.dir, "shows")
	os.MkdirAll(tvDir, 0o755)
	os.WriteFile(filepath.Join(tvDir, "ep01.mkv"), []byte("matroska-video-bytes"), 0o644)
	os.WriteFile(filepath.Join(tvDir, "ep01.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nHi TV!\n"), 0o644)
	env.syn.SyncOnce(context.Background())

	// 1. Device descriptor & SCPDs
	for _, u := range []string{"/dlna/device.xml", "/dlna/scpd/contentdirectory.xml", "/dlna/scpd/connectionmanager.xml"} {
		rec := httptest.NewRecorder()
		env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", u, rec.Code)
		}
	}

	// 2. SOAP Browse inside dir:/shows — verify videoItem + Samsung CaptionInfoEx + LG/VLC text/srt res
	soapBrowse := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>dir:/shows</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>0</StartingIndex><RequestedCount>50</RequestedCount></u:Browse></s:Body></s:Envelope>`
	req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(soapBrowse))
	req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "object.item.videoItem") || !strings.Contains(body, "CaptionInfoEx") || !strings.Contains(body, "text/srt") {
		t.Fatalf("unexpected DLNA SOAP Browse response: %d\n%s", rec.Code, body)
	}

	// 3. Verify DLNA byte-range streaming headers on /content/
	f, _ := env.cat.Get("/shows/ep01.mkv")
	headReq := httptest.NewRequest(http.MethodHead, f.ListFile(env.cat.Load()).ContentURL, nil)
	headReq.Header.Set("getcontentFeatures.dlna.org", "1")
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, headReq)
	if !strings.Contains(rec.Header().Get("contentFeatures.dlna.org"), "DLNA.ORG_OP=01") {
		t.Fatalf("missing DLNA.ORG_OP=01 header: %v", rec.Header())
	}
	if rec.Header().Get("transferMode.dlna.org") != "Streaming" {
		t.Fatalf("transferMode.dlna.org = %q, want Streaming", rec.Header().Get("transferMode.dlna.org"))
	}
}

func TestOpenSubsonicMusicAPI(t *testing.T) {
	env := setupTestEnv(t)
	env.cfg.Set("subsonic", "true", "enable subsonic for test")
	albDir := filepath.Join(env.dir, "DaftPunk", "Discovery")
	os.MkdirAll(albDir, 0o755)
	os.WriteFile(filepath.Join(albDir, "01_OneMoreTime.flac"), []byte("flac-audio-stream"), 0o644)
	os.WriteFile(filepath.Join(albDir, "cover.jpg"), []byte("jpeg-bytes"), 0o644)
	env.syn.SyncOnce(context.Background())

	// 1. JSON ping & OpenSubsonic flag
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?u=silo&v=1.16.1&c=test&f=json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"openSubsonic":true`) {
		t.Fatalf("subsonic ping failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. getAlbumList2 + search3
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getAlbumList2.view?type=newest&f=json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Discovery") {
		t.Fatalf("getAlbumList2 failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/search3.view?query=OneMoreTime&f=json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "01_OneMoreTime") {
		t.Fatalf("search3 failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. stream & getCoverArt
	songID := subsonic.EncodeID("/DaftPunk/Discovery/01_OneMoreTime.flac")
	albID := subsonic.EncodeID("/DaftPunk/Discovery")

	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/stream?id="+songID, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "flac-audio-stream" {
		t.Fatalf("subsonic stream failed: %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getCoverArt?id="+albID, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "jpeg-bytes" {
		t.Fatalf("subsonic getCoverArt failed: %d %q", rec.Code, rec.Body.String())
	}
}

func TestOnTheFlyTypeOverrideAndAutoindex(t *testing.T) {
	env := setupTestEnv(t)
	os.WriteFile(filepath.Join(env.dir, "mystery_blob"), []byte("raw-video-bytes"), 0o644)
	env.syn.SyncOnce(context.Background())

	f, ok := env.cat.Get("/mystery_blob")
	if !ok {
		t.Fatal("expected /mystery_blob in Cache")
	}

	// Default Content-Type vs ?as=video override
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, f.ListFile(env.cat.Load()).ContentURL+"?as=video", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("expected Content-Type video/mp4 with ?as=video, got %q", rec.Header().Get("Content-Type"))
	}

	// Clean single-anchor Autoindex HTML
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "(<a href=") {
		t.Fatalf("unexpected /items output:\n%s", rec.Body.String())
	}
}

func TestProtocolQuirksAndRealClientEdgeCases(t *testing.T) {
	env := setupTestEnv(t)
	env.cfg.Set("dlna", "true", "enable dlna")
	env.cfg.Set("subsonic", "true", "enable subsonic")
	env.cfg.Set("webdav", "true", "enable webdav")
	env.cfg.Set("s3-api", "true", "enable s3-api")

	// 1. Setup 3-level nested music album WITHOUT cover.jpg + out-of-order titles vs track numbers
	albDir := filepath.Join(env.dir, "Music", "Electronic", "DaftPunk", "Discovery")
	os.MkdirAll(albDir, 0o755)
	os.WriteFile(filepath.Join(albDir, "03_Arthur.mp3"), []byte("mp3-a"), 0o644)
	os.WriteFile(filepath.Join(albDir, "03_Arthur.mp3.meta.json"), []byte(`{"Title":"Zebra Song","Artist":"Daft Punk","Album":"Discovery","Track":3,"Disc":1,"DurationSec":4.8,"BitrateKbps":128}`), 0o644)
	os.WriteFile(filepath.Join(albDir, "11_Veridis.mp3"), []byte("mp3-b"), 0o644)
	os.WriteFile(filepath.Join(albDir, "11_Veridis.mp3.meta.json"), []byte(`{"Title":"Aerodynamic","Artist":"Daft Punk","Album":"Discovery","Track":11,"Disc":1,"DurationSec":5.2,"BitrateKbps":192}`), 0o644)

	// 2. Setup 720p MP4 with ShadowMeta DLNA profile & duration
	vidDir := filepath.Join(env.dir, "Movies", "SciFi")
	os.MkdirAll(vidDir, 0o755)
	os.WriteFile(filepath.Join(vidDir, "clip.mp4"), []byte("0123456789abcdef"), 0o644)
	os.WriteFile(filepath.Join(vidDir, "clip.mp4.meta.json"), []byte(`{"DurationSec":5.0,"Width":1280,"Height":720,"VideoCodec":"h264","AudioCodec":"aac","DLNAProfile":"AVC_MP4_MP_HD_720p_AAC"}`), 0o644)

	env.syn.SyncOnce(context.Background())

	// A. Verify SystemUpdateID fits 32-bit unsigned ui4
	uid := env.cat.SystemUpdateID()
	if uid == 0 {
		t.Fatalf("expected non-zero uint32 SystemUpdateID, got %d", uid)
	}

	// B. Verify DLNA SOAP Fault 701 on missing ObjectID (HTTP 500 + errorCode 701, never HTTP 404)
	soapMissing := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>dir:/nonexistent</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag></u:Browse></s:Body></s:Envelope>`
	req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(soapMissing))
	req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "<errorCode>701</errorCode>") {
		t.Fatalf("expected SOAP Fault 701 (HTTP 500), got %d:\n%s", rec.Code, rec.Body.String())
	}

	// C. Verify DLNA DIDL-Lite carries DLNA.ORG_PN, duration="0:00:05.000", resolution="1280x720" and TimeSeekRange.dlna.org
	soapSciFi := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>dir:/Movies/SciFi</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag></u:Browse></s:Body></s:Envelope>`
	req = httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(soapSciFi))
	req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, req)
	didlResp := rec.Body.String()
	for _, want := range []string{"DLNA.ORG_PN=AVC_MP4_MP_HD_720p_AAC", "0:00:05.000", "1280x720"} {
		if !strings.Contains(didlResp, want) {
			t.Fatalf("DLNA Browse missing %q:\n%s", want, didlResp)
		}
	}

	vidFile, _ := env.cat.Get("/Movies/SciFi/clip.mp4")
	seekReq := httptest.NewRequest(http.MethodGet, vidFile.ListFile(env.cat.Load()).ContentURL, nil)
	seekReq.Header.Set("getcontentFeatures.dlna.org", "1")
	seekReq.Header.Set("TimeSeekRange.dlna.org", "npt=0.000-")
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, seekReq)
	if !strings.Contains(rec.Header().Get("TimeSeekRange.dlna.org"), "npt=0.000-0:00:05.000") {
		t.Fatalf("missing TimeSeekRange.dlna.org header: %v", rec.Header())
	}

	// D. Verify OpenSubsonic 3-level album discovery, (disc, track) sort order [3 -> 11], and no fake coverArt ID
	albID := subsonic.EncodeID("/Music/Electronic/DaftPunk/Discovery")
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getAlbum.view?id="+albID+"&f=json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("getAlbum failed: %d %s", rec.Code, rec.Body.String())
	}
	albJSON := rec.Body.String()
	if strings.Contains(albJSON, `"coverArt"`) {
		t.Fatalf("expected no coverArt field when folder & tracks have no art, got: %s", albJSON)
	}
	idxZebra := strings.Index(albJSON, `"Zebra Song"`)
	idxAero := strings.Index(albJSON, `"Aerodynamic"`)
	if idxZebra < 0 || idxAero < 0 || idxZebra > idxAero {
		t.Fatalf("expected track 3 ('Zebra Song') before track 11 ('Aerodynamic'): %s", albJSON)
	}

	// E. Verify WebDAV PROPFIND Depth: infinity -> 403 Forbidden
	davReq := httptest.NewRequest("PROPFIND", "/webdav/", nil)
	davReq.Header.Set("Depth", "infinity")
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, davReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on PROPFIND Depth: infinity, got %d", rec.Code)
	}

	// F. Verify outbound S3 aws-chunked payload decoding + quoted MD5 ETag
	chunkedPayload := "5;chunk-signature=deadbeef\r\nhello\r\n0;chunk-signature= final\r\n\r\n"
	s3Put := httptest.NewRequest(http.MethodPut, "/s3/mybucket/uploads/chunked.txt", strings.NewReader(chunkedPayload))
	s3Put.Header.Set("x-amz-content-sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, s3Put)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("ETag"), `"`) {
		t.Fatalf("expected 200 with quoted ETag on S3 PUT, got %d ETag=%q", rec.Code, rec.Header().Get("ETag"))
	}
	gotBytes, err := os.ReadFile(filepath.Join(env.dir, "uploads", "chunked.txt"))
	if err != nil || string(gotBytes) != "hello" {
		t.Fatalf("aws-chunked decode mismatch: err=%v body=%q", err, string(gotBytes))
	}
}
