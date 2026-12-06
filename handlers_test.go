package main

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTestServer(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	dir := t.TempDir()
	SETTINGS.Set("backend", "local", "test backend")
	SETTINGS.Set("base", dir, "test base")
	SETTINGS.Set("readonly", "false", "test readonly")
	SETTINGS.Set("inbox", "false", "test inbox")
	SETTINGS.Set("remux", "false", "test remux")
	SETTINGS.Set("dlna", "false", "test dlna")
	SETTINGS.Set("subsonic", "false", "test subsonic")
	SETTINGS.Set("webdav", "false", "test webdav")
	SETTINGS.Set("s3-api", "false", "test s3-api")
	SETTINGS.Set("apikey", "not-set", "test apikey")
	SETTINGS.Set("cors", "not-set", "test cors")
	ActiveStorage = &LocalStorage{Base: dir}
	Cache = &CacheFiles{Items: make(CacheMap)}
	return newRouter(), dir
}

func TestSafeJoinBase(t *testing.T) {
	base := t.TempDir()

	got, err := safeJoinBase(base, []string{"sub", "nested"}, "hello.txt")
	if err != nil {
		t.Fatalf("expected valid path, got err: %v", err)
	}
	want := filepath.Join(base, "sub", "nested", "hello.txt")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	badCases := []struct {
		dirs []string
		file string
	}{
		{[]string{".."}, "escape.txt"},
		{[]string{"a/../../etc"}, "passwd"},
		{nil, "../escape.txt"},
		{nil, ""},
		{nil, ".."},
	}
	for _, tc := range badCases {
		if _, err := safeJoinBase(base, tc.dirs, tc.file); err == nil {
			t.Errorf("expected error for dirs=%v file=%q, got nil", tc.dirs, tc.file)
		}
	}
}

func TestReadOnlyCacheInvariantAndSyncLifecycle(t *testing.T) {
	mux, _ := setupTestServer(t)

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
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}

	// Strict read-only Cache invariant: HTTP upload MUST NOT mutate Cache directly!
	if Cache.Length() != 0 {
		t.Fatalf("expected Cache to remain untouched (0) before syncOnce, got %d", Cache.Length())
	}

	// Background sync indexes storage into Cache
	syncOnce(context.Background())
	if Cache.Length() == 0 {
		t.Fatal("expected Cache to be populated after syncOnce")
	}

	// Verify /list/ returns flat %2F-encoded ContentURL and pre-slice Total-Items header
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/list/?page=1&pagesize=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	if gotTotal := rec.Header().Get("Total-Items"); gotTotal != "2" { // "notes" dir + "hello.txt"
		t.Fatalf("Total-Items = %q, want \"2\"", gotTotal)
	}

	// Delete file via DELETE /content/%2Fnotes%2Fhello.txt
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/content/%2Fnotes%2Fhello.txt", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204; body = %s", rec.Code, rec.Body.String())
	}

	// After next sync, file is gone
	syncOnce(context.Background())
	if _, ok := Cache.Get("/notes/hello.txt"); ok {
		t.Fatal("expected /notes/hello.txt removed from Cache after syncOnce")
	}
}

func TestPercentFilenameRangeAndShadowMeta(t *testing.T) {
	mux, dir := setupTestServer(t)

	moviesDir := filepath.Join(dir, "movies")
	os.MkdirAll(moviesDir, 0o755)
	videoPath := filepath.Join(moviesDir, "100% real clip.mp4")
	os.WriteFile(videoPath, []byte("0123456789abcdef"), 0o644)
	os.WriteFile(videoPath+shadowSuffix, []byte(`{"Title":"Real Clip","Tags":["demo","hd"]}`), 0o644)
	os.WriteFile(filepath.Join(moviesDir, "100% real clip.srt"), []byte("1\r\n00:00:01,250 --> 00:00:03,500\r\nHello world!\r\n"), 0o644)

	syncOnce(context.Background())

	f, ok := Cache.Get("/movies/100% real clip.mp4")
	if !ok {
		t.Fatal("expected file with literal '%' in Cache")
	}
	lf := f.ListFile()
	if lf.Meta == nil || lf.Meta.Title != "Real Clip" {
		t.Fatalf("expected ShadowMeta loaded, got %+v", lf.Meta)
	}
	if lf.SubtitleURL == "" {
		t.Fatal("expected paired SubtitleURL on ListFile")
	}

	// Detail lookup via %2F-encoded URL with %25 literal percent
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, lf.DetailURL, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail %s failed: %d %s", lf.DetailURL, rec.Code, rec.Body.String())
	}

	// Byte-range request (VLC seeking probe)
	req := httptest.NewRequest(http.MethodGet, lf.ContentURL, nil)
	req.Header.Set("Range", "bytes=4-9")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "456789" {
		t.Fatalf("range status=%d body=%q, want 206 \"456789\"", rec.Code, rec.Body.String())
	}

	// On-the-fly .srt -> WebVTT conversion
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, lf.SubtitleURL, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "WEBVTT") || !strings.Contains(rec.Body.String(), "00:00:01.250 --> 00:00:03.500") {
		t.Fatalf("unexpected vtt response: %d %q", rec.Code, rec.Body.String())
	}

	// VLC M3U8, XSPF (with <vlc:node> and sub-file), Single VLC, RSS, OPDS, and opt-in WebDAV
	SETTINGS.Set("webdav", "true", "enable webdav for test")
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
		mux.ServeHTTP(rec, r)
		if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.substr) {
			t.Fatalf("%s %s: status=%d (want %d), missing %q in:\n%s", tc.method, tc.url, rec.Code, tc.want, tc.substr, rec.Body.String())
		}
	}
}

func TestInboxAllowsDropboxWhileReadOnly(t *testing.T) {
	mux, _ := setupTestServer(t)
	SETTINGS.Set("readonly", "true", "ro")
	SETTINGS.Set("inbox", "true", "inbox enabled")

	// Normal /upload/ blocked in read-only mode
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/upload/", nil))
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
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("/inbox/ status = %d, want 201: %s", rec.Code, rec.Body.String())
	}

	syncOnce(context.Background())
	if _, ok := Cache.Get("/inbox/alice/drop.txt"); !ok {
		t.Fatal("expected /inbox/alice/drop.txt indexed after syncOnce")
	}
}

func TestBidirectionalS3AndReadThroughCacheLayer(t *testing.T) {
	// 1. Populate Silo and snapshot its outbound /s3/ responses (ListObjectsV2 + GetObject)
	upMux, upDir := setupTestServer(t)
	SETTINGS.Set("s3-api", "true", "enable s3-api for test")
	os.MkdirAll(filepath.Join(upDir, "docs"), 0o755)
	os.WriteFile(filepath.Join(upDir, "docs", "guide.txt"), []byte("cached from upstream s3"), 0o644)
	syncOnce(context.Background())

	listRec := httptest.NewRecorder()
	upMux.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/s3/silo?list-type=2", nil))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), "<Key>docs/guide.txt</Key>") {
		t.Fatalf("outbound S3 ListObjectsV2 failed: %d %s", listRec.Code, listRec.Body.String())
	}

	objRec := httptest.NewRecorder()
	upMux.ServeHTTP(objRec, httptest.NewRequest(http.MethodGet, "/s3/silo/docs/guide.txt", nil))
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
	Cache = &CacheFiles{Items: make(CacheMap)}
	ActiveStorage = &S3Storage{
		Endpoint:   upstream.URL + "/s3",
		Bucket:     "silo",
		CacheDir:   layer2Dir,
		CacheMaxMB: 16,
		Client:     upstream.Client(),
	}
	downMux := newRouter()

	// Sync downstream Layer-1 in-memory Cache from upstream S3 ListObjectsV2
	syncOnce(context.Background())
	f, ok := Cache.Get("/docs/guide.txt")
	if !ok {
		t.Fatalf("expected /docs/guide.txt synced from upstream S3, got Cache len=%d", Cache.Length())
	}

	// First GET populates Layer-2 read-through disk cache
	rec := httptest.NewRecorder()
	downMux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, f.ListFile().ContentURL, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "cached from upstream s3" {
		t.Fatalf("first S3 GET failed: %d %q", rec.Code, rec.Body.String())
	}

	// Shut down upstream completely — second GET MUST succeed from Layer-2 disk cache!
	upstream.Close()
	rec = httptest.NewRecorder()
	downMux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, f.ListFile().ContentURL, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "cached from upstream s3" {
		t.Fatalf("Layer-2 cached GET after upstream shutdown failed: %d %q", rec.Code, rec.Body.String())
	}
}

func TestListFileToGroupedNoRootOrSeparatorCollision(t *testing.T) {
	items := []ListFile{
		{Name: "root", IsDir: true, Directories: []string{}},
		{Name: "inside_root.txt", IsDir: false, Directories: []string{"root"}},
		{Name: "a", IsDir: true, Directories: []string{}},
		{Name: "ab", IsDir: true, Directories: []string{}},
		{Name: "bc", IsDir: true, Directories: []string{"a"}},
		{Name: "c", IsDir: true, Directories: []string{"ab"}},
		{Name: "in_a_bc.txt", IsDir: false, Directories: []string{"a", "bc"}},
		{Name: "in_ab_c.txt", IsDir: false, Directories: []string{"ab", "c"}},
	}
	tree := ListFileToGrouped(items)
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
	mux, _ := setupTestServer(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/video/%2Fnonexistent.mp4", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHealthAndEmbeddedFrontend(t *testing.T) {
	mux, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health unexpected: %d %s", rec.Code, rec.Body.String())
	}

	for _, p := range []string{"/", "/modern/", "/codrops/", "/themeforest/", "/classic/"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || !strings.Contains(strings.ToLower(rec.Body.String()), "silo") {
			t.Fatalf("frontend %s unexpected: %d", p, rec.Code)
		}
	}
}

func TestDLNASmartTVBrowseSubtitlesAndHeaders(t *testing.T) {
	mux, dir := setupTestServer(t)

	// Verify opt-in protocol surfaces are 404 disabled by default
	for _, disabledPath := range []string{"/dlna/device.xml", "/rest/ping.view", "/webdav/", "/s3/"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, disabledPath, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected %s disabled (404) by default, got %d", disabledPath, rec.Code)
		}
	}

	SETTINGS.Set("dlna", "true", "enable dlna for test")
	tvDir := filepath.Join(dir, "shows")
	os.MkdirAll(tvDir, 0o755)
	os.WriteFile(filepath.Join(tvDir, "ep01.mkv"), []byte("matroska-video-bytes"), 0o644)
	os.WriteFile(filepath.Join(tvDir, "ep01.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nHi TV!\n"), 0o644)
	syncOnce(context.Background())

	// 1. Device descriptor & SCPDs
	for _, u := range []string{"/dlna/device.xml", "/dlna/scpd/contentdirectory.xml", "/dlna/scpd/connectionmanager.xml"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", u, rec.Code)
		}
	}

	// 2. SOAP Browse inside dir:/shows — verify videoItem + Samsung CaptionInfoEx + LG/VLC text/srt res
	soapBrowse := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>dir:/shows</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>0</StartingIndex><RequestedCount>50</RequestedCount></u:Browse></s:Body></s:Envelope>`
	req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(soapBrowse))
	req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "object.item.videoItem") || !strings.Contains(body, "CaptionInfoEx") || !strings.Contains(body, "text/srt") {
		t.Fatalf("unexpected DLNA SOAP Browse response: %d\n%s", rec.Code, body)
	}

	// 3. Verify DLNA byte-range streaming headers on /content/
	f, _ := Cache.Get("/shows/ep01.mkv")
	headReq := httptest.NewRequest(http.MethodHead, f.ListFile().ContentURL, nil)
	headReq.Header.Set("getcontentFeatures.dlna.org", "1")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, headReq)
	if !strings.Contains(rec.Header().Get("contentFeatures.dlna.org"), "DLNA.ORG_OP=01") {
		t.Fatalf("missing DLNA.ORG_OP=01 header: %v", rec.Header())
	}
	if rec.Header().Get("transferMode.dlna.org") != "Streaming" {
		t.Fatalf("transferMode.dlna.org = %q, want Streaming", rec.Header().Get("transferMode.dlna.org"))
	}
}

func TestOpenSubsonicMusicAPI(t *testing.T) {
	mux, dir := setupTestServer(t)
	SETTINGS.Set("subsonic", "true", "enable subsonic for test")
	albDir := filepath.Join(dir, "DaftPunk", "Discovery")
	os.MkdirAll(albDir, 0o755)
	os.WriteFile(filepath.Join(albDir, "01_OneMoreTime.flac"), []byte("flac-audio-stream"), 0o644)
	os.WriteFile(filepath.Join(albDir, "cover.jpg"), []byte("jpeg-bytes"), 0o644)
	syncOnce(context.Background())

	// 1. JSON ping & OpenSubsonic flag
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?u=silo&v=1.16.1&c=test&f=json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"openSubsonic":true`) {
		t.Fatalf("subsonic ping failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. getAlbumList2 + search3
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getAlbumList2.view?type=newest&f=json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Discovery") {
		t.Fatalf("getAlbumList2 failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/search3.view?query=OneMoreTime&f=json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "01_OneMoreTime") {
		t.Fatalf("search3 failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. stream & getCoverArt
	songID := subsonicEncodeID("/DaftPunk/Discovery/01_OneMoreTime.flac")
	albID := subsonicEncodeID("/DaftPunk/Discovery")

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/stream?id="+songID, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "flac-audio-stream" {
		t.Fatalf("subsonic stream failed: %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getCoverArt?id="+albID, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "jpeg-bytes" {
		t.Fatalf("subsonic getCoverArt failed: %d %q", rec.Code, rec.Body.String())
	}
}

func TestOnTheFlyTypeOverrideAndAutoindex(t *testing.T) {
	mux, dir := setupTestServer(t)
	os.WriteFile(filepath.Join(dir, "mystery_blob"), []byte("raw-video-bytes"), 0o644)
	syncOnce(context.Background())

	f, ok := Cache.Get("/mystery_blob")
	if !ok {
		t.Fatal("expected /mystery_blob in Cache")
	}

	// Default Content-Type vs ?as=video override
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, f.ListFile().ContentURL+"?as=video", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("expected Content-Type video/mp4 with ?as=video, got %q", rec.Header().Get("Content-Type"))
	}

	// Clean single-anchor Autoindex HTML
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "(<a href=") {
		t.Fatalf("unexpected /items output:\n%s", rec.Body.String())
	}
}
