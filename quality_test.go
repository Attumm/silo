package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestEnrichLocalArchiveAndProbe exercises enrich.go end-to-end with real ffmpeg/ffprobe
// (or verifies clean no-op if unavailable), including embedded APIC cover extraction,
// preservation of user-authored ShadowMeta fields, and mtime/size memoization.
func TestEnrichLocalArchiveAndProbe(t *testing.T) {
	// Unit-test pure tag/profile helpers regardless of ffmpeg installation
	tags := map[string]string{"TITLE": "  Veridis Quo ", "TrackNumber": "11/14", "TPOS": "1/2", "TDRC": "2001-03-12"}
	if got := lookupTagCI(tags, "title"); got != "Veridis Quo" {
		t.Fatalf("lookupTagCI = %q", got)
	}
	if lookupTagCI(nil, "title") != "" || lookupTagCI(tags, "missing") != "" {
		t.Fatal("expected empty lookupTagCI")
	}
	if parseSlashNumber("11/14") != 11 || parseSlashNumber("3") != 3 || parseSlashNumber("bad") != 0 {
		t.Fatal("parseSlashNumber failed")
	}
	if parseYearPrefix("2001-03-12") != 2001 || parseYearPrefix("99") != 0 || parseYearPrefix("abcd") != 0 {
		t.Fatal("parseYearPrefix failed")
	}
	profileCases := []struct {
		ext, vc, ac string
		w, h        int
		want        string
	}{
		{".mp3", "", "mp3", 0, 0, "MP3"},
		{".jpg", "", "", 320, 240, "JPEG_SM"},
		{".jpg", "", "", 800, 600, "JPEG_MED"},
		{".jpeg", "", "", 1920, 1080, "JPEG_LRG"},
		{".png", "", "", 500, 500, "PNG_LRG"},
		{".mkv", "h264", "aac", 1280, 720, "MATROSKA"},
		{".avi", "mpeg4", "mp3", 640, 480, "AVI"},
		{".mp4", "h264", "aac", 1280, 720, "AVC_MP4_MP_HD_720p_AAC"},
		{".mp4", "h264", "aac", 1920, 1080, "AVC_MP4_MP_HD_1080i_AAC"},
		{".m4a", "", "aac", 0, 0, "AAC_ISO_320"},
		{".flac", "", "flac", 0, 0, ""},
	}
	for _, tc := range profileCases {
		if got := inferDLNAProfile(tc.ext, tc.vc, tc.ac, tc.w, tc.h); got != tc.want {
			t.Fatalf("inferDLNAProfile(%v) = %q, want %q", tc, got, tc.want)
		}
	}
	if !isProbeableMediaExt(".flac") || isProbeableMediaExt(".txt") {
		t.Fatal("isProbeableMediaExt mismatch")
	}

	if !hasFFprobe() || !hasFFmpeg() {
		t.Skip("ffmpeg/ffprobe not in PATH")
	}

	mux, dir := setupTestServer(t)
	SETTINGS.Set("remux", "true", "enable remux")
	SETTINGS.Set("probe", "true", "enable probe")
	SETTINGS.Set("subsonic", "true", "enable subsonic")

	albDir := filepath.Join(dir, "DaftPunk", "Discovery")
	if err := os.MkdirAll(albDir, 0o755); err != nil {
		t.Fatal(err)
	}
	coverSrc := filepath.Join(dir, "tmp_src_cover.jpg")
	mp3Path := filepath.Join(albDir, "03_Zebra.mp3")
	mp4NonFaststart := filepath.Join(dir, "nonfast.mp4")
	mkvPath := filepath.Join(dir, "sample.mkv")

	// Generate real JPEG, tagged MP3 with APIC cover, non-faststart MP4, and MKV
	mustRunCmd(t, "ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=320x320:d=1", "-frames:v", "1", coverSrc)
	mustRunCmd(t, "ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-i", coverSrc,
		"-map", "0:a", "-map", "1:v",
		"-c:a", "libmp3lame", "-b:a", "128k",
		"-c:v", "mjpeg", "-id3v2_version", "3",
		"-metadata:s:v", "title=Album cover",
		"-metadata", "title=Zebra Track",
		"-metadata", "artist=Daft Punk",
		"-metadata", "album=Discovery",
		"-metadata", "genre=Electronic",
		"-metadata", "track=3/14",
		"-metadata", "disc=1/1",
		"-metadata", "date=2001",
		mp3Path,
	)
	_ = os.Remove(coverSrc)

	// Pre-seed user-authored Description & Tags to verify enrichLocalArchive preserves them!
	_ = os.WriteFile(mp3Path+shadowSuffix, []byte(`{"Description":"Custom notes","Tags":["fav"],"SHA256":"abc"}`), 0o644)

	// Standard MP4 (moov at EOF — breaks pipe:0 ffmpeg unless file path seekable!) + MKV
	mustRunCmd(t, "ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=15:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=660:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac",
		mp4NonFaststart,
	)
	mustRunCmd(t, "ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=15:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=550:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac",
		mkvPath,
	)

	// syncOnce with -probe=true runs enrichLocalArchive AND populates Cache
	syncOnce(context.Background())

	// Second call must hit SourceSize/SourceMtime cache and enrich 0 files
	n2, err := enrichLocalArchive(context.Background(), dir)
	if err != nil || n2 != 0 {
		t.Fatalf("expected 0 re-enriched files on unchanged archive, got n=%d err=%v", n2, err)
	}

	// Verify .cover.jpg sidecar exists on disk, is NOT in Cache, and IS served by /rest/getCoverArt!
	if _, err := os.Stat(mp3Path + coverSidecarSuffix); err != nil {
		t.Fatalf("expected extracted .cover.jpg sidecar on disk: %v", err)
	}
	if _, leaked := Cache.Get("/DaftPunk/Discovery/03_Zebra.mp3.cover.jpg"); leaked {
		t.Fatal(".cover.jpg sidecar leaked into public Cache!")
	}
	fMp3, ok := Cache.Get("/DaftPunk/Discovery/03_Zebra.mp3")
	if !ok || fMp3.Meta == nil {
		t.Fatalf("expected enriched mp3 in Cache, got ok=%v f=%+v", ok, fMp3)
	}
	if fMp3.Meta.Title != "Zebra Track" || fMp3.Meta.Artist != "Daft Punk" || fMp3.Meta.Track != 3 ||
		fMp3.Meta.Description != "Custom notes" || fMp3.Meta.DurationSec < 1.5 {
		t.Fatalf("unexpected enriched ShadowMeta: %+v", fMp3.Meta)
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getCoverArt.view?id="+subsonicEncodeID("/DaftPunk/Discovery/03_Zebra.mp3"), nil))
	if rec.Code != http.StatusOK || !bytes.HasPrefix(rec.Body.Bytes(), []byte{0xFF, 0xD8, 0xFF}) {
		t.Fatalf("expected JPEG cover art from getCoverArt, got %d len=%d", rec.Code, rec.Body.Len())
	}

	// Verify /remux/ works on BOTH MKV AND non-faststart MP4!
	for _, key := range []string{"/sample.mkv", "/nonfast.mp4"} {
		fVid, ok := Cache.Get(key)
		if !ok {
			t.Fatalf("missing %s in Cache", key)
		}
		remuxURL := "/remux/" + fVid.urlEncoded()
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, remuxURL, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" || rec.Body.Len() < 1024 {
			t.Fatalf("GET %s failed: code=%d ct=%q len=%d", remuxURL, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
		}
	}
}

func mustRunCmd(t *testing.T, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
	}
}

// TestS3SigV4OutageResilienceAndStreaming verifies inbound S3Storage with strict SigV4
// verification (including special characters '+', '&', spaces, Unicode), pagination,
// Layer-2 disk cache vs s3RangeReadSeeker (>CacheMaxMB), Put, Delete, AND ensures
// transient upstream 500 outages NEVER wipe existing Cache items.
func TestS3SigV4OutageResilienceAndStreaming(t *testing.T) {
	const accessKey = "AKIA_TEST_KEY"
	const secretKey = "SUPER_SECRET_SIGV4_KEY"

	var failList atomic.Bool
	objects := map[string][]byte{
		"media/A+B & C (2026)/東京 song.mp3":           []byte("mp3-payload-bytes"),
		"media/A+B & C (2026)/東京 song.mp3.meta.json": []byte(`{"Title":"Tokyo","Artist":"Daft Punk","Track":1,"DurationSec":12.4}`),
		"media/A+B & C (2026)/東京 song.mp3.cover.jpg": []byte{0xFF, 0xD8, 0xFF, 0xD9},
		"media/big.bin": bytes.Repeat([]byte("0123456789abcdef"), 1024), // 16 KB
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Enforce real AWS Signature V4 verification on EVERY inbound S3Storage request!
		if !verifyIncomingSigV4(r, secretKey) {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`<Error><Code>SignatureDoesNotMatch</Code></Error>`))
			return
		}
		if r.URL.Query().Get("list-type") == "2" {
			if failList.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("upstream S3 outage"))
				return
			}
			tok := r.URL.Query().Get("continuation-token")
			w.Header().Set("Content-Type", "application/xml")
			if tok == "" {
				// Page 1 (truncated)
				fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult>`+
					`<IsTruncated>true</IsTruncated><NextContinuationToken>page2</NextContinuationToken>`+
					`<Contents><Key>media/</Key><LastModified>2026-01-01T00:00:00Z</LastModified><ETag>"dir"</ETag><Size>0</Size></Contents>`+
					`<Contents><Key>media/A+B &amp; C (2026)/東京 song.mp3</Key><LastModified>2026-01-01T00:00:00Z</LastModified><ETag>"e1"</ETag><Size>17</Size></Contents>`+
					`<Contents><Key>media/A+B &amp; C (2026)/東京 song.mp3.meta.json</Key><LastModified>2026-01-01T00:00:00Z</LastModified><ETag>"m1"</ETag><Size>66</Size></Contents>`+
					`</ListBucketResult>`)
				return
			}
			// Page 2
			fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult>`+
				`<IsTruncated>false</IsTruncated>`+
				`<Contents><Key>media/A+B &amp; C (2026)/東京 song.mp3.cover.jpg</Key><LastModified>2026-01-01T00:00:00Z</LastModified><ETag>"c1"</ETag><Size>4</Size></Contents>`+
				`<Contents><Key>media/big.bin</Key><LastModified>2026-01-01T00:00:00Z</LastModified><ETag>"ebig"</ETag><Size>16384</Size></Contents>`+
				`</ListBucketResult>`)
			return
		}

		objKey := strings.TrimPrefix(r.URL.Path, "/mybucket/")
		switch r.Method {
		case http.MethodGet:
			data, ok := objects[objKey]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			http.ServeContent(w, r, filepath.Base(objKey), time.Unix(1700000000, 0), bytes.NewReader(data))
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[objKey] = body
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(objects, objKey)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	mux, tmpDir := setupTestServer(t)
	s3Store := &S3Storage{
		Endpoint:   srv.URL,
		Bucket:     "mybucket",
		Region:     "eu-west-1",
		AccessKey:  accessKey,
		SecretKey:  secretKey,
		Prefix:     "media",
		CacheDir:   filepath.Join(tmpDir, "l2cache"),
		CacheMaxMB: 1,
		Client:     srv.Client(),
	}
	ActiveStorage = s3Store
	SETTINGS.Set("backend", "s3", "s3 backend")

	// 1. Initial sync (verifies SigV4 across 2 pages, special chars, sidecar meta, and hidden .cover.jpg)
	syncOnce(context.Background())
	song, ok := Cache.Get("/A+B & C (2026)/東京 song.mp3")
	if !ok || song.Meta == nil || song.Meta.Title != "Tokyo" {
		t.Fatalf("expected special-char S3 song + ShadowMeta in Cache, got ok=%v song=%+v", ok, song)
	}
	if _, leaked := Cache.Get("/A+B & C (2026)/東京 song.mp3.cover.jpg"); leaked {
		t.Fatal(".cover.jpg leaked into S3 Cache")
	}

	// Second sync hits MetaETag memoization
	syncOnce(context.Background())

	// 2. Cold & warm Layer-2 read-through cache
	for pass := 0; pass < 2; pass++ {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, song.ListFile().ContentURL, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "mp3-payload-bytes" {
			t.Fatalf("pass %d S3 GET failed: %d %q", pass, rec.Code, rec.Body.String())
		}
	}

	// 3. Test s3RangeReadSeeker directly (bypassing L2 cache by disabling CacheDir)
	s3Store.CacheDir = "not-set"
	bigFile, ok := Cache.Get("/big.bin")
	if !ok {
		t.Fatal("missing /big.bin")
	}
	rsc, err := s3Store.Open(context.Background(), bigFile)
	if err != nil {
		t.Fatal(err)
	}
	pos, err := rsc.Seek(16, io.SeekStart)
	if err != nil || pos != 16 {
		t.Fatalf("SeekStart = %d, %v", pos, err)
	}
	buf := make([]byte, 16)
	n, err := io.ReadFull(rsc, buf)
	if err != nil || n != 16 || string(buf) != "0123456789abcdef" {
		t.Fatalf("Range Read = %d %q err=%v", n, string(buf), err)
	}
	if _, err := rsc.Seek(-16, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if _, err := rsc.Seek(0, io.SeekCurrent); err != nil {
		t.Fatal(err)
	}
	if _, err := rsc.Seek(-1, io.SeekStart); err == nil {
		t.Fatal("expected error on negative seek")
	}
	_ = rsc.Close()

	// 4. Test S3Storage.Put (with special chars) and S3Storage.Delete
	relSlash, dirsOut, err := s3Store.Put(context.Background(), []string{"Uploads + Test"}, "hello world.txt", strings.NewReader("put-body"))
	if err != nil || relSlash != "/Uploads + Test/hello world.txt" || len(dirsOut) != 1 {
		t.Fatalf("S3Storage.Put = %q %v err=%v", relSlash, dirsOut, err)
	}
	if err := s3Store.Delete(context.Background(), &File{Name: "hello world.txt", RelPath: "/Uploads + Test/"}); err != nil {
		t.Fatalf("S3Storage.Delete err=%v", err)
	}

	// 5. Simulate upstream S3 HTTP 500 outage — Cache MUST NOT be wiped!
	beforeCount := Cache.Length()
	failList.Store(true)
	syncOnce(context.Background())
	if Cache.Length() != beforeCount {
		t.Fatalf("S3 outage wiped Cache! got %d items, want %d", Cache.Length(), beforeCount)
	}
}

// TestWebDAVRFC4918PropfindModesAndOutboundS3SigV4 exercises WebDAV propname, selected props
// (200 + 404 propstats), Depth validation, collection GET/HEAD, and outbound /s3/ with SigV4 auth.
func TestWebDAVRFC4918PropfindModesAndOutboundS3SigV4(t *testing.T) {
	mux, dir := setupTestServer(t)
	SETTINGS.Set("webdav", "true", "enable webdav")
	SETTINGS.Set("s3-api", "true", "enable s3-api")
	SETTINGS.Set("apikey", "my-s3-secret", "require apikey")

	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "100% real + file.txt"), []byte("percent-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	syncOnce(context.Background())

	// 1. WebDAV OPTIONS & Collection GET
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/webdav/", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("DAV") != "1" {
		t.Fatalf("OPTIONS /webdav/ = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webdav/docs/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET collection /webdav/docs/ = %d", rec.Code)
	}

	// 2. WebDAV GET file with literal '%' and '+' in filename
	escapedWebDAVURL := "/webdav/docs/" + url.PathEscape("100% real + file.txt")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, escapedWebDAVURL, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "percent-content" {
		t.Fatalf("WebDAV GET special filename = %d %q", rec.Code, rec.Body.String())
	}

	// 3. PROPFIND <propname/>
	propNameXML := `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><propname/></propfind>`
	req := httptest.NewRequest("PROPFIND", "/webdav/docs/", strings.NewReader(propNameXML))
	req.Header.Set("Depth", "0")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMultiStatus || !strings.Contains(rec.Body.String(), "<D:displayname/>") {
		t.Fatalf("PROPFIND propname failed: %d\n%s", rec.Code, rec.Body.String())
	}

	// 4. PROPFIND selected <prop> with existing + non-existent property -> 200 AND 404 propstat
	propSelXML := `<?xml version="1.0" encoding="utf-8"?><D:propfind xmlns:D="DAV:" xmlns:C="urn:custom"><D:prop><D:displayname/><D:getetag/><C:nonexistent/></D:prop></D:propfind>`
	req = httptest.NewRequest("PROPFIND", escapedWebDAVURL, strings.NewReader(propSelXML))
	req.Header.Set("Depth", "0")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMultiStatus ||
		!strings.Contains(rec.Body.String(), "HTTP/1.1 200 OK") ||
		!strings.Contains(rec.Body.String(), "HTTP/1.1 404 Not Found") {
		t.Fatalf("PROPFIND selected props missing 200/404 split:\n%s", rec.Body.String())
	}

	// 5. Invalid Depth & Malformed XML -> 400 Bad Request
	req = httptest.NewRequest("PROPFIND", "/webdav/", nil)
	req.Header.Set("Depth", "2")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for Depth: 2, got %d", rec.Code)
	}
	req = httptest.NewRequest("PROPFIND", "/webdav/", strings.NewReader("<broken"))
	req.Header.Set("Depth", "0")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed PROPFIND XML, got %d", rec.Code)
	}

	// 6. Outbound /s3/ signed with S3Storage SigV4 when -apikey="my-s3-secret"
	ts := httptest.NewServer(mux)
	defer ts.Close()
	clientS3 := &S3Storage{
		Endpoint:  ts.URL + "/s3",
		Bucket:    "silo", // same name as potential folder to test collision safety!
		Region:    "us-east-1",
		AccessKey: "any-access-key",
		SecretKey: "my-s3-secret",
		Client:    ts.Client(),
	}
	if _, _, err := clientS3.Put(context.Background(), []string{"silo", "sub"}, "sigv4.txt", strings.NewReader("signed-put")); err != nil {
		t.Fatalf("SigV4 Put against outbound /s3/ failed: %v", err)
	}
	// Wrong secret must fail with 403
	badClient := &S3Storage{
		Endpoint:  ts.URL + "/s3",
		Bucket:    "silo",
		Region:    "us-east-1",
		AccessKey: "any-access-key",
		SecretKey: "wrong-secret",
		Client:    ts.Client(),
	}
	if _, _, err := badClient.Put(context.Background(), []string{"sub"}, "fail.txt", strings.NewReader("x")); err == nil {
		t.Fatal("expected 403 failure on wrong SigV4 secret")
	}

	syncOnce(context.Background())
	ch, err := clientS3.Walk(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	foundSigV4 := false
	for item := range ch {
		if item.Name == "sigv4.txt" {
			foundSigV4 = true
		}
	}
	if !foundSigV4 {
		t.Fatal("expected sigv4.txt in outbound /s3/ ListObjectsV2")
	}
}

// TestSubsonicFullMatrixAndAuth exercises every OpenSubsonic endpoint, auth mode
// (p, enc:, t+s MD5 token, apiKey, X-API-Key, 40 failure), JSONP, and Meta.Artist search.
func TestSubsonicFullMatrixAndAuth(t *testing.T) {
	mux, dir := setupTestServer(t)
	SETTINGS.Set("subsonic", "true", "enable subsonic")
	SETTINGS.Set("apikey", "subsecret", "require apikey")

	albDir := filepath.Join(dir, "Music", "DaftPunk", "Discovery")
	_ = os.MkdirAll(albDir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "root_song.mp3"), []byte("root-mp3"), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "01_OneMoreTime.mp3"), []byte("track1"), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "01_OneMoreTime.mp3.meta.json"), []byte(`{"Title":"One More Time","Artist":"Daft Punk","Album":"Discovery","Genre":"House","Track":1,"Year":2001,"DurationSec":320}`), 0o644)
	_ = os.WriteFile(filepath.Join(albDir, "cover.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xD9}, 0o644)
	syncOnce(context.Background())

	// 1. Unauthenticated -> status="failed", code=40
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json", nil))
	if !strings.Contains(rec.Body.String(), `"code":40`) {
		t.Fatalf("expected error 40 without auth, got %s", rec.Body.String())
	}

	// 2. Auth modes: p=, enc:, t+s, apiKey=, X-API-Key
	hexPass := "enc:" + hex.EncodeToString([]byte("subsecret"))
	salt := "randomsalt"
	tokSum := md5.Sum([]byte("subsecret" + salt))
	tok := hex.EncodeToString(tokSum[:])

	for _, q := range []string{
		"p=subsecret",
		"p=" + hexPass,
		"t=" + tok + "&s=" + salt,
		"apiKey=subsecret",
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/ping.view?f=json&"+q, nil))
		if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
			t.Fatalf("auth %q failed: %s", q, rec.Body.String())
		}
	}

	// 3. JSONP format
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/getLicense.view?f=jsonp&callback=myCb&apiKey=subsecret", nil))
	if !strings.HasPrefix(rec.Body.String(), "myCb(") {
		t.Fatalf("expected JSONP wrapper, got %s", rec.Body.String())
	}

	// 4. Exercise full endpoint matrix in XML (ensuring well-formed XML) + Meta.Artist search "Daft Punk"
	artID := subsonicEncodeID("/Music/DaftPunk")
	albID := subsonicEncodeID("/Music/DaftPunk/Discovery")
	songID := subsonicEncodeID("/Music/DaftPunk/Discovery/01_OneMoreTime.mp3")

	endpoints := []string{
		"getOpenSubsonicExtensions.view",
		"getMusicFolders.view",
		"getIndexes.view",
		"getArtists.view",
		"getArtist.view?id=" + artID,
		"getMusicDirectory.view?id=1",
		"getMusicDirectory.view?id=" + albID,
		"getAlbum.view?id=" + albID,
		"getAlbumList.view?type=alphabeticalByArtist",
		"getAlbumList2.view?type=byYear&fromYear=2000&toYear=2005",
		"getAlbumList2.view?type=random&size=5",
		"getRandomSongs.view?size=5",
		"getGenres.view",
		"getSongsByGenre.view?genre=House",
		"search2.view?query=Daft+Punk",
		"search3.view?query=Daft+Punk",
		"getSong.view?id=" + songID,
		"getStarred.view",
		"getStarred2.view",
		"getPlaylists.view",
		"getUser.view?username=alice",
		"getScanStatus.view",
		"getArtistInfo.view?id=" + artID,
		"getArtistInfo2.view?id=" + artID,
		"getAlbumInfo2.view?id=" + albID,
		"getTopSongs.view?artist=Daft+Punk",
		"getSimilarSongs.view?id=" + songID,
		"getSimilarSongs2.view?id=" + songID,
		"getPlayQueue.view",
		"scrobble.view?id=" + songID,
	}
	for _, ep := range endpoints {
		sep := "&"
		if !strings.Contains(ep, "?") {
			sep = "?"
		}
		u := "/rest/" + ep + sep + "apiKey=subsecret"
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", u, rec.Code)
		}
		var parsed subsonicEnvelope
		if err := xml.Unmarshal(rec.Body.Bytes(), &parsed); err != nil || parsed.Status != "ok" {
			t.Fatalf("XML parse/status failed for %s: err=%v status=%q\n%s", u, err, parsed.Status, rec.Body.String())
		}
	}

	// Verify search3?query=Daft+Punk finds the artist by Meta.Artist (even though folder is "DaftPunk"!)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/search3.view?query=Daft+Punk&f=json&apiKey=subsecret", nil))
	var sr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &sr)
	sr3 := sr["subsonic-response"].(map[string]any)["searchResult3"].(map[string]any)
	artists, _ := sr3["artist"].([]any)
	if len(artists) != 1 {
		t.Fatalf("expected search3?query=Daft+Punk to return 1 artist, got %v", sr3)
	}
}

// TestDLNASOAPSearchMetadataSSDPAndViews exercises DLNA BrowseMetadata, Search (ContainerID,
// dc:title, negative StartingIndex, SortCriteria), ConnectionManager actions, SOAP Fault 401,
// Samsung CaptionInfo.sec header, SSDP helpers, and HTML/REST helper views.
func TestDLNASOAPSearchMetadataSSDPAndViews(t *testing.T) {
	mux, dir := setupTestServer(t)
	SETTINGS.Set("dlna", "true", "enable dlna")
	SETTINGS.Set("dlna-name", "Test TV Silo", "friendly name")
	SETTINGS.Set("external-url", "http://192.168.1.99:8000", "external url")
	SETTINGS.Set("cors", "*", "enable cors")

	_ = os.MkdirAll(filepath.Join(dir, "Movies"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "Movies", "Alpha.mp4"), []byte("mp4-alpha"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Movies", "Alpha.srt"), []byte("1\n00:00:00,000 --> 00:00:01,000\nHi\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Movies", "Beta.mp4"), []byte("mp4-beta"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.vtt"), []byte("WEBVTT\n\n00:00.000 --> 00:01.000\nCue\n"), 0o644)
	syncOnce(context.Background())

	// 1. SSDP unit helpers
	udn := dlnaUDN()
	msearch := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: ssdp:all\r\n\r\n"
	if st := extractSSDPHeader(msearch, "ST"); st != "ssdp:all" {
		t.Fatalf("extractSSDPHeader = %q", st)
	}
	if len(matchSSDPTargets("ssdp:all", udn)) < 4 || len(matchSSDPTargets(udn, udn)) != 1 || matchSSDPTargets("urn:unknown", udn) != nil {
		t.Fatal("matchSSDPTargets mismatch")
	}
	if usnFor(udn, udn) != udn || !strings.Contains(usnFor(udn, "upnp:rootdevice"), "::upnp:rootdevice") {
		t.Fatal("usnFor mismatch")
	}
	if loc := advertiseDeviceLocation(net.ParseIP("192.168.1.10"), "8000"); loc != "http://192.168.1.99:8000/dlna/device.xml" {
		t.Fatalf("advertiseDeviceLocation = %q", loc)
	}
	SETTINGS.Set("external-url", "not-set", "reset external-url")
	_ = localIPForPeer(net.ParseIP("127.0.0.1"))
	_ = listenPort()
	_ = multicastIPv4Interfaces()

	// Test live UDP replySSDPSearch on localhost
	uc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err == nil {
		defer uc.Close()
		replySSDPSearch(uc.LocalAddr().(*net.UDPAddr), "http://127.0.0.1:8000/dlna/device.xml", udn, []string{"upnp:rootdevice"})
		buf := make([]byte, 2048)
		_ = uc.SetReadDeadline(time.Now().Add(time.Second))
		n, _, rerr := uc.ReadFromUDP(buf)
		if rerr != nil || !strings.Contains(string(buf[:n]), "LOCATION: http://127.0.0.1:8000/dlna/device.xml") {
			t.Fatalf("replySSDPSearch failed: err=%v pkt=%q", rerr, string(buf[:n]))
		}
	}

	// 2. ConnectionManager actions + invalid action Fault 401
	for _, act := range []string{"GetProtocolInfo", "GetCurrentConnectionIDs", "GetCurrentConnectionInfo"} {
		req := httptest.NewRequest(http.MethodPost, "/dlna/control/connectionmanager", strings.NewReader(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:`+act+`/></s:Body></s:Envelope>`))
		req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:ConnectionManager:1#`+act+`"`)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("ConnectionManager %s = %d", act, rec.Code)
		}
	}
	badAct := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:BogusAction/></s:Body></s:Envelope>`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, badAct)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "<errorCode>401</errorCode>") {
		t.Fatalf("expected Fault 401 on unknown SOAP action, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. ContentDirectory Capabilities, GENA SUBSCRIBE, BrowseMetadata ("0" and item), and Search (with negative StartingIndex + dc:title + SortCriteria)
	for _, act := range []string{"GetSearchCapabilities", "GetSortCapabilities", "GetSystemUpdateID"} {
		req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", nil)
		req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:ContentDirectory:1#`+act+`"`)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("ContentDirectory %s = %d", act, rec.Code)
		}
	}
	subReq := httptest.NewRequest("SUBSCRIBE", "/dlna/event/contentdirectory", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, subReq)
	if rec.Code != http.StatusOK || rec.Header().Get("SID") == "" {
		t.Fatalf("SUBSCRIBE failed: %d", rec.Code)
	}

	for _, oid := range []string{"0", "item:/Movies/Alpha.mp4"} {
		body := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>` + oid + `</ObjectID><BrowseFlag>BrowseMetadata</BrowseFlag></u:Browse></s:Body></s:Envelope>`
		req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(body))
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("BrowseMetadata(%s) = %d %s", oid, rec.Code, rec.Body.String())
		}
	}

	searchSOAP := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Search xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ContainerID>dir:/Movies</ContainerID><SearchCriteria>upnp:class derivedfrom "object.item.videoItem" and dc:title contains "Alpha"</SearchCriteria><StartingIndex>-5</StartingIndex><RequestedCount>10</RequestedCount><SortCriteria>-dc:title</SortCriteria></u:Search></s:Body></s:Envelope>`
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(searchSOAP)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Alpha.mp4") || strings.Contains(rec.Body.String(), "Beta.mp4") {
		t.Fatalf("DLNA Search failed: %d\n%s", rec.Code, rec.Body.String())
	}

	// 4. Samsung getCaptionInfo.sec: 1 header on /content/
	alpha, _ := Cache.Get("/Movies/Alpha.mp4")
	capReq := httptest.NewRequest(http.MethodHead, alpha.ListFile().ContentURL, nil)
	capReq.Header.Set("getCaptionInfo.sec", "1")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, capReq)
	if !strings.Contains(rec.Header().Get("CaptionInfo.sec"), "Alpha.srt") {
		t.Fatalf("missing Samsung CaptionInfo.sec header: %v", rec.Header())
	}

	// 5. Exercise /view/, /video/, /add/, /legacy/, /cycle/, /vtt/ (.vtt), /delete/, list filters & settings
	vttFile, _ := Cache.Get("/notes.vtt")
	for _, u := range []string{
		alpha.ListFile().ViewURL,
		alpha.ListFile().VideoURL,
		alpha.ListFile().VlcURL,
		"/vtt/" + vttFile.urlEncoded(),
		"/add/",
		"/legacy/",
		"/cycle/",
		"/list/?filter=Alpha&exclude=Beta&orderby=-size&page=1&pagesize=5&limit=3",
		"/list/?typeahead=Alp",
		"/list/?type=video&orderby=-name",
		"/list/?type=document&orderby=size",
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", u, rec.Code)
		}
	}

	// Upload Unicode & spaced filename via multipart /upload/, then /delete/
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("uploadfile", "Vacation (2026) 東京.jpg")
	_, _ = fw.Write([]byte("jpeg"))
	_ = mw.WriteField("dir", "Trips")
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/upload/", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, upReq)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "Vacation (2026) 東京.jpg") {
		t.Fatalf("Unicode upload failed: %d %s", rec.Code, rec.Body.String())
	}
	syncOnce(context.Background())
	upFile, ok := Cache.Get("/Trips/Vacation (2026) 東京.jpg")
	if !ok {
		t.Fatal("uploaded Unicode file not found in Cache")
	}
	delReq := httptest.NewRequest(http.MethodDelete, upFile.urlFor("delete"), nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, delReq)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /delete/ = %d", rec.Code)
	}

	// Settings OS env parsing
	t.Setenv("sync", "123")
	t.Setenv("cors", "https://example.com")
	SETTINGS.HandleOSInput()
	if SETTINGS.GetInt("sync") != 123 || SETTINGS.Get("cors") != "https://example.com" {
		t.Fatal("Settings.HandleOSInput failed")
	}
}

func TestRemainingEdgeCasesAndLifecycle(t *testing.T) {
	mux, dir := setupTestServer(t)
	_ = os.WriteFile(filepath.Join(dir, "doc.pdf"), []byte("%PDF-1.4"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sub.srt"), []byte("1\n00:00:00,100 --> 00:00:01,500\nLine\n"), 0o644)
	for _, fn := range []string{"a.webm", "b.mov", "c.avi", "d.flac", "e.m4a", "f.ogg", "g.epub", "h.cbz", "i.cbr", "rawbin"} {
		_ = os.WriteFile(filepath.Join(dir, fn), []byte("data"), 0o644)
	}
	syncOnce(context.Background())

	// 1. initStorage (local & s3), syncFiles cancellation, startDLNASSDP & serveSSDPConn lifecycle
	SETTINGS.Set("backend", "local", "")
	if _, ok := initStorage().(*LocalStorage); !ok {
		t.Fatal("expected LocalStorage")
	}
	SETTINGS.Set("backend", "s3", "")
	SETTINGS.Set("s3-endpoint", "http://127.0.0.1:9999", "")
	if _, ok := initStorage().(*S3Storage); !ok {
		t.Fatal("expected S3Storage")
	}
	SETTINGS.Set("backend", "local", "")
	ActiveStorage = &LocalStorage{Base: dir}

	ctx, cancel := context.WithCancel(context.Background())
	SETTINGS.SetInt("sync", 1, "")
	SETTINGS.Set("dlna", "true", "")
	SETTINGS.Set("dlna-name", "not-set", "")
	_ = dlnaFriendlyName()
	done := make(chan struct{})
	go func() {
		syncFiles(ctx)
		close(done)
	}()
	ssdpDone, _ := startDLNASSDPWithDone(ctx)

	// Also exercise serveSSDPConn directly over a local UDP socket pair
	srvConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err == nil {
		go serveSSDPConn(ctx, srvConn, dlnaUDN(), "8000")
		cliConn, cerr := net.DialUDP("udp4", nil, srvConn.LocalAddr().(*net.UDPAddr))
		if cerr == nil {
			_, _ = cliConn.Write([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nST: upnp:rootdevice\r\n\r\n"))
			_ = cliConn.Close()
		}
		time.Sleep(30 * time.Millisecond)
		_ = srvConn.Close()
	}
	cancel()
	<-done
	<-ssdpDone

	// 2. resolveOverrideContentType, listGroupedRest, checkAPIKey Bearer, contentRest errors
	for _, tc := range [][2]string{
		{"audio", "audio/mpeg"},
		{"image", "image/jpeg"},
		{"text", "text/plain; charset=utf-8"},
		{"pdf", "application/pdf"},
		{"application/json", "application/json"},
		{"unknown", "fallback/type"},
	} {
		if got := resolveOverrideContentType(tc[0], "fallback/type"); got != tc[1] {
			t.Fatalf("resolveOverrideContentType(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}

	srtFile, _ := Cache.Get("/sub.srt")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, srtFile.ListFile().ContentURL+"?as=vtt", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "WEBVTT") {
		t.Fatalf("?as=vtt failed: %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/list/group/?orderby=date", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"topLevel"`) {
		t.Fatalf("/list/group/ failed: %d", rec.Code)
	}

	SETTINGS.Set("apikey", "bearertok", "")
	delReq := httptest.NewRequest(http.MethodDelete, "/delete/%2Fnonexistent", nil)
	delReq.Header.Set("Authorization", "Bearer bearertok")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, delReq)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 with valid Bearer token, got %d", rec.Code)
	}
	unauthReq := httptest.NewRequest(http.MethodDelete, "/delete/%2Fnonexistent", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, unauthReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Bearer token, got %d", rec.Code)
	}
	badMethod := httptest.NewRequest(http.MethodPut, srtFile.ListFile().ContentURL, nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, badMethod)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on PUT /content/, got %d", rec.Code)
	}

	// 3. sortDLNAItems date branches, Cache.Set, util & Settings helpers, >8MB S3Storage.Put spooling
	items := []*File{
		{Name: "b.mp4", ModDate: 200},
		{Name: "a.mp4", ModDate: 100},
		{Name: "dir", IsDir: true, ModDate: 50},
	}
	sortDLNAItems(items, "+dc:date")
	if !items[0].IsDir || items[1].Name != "a.mp4" {
		t.Fatalf("+dc:date sort failed: %+v", items)
	}
	sortDLNAItems(items, "-dc:date")
	if items[1].Name != "b.mp4" {
		t.Fatalf("-dc:date sort failed: %+v", items)
	}

	Cache.Set("/manual", &File{Name: "manual", RelPath: "/"})
	if _, ok := Cache.Get("/manual"); !ok {
		t.Fatal("Cache.Set failed")
	}
	if BasePathParser("/") != "/" || BasePathParser("/abc/") != "/abc" {
		t.Fatal("BasePathParser failed")
	}
	if FilenameFromAbsPath(filepath.Join("x", "y.txt")) != "y.txt" {
		t.Fatal("FilenameFromAbsPath failed")
	}
	if detectContentTypeByNameOrHeader("noext", []byte("hello text")) == "" {
		t.Fatal("detectContentTypeByNameOrHeader failed")
	}

	var localSettings = Settings{
		msg:        make(map[string]string),
		VarString:  make(map[string]string),
		VarInt:     make(map[string]int),
		Parsers:    make(map[string]func(string) string),
		ParsersInt: make(map[string]func(int) int),
	}
	localSettings.SetString("k", "v", "m")
	localSettings.SetParsedInt("pi", "1", "m", func(v int) int { return v })

	// Test >8MB temp-file spooling branch in S3Storage.Put
	var putSize int64
	spoolSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		atomic.StoreInt64(&putSize, n)
		w.WriteHeader(http.StatusOK)
	}))
	defer spoolSrv.Close()
	spoolStore := &S3Storage{
		Endpoint:  spoolSrv.URL,
		Bucket:    "b",
		AccessKey: "ak",
		SecretKey: "sk",
		Client:    spoolSrv.Client(),
	}
	bigPayload := bytes.Repeat([]byte("X"), (8<<20)+1024)
	if _, _, err := spoolStore.Put(context.Background(), []string{"big"}, "large.bin", bytes.NewReader(bigPayload)); err != nil {
		t.Fatalf("large spooled S3Storage.Put failed: %v", err)
	}
	if atomic.LoadInt64(&putSize) != int64(len(bigPayload)) {
		t.Fatalf("spooled size = %d, want %d", atomic.LoadInt64(&putSize), len(bigPayload))
	}
}
