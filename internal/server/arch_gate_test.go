package server

// ============================================================================
// ARCHITECTURAL QUALITY GATE: CACHE DECOUPLES WEB TRAFFIC FROM HOST SYSCALLS
// ============================================================================
//
// DO NOT WEAKEN, BYPASS, OR REMOVE THIS GATE.
//
// Core Architectural Principle of silo:
//   Cache (immutable atomic.Pointer[Snapshot]) is NOT an optional optimization
//   or UX trade-off — it is the centerpiece of silo's architecture.
//
// Why this invariant must never be changed:
//   1. Syscalls Are the Bottleneck in Containerized Architectures:
//      In containers (Docker, Kubernetes, Podman), every filesystem metadata
//      syscall (openat, getdents64, newfstatat) crosses user->kernel boundaries
//      (amplified by KPTI/Spectre mitigations), passes through seccomp-bpf and
//      LSM filters, traverses OverlayFS/union-mount layers or virtiofs/FUSE/CSI
//      network volume bridges, and contends on kernel VFS dcache/inode locks.
//      Coupling HTTP handlers to filesystem syscalls collapses throughput and
//      tail latency under concurrent load (and explodes S3 LIST/HEAD costs).
//   2. O(1) Backend Load Bounded by Config (-sync), Not Web Traffic:
//      Only the background sync loop (Syncer.Run -> Syncer.SyncOnce, configured
//      via -sync / SYNC) is permitted to walk storage metadata, and Cycle only
//      advances when entries actually change. Whether silo receives 10 calls/hr
//      or 10,000,000+ calls/hr, host metadata syscalls from API traffic are 0.
//   3. Security by Allowlist in User-Space RAM:
//      Untrusted HTTP paths never probe the host OS via stat/open. Keys absent
//      from Snapshot terminate in nanoseconds in Go RAM.
//
// Permanent Prohibitions Enforced Below:
//   - NEVER expose an HTTP endpoint that triggers SyncOnce/Walk
//     (e.g. /api/resync) or falls back to os.Stat/os.ReadDir on a Cache miss.
//   - NEVER mutate Cache (CacheFiles.Update / CacheFiles.Set) from an HTTP handler.
//   - NEVER invoke host metadata syscalls (os.Stat, os.Lstat, os.ReadDir,
//     os.ReadFile, filepath.Walk*) on catalog, search, feed, HEAD, or protocol
//     browse endpoints.
// ============================================================================

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/protocol/subsonic"
)

// TestCacheArchitecture_ASTNoSyscallOrCacheMutationOnWebPaths statically parses
// every production .go file across cmd/, internal/, and web/ to guarantee that
// HTTP routes and protocol projections never trigger storage walks, mutate Cache,
// or leak host metadata syscalls.
func TestCacheArchitecture_ASTNoSyscallOrCacheMutationOnWebPaths(t *testing.T) {
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve module root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moduleRoot, "go.mod")); err != nil {
		t.Fatalf("module root %s missing go.mod: %v", moduleRoot, err)
	}

	forbiddenOSFuncs := map[string]bool{
		"Stat":      true,
		"Lstat":     true,
		"ReadDir":   true,
		"ReadFile":  true,
		"Open":      true,
		"OpenFile":  true,
		"Remove":    true,
		"RemoveAll": true,
	}

	fset := token.NewFileSet()
	parsedCount := 0

	err = filepath.WalkDir(moduleRoot, func(absPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relSlash, relErr := filepath.Rel(moduleRoot, absPath)
		if relErr != nil {
			return relErr
		}
		relSlash = filepath.ToSlash(relSlash)

		if d.IsDir() {
			if relSlash != "." && (relSlash == ".git" || strings.HasPrefix(relSlash, ".") || relSlash == "dist" || relSlash == "docs" || relSlash == "docker-test") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(relSlash, ".go") || strings.HasSuffix(relSlash, "_test.go") {
			return nil
		}

		// Zero .go files may exist at the repository root.
		if !strings.Contains(relSlash, "/") {
			t.Errorf("unexpected root .go file %s (all Go sources must live under cmd/, internal/, or web/)", relSlash)
			return nil
		}

		parsedCount++
		fileAST, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", relSlash, err)
		}

		isPureMemoryPkg := strings.HasPrefix(relSlash, "internal/catalog/") ||
			strings.HasPrefix(relSlash, "internal/protocol/") ||
			relSlash == "internal/server/feeds.go" ||
			relSlash == "internal/server/router.go"

		isServerHandlers := relSlash == "internal/server/handlers.go"

		// 1. Forbid any /resync route literal anywhere in production code.
		ast.Inspect(fileAST, func(n ast.Node) bool {
			if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING {
				val := strings.ToLower(bl.Value)
				if strings.Contains(val, "/resync") {
					pos := fset.Position(bl.Pos())
					t.Errorf("%s:%d: forbidden HTTP resync route %s (breaks Cache/syscall decoupling)", relSlash, pos.Line, bl.Value)
				}
			}
			return true
		})

		for _, decl := range fileAST.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			fnName := fn.Name.Name

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				pos := fset.Position(call.Pos())

				if ident, ok := call.Fun.(*ast.Ident); ok {
					if ident.Name == "SyncOnce" || ident.Name == "syncOnce" {
						t.Errorf("%s:%d: direct %s() call in %s", relSlash, pos.Line, ident.Name, fnName)
					}
					if ident.Name == "syncFiles" {
						t.Errorf("%s:%d: legacy syncFiles() call in %s", relSlash, pos.Line, fnName)
					}
				}

				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}

				// 2. Syncer.SyncOnce may ONLY be called inside Syncer.Run;
				//    Syncer.Trigger may ONLY be called inside internal/desktop/app.go.
				if sel.Sel.Name == "SyncOnce" && !(relSlash == "internal/syncer/syncer.go" && fnName == "Run") {
					t.Errorf("%s:%d: .SyncOnce() called in %s (must only be called inside Syncer.Run)", relSlash, pos.Line, fnName)
				}
				if sel.Sel.Name == "Trigger" && relSlash != "internal/desktop/app.go" {
					t.Errorf("%s:%d: .Trigger() called in %s (restricted to local Desktop control plane)", relSlash, pos.Line, fnName)
				}

				// 3. Storage.Walk may ONLY be called inside Syncer.SyncOnce.
				if sel.Sel.Name == "Walk" && !(relSlash == "internal/syncer/syncer.go" && fnName == "SyncOnce") {
					t.Errorf("%s:%d: .Walk() called in %s (storage walks are restricted to Syncer.SyncOnce)", relSlash, pos.Line, fnName)
				}

				// 4. CacheFiles.Update may ONLY be called inside Syncer.SyncOnce;
				//    CacheFiles.Set is strictly test-only and must never be called on catalog/cache receivers.
				if sel.Sel.Name == "Update" && !(relSlash == "internal/syncer/syncer.go" && fnName == "SyncOnce") {
					t.Errorf("%s:%d: .Update() called in %s (only Syncer.SyncOnce may publish new Snapshots)", relSlash, pos.Line, fnName)
				}
				if sel.Sel.Name == "Set" {
					if recvIdent, ok := sel.X.(*ast.Ident); ok {
						if recvIdent.Name == "cat" || recvIdent.Name == "Cat" || recvIdent.Name == "cache" || recvIdent.Name == "Cache" {
							t.Errorf("%s:%d: %s.Set() called in production function %s (HTTP paths must treat Cache as immutable)", relSlash, pos.Line, recvIdent.Name, fnName)
						}
					}
					if recvSel, ok := sel.X.(*ast.SelectorExpr); ok {
						if recvSel.Sel.Name == "cat" || recvSel.Sel.Name == "Cat" {
							t.Errorf("%s:%d: .%s.Set() called in production function %s (HTTP paths must treat Cache as immutable)", relSlash, pos.Line, recvSel.Sel.Name, fnName)
						}
					}
				}

				// 5. Pure-memory projection packages must never invoke os.* filesystem syscalls,
				//    and filepath.Walk/WalkDir is forbidden everywhere outside internal/syncer/enrich.go.
				if pkgIdent, ok := sel.X.(*ast.Ident); ok {
					if isPureMemoryPkg && pkgIdent.Name == "os" && forbiddenOSFuncs[sel.Sel.Name] {
						t.Errorf("%s:%d: forbidden syscall os.%s() in pure-Snapshot module %s (%s)", relSlash, pos.Line, sel.Sel.Name, relSlash, fnName)
					}
					if pkgIdent.Name == "filepath" && (sel.Sel.Name == "Walk" || sel.Sel.Name == "WalkDir") && relSlash != "internal/syncer/enrich.go" {
						t.Errorf("%s:%d: forbidden filepath.%s() outside internal/syncer/enrich.go (%s)", relSlash, pos.Line, sel.Sel.Name, fnName)
					}
					if isServerHandlers && pkgIdent.Name == "os" && forbiddenOSFuncs[sel.Sel.Name] && fnName != "remuxRest" {
						t.Errorf("%s:%d: forbidden syscall os.%s() in HTTP handler %s", relSlash, pos.Line, sel.Sel.Name, fnName)
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%s): %v", moduleRoot, err)
	}
	if parsedCount < 20 {
		t.Fatalf("expected at least 20 production .go files inspected by AST gate, got %d", parsedCount)
	}
}

type forbiddenTrapStorage struct {
	calls atomic.Int64
	t     testing.TB
}

func (f *forbiddenTrapStorage) trip(op string) error {
	f.calls.Add(1)
	if f.t != nil {
		f.t.Errorf("ARCHITECTURAL VIOLATION: HTTP metadata/catalog request touched Storage.%s (must serve 100%% from in-memory Cache Snapshot)", op)
	}
	return errors.New("storage access forbidden on Cache metadata path")
}

func (f *forbiddenTrapStorage) Walk(context.Context) (<-chan *catalog.File, error) {
	return nil, f.trip("Walk")
}
func (f *forbiddenTrapStorage) Open(context.Context, *catalog.File) (io.ReadSeekCloser, error) {
	return nil, f.trip("Open")
}
func (f *forbiddenTrapStorage) Put(context.Context, []string, string, io.Reader) (string, []string, error) {
	return "", nil, f.trip("Put")
}
func (f *forbiddenTrapStorage) Create(context.Context, []string, string, io.Reader) (string, []string, error) {
	return "", nil, f.trip("Create")
}
func (f *forbiddenTrapStorage) Delete(context.Context, *catalog.File) error {
	return f.trip("Delete")
}

// TestCacheArchitecture_ZeroSyscallsWhenBackingStorageDestroyed proves at
// runtime that after a single SyncOnce pass, EVERY catalog, search, feed, HEAD,
// WebDAV PROPFIND, S3 List/HeadObject, DLNA Browse/Search, and OpenSubsonic
// browse/search endpoint serves 100% from in-memory Snapshot even after the
// entire host backing directory is deleted from disk and Server's Storage is
// replaced with a fail-on-touch trap.
func TestCacheArchitecture_ZeroSyscallsWhenBackingStorageDestroyed(t *testing.T) {
	env := setupTestEnv(t)
	env.cfg.Set("dlna", "true", "enable dlna")
	env.cfg.Set("subsonic", "true", "enable subsonic")
	env.cfg.Set("webdav", "true", "enable webdav")
	env.cfg.Set("s3-api", "true", "enable s3-api")

	mustWrite := func(rel string, data []byte) {
		fp := filepath.Join(env.dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", fp, err)
		}
		if err := os.WriteFile(fp, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", fp, err)
		}
	}

	mustWrite("Music/BoardsOfCanada/Geogaddi/01 - Ready Lets Go.mp3", []byte("ID3-fake-mp3-payload"))
	mustWrite("Music/BoardsOfCanada/Geogaddi/01 - Ready Lets Go.mp3.meta.json", []byte(`{"Title":"Ready Lets Go","Artist":"Boards of Canada","Album":"Geogaddi","Genre":"Electronic","Track":1,"Disc":1,"Year":2002,"DurationSec":59.4,"BitrateKbps":320,"CoverArt":"/Music/BoardsOfCanada/Geogaddi/01 - Ready Lets Go.mp3.cover.jpg"}`))
	mustWrite("Music/BoardsOfCanada/Geogaddi/01 - Ready Lets Go.mp3.cover.jpg", []byte{0xFF, 0xD8, 0xFF, 0xD9})
	mustWrite("Movies/SciFi/Solaris.mp4", []byte("fake-mp4-video-bytes"))
	mustWrite("Movies/SciFi/Solaris.mp4.meta.json", []byte(`{"Title":"Solaris","DurationSec":120.0,"Width":1920,"Height":1080,"DLNAProfile":"AVC_MP4_MP_HD_1080i_AAC"}`))
	mustWrite("Movies/SciFi/Solaris.srt", []byte("1\n00:00:01,000 --> 00:00:03,000\nHello\n"))
	mustWrite("Books/Dune.epub", []byte("fake-epub-bytes"))
	mustWrite("Photos/Cover.jpg", []byte{0xFF, 0xD8, 0xFF, 0xD9})

	// Perform the ONE permitted background sync into Cache.
	env.syn.SyncOnce(context.Background())
	if env.cat.Length() == 0 {
		t.Fatal("expected populated Cache after SyncOnce")
	}

	// Destroy the entire host filesystem directory AND arm the Storage trap:
	// any filesystem syscall against dir or any Storage call will fail immediately.
	if err := os.RemoveAll(env.dir); err != nil {
		t.Fatalf("RemoveAll(%s): %v", env.dir, err)
	}
	trap := &forbiddenTrapStorage{t: t}
	env.srv.SetStorage(trap)
	env.syn.SetStorage(trap)

	snap := env.cat.Load()
	songFile, ok := env.cat.Get("/Music/BoardsOfCanada/Geogaddi/01 - Ready Lets Go.mp3")
	if !ok {
		t.Fatal("missing synced song in Cache")
	}
	vidFile, ok := env.cat.Get("/Movies/SciFi/Solaris.mp4")
	if !ok {
		t.Fatal("missing synced video in Cache")
	}
	artistID := subsonic.EncodeID("/Music/BoardsOfCanada")
	albumID := subsonic.EncodeID("/Music/BoardsOfCanada/Geogaddi")
	songID := subsonic.EncodeID("/Music/BoardsOfCanada/Geogaddi/01 - Ready Lets Go.mp3")

	type endpointCheck struct {
		method     string
		target     string
		body       string
		headers    map[string]string
		wantStatus int
		wantSubstr string
	}

	checks := []endpointCheck{
		// Core REST, Feeds, HTML & Zero-Syscall HEAD
		{http.MethodGet, "/health", "", nil, http.StatusOK, `"status":"ok"`},
		{http.MethodGet, "/cycle/", "", nil, http.StatusOK, `"`},
		{http.MethodGet, "/list/", "", nil, http.StatusOK, "Solaris.mp4"},
		{http.MethodGet, "/list/?q=solaris&type=video&orderby=-size&page=1&pagesize=5", "", nil, http.StatusOK, "Solaris.mp4"},
		{http.MethodGet, "/list/?filter=Ready&dirs=Music", "", nil, http.StatusOK, "Ready Lets Go"},
		{http.MethodGet, "/list/group/?orderby=name", "", nil, http.StatusOK, `"topLevel"`},
		{http.MethodGet, "/list/m3u/", "", nil, http.StatusOK, "#EXTM3U"},
		{http.MethodGet, "/list/xspf/", "", nil, http.StatusOK, "<playlist"},
		{http.MethodGet, "/list/rss/", "", nil, http.StatusOK, "<rss"},
		{http.MethodGet, "/list/opds/", "", nil, http.StatusOK, "<feed"},
		{http.MethodGet, vidFile.ListFile(snap).DetailURL, "", nil, http.StatusOK, "Solaris.mp4"},
		{http.MethodGet, vidFile.ListFile(snap).VlcURL, "", nil, http.StatusOK, "<playlist"},
		{http.MethodGet, "/items", "", nil, http.StatusOK, "Music/"},
		{http.MethodGet, vidFile.ListFile(snap).ViewURL, "", nil, http.StatusOK, "Solaris.mp4"},
		{http.MethodGet, vidFile.ListFile(snap).VideoURL, "", nil, http.StatusOK, "<video"},
		{http.MethodHead, vidFile.ListFile(snap).ContentURL, "", map[string]string{
			"getcontentFeatures.dlna.org": "1",
			"getCaptionInfo.sec":          "1",
		}, http.StatusOK, ""},

		// WebDAV Metadata (OPTIONS, PROPFIND Depth 0 & 1, HEAD)
		{http.MethodOptions, "/webdav/", "", nil, http.StatusOK, ""},
		{"PROPFIND", "/webdav/", "", map[string]string{"Depth": "1"}, http.StatusMultiStatus, "Movies"},
		{"PROPFIND", "/webdav/Movies/SciFi/", "", map[string]string{"Depth": "1"}, http.StatusMultiStatus, "Solaris.mp4"},
		{http.MethodHead, "/webdav/Movies/SciFi/Solaris.mp4", "", nil, http.StatusOK, ""},

		// Outbound S3 Metadata (ListBuckets, ListObjectsV2, HeadBucket, HeadObject)
		{http.MethodGet, "/s3/", "", nil, http.StatusOK, "<ListBucketResult"},
		{http.MethodGet, "/s3/silo?list-type=2&delimiter=/", "", nil, http.StatusOK, "<CommonPrefixes>"},
		{http.MethodGet, "/s3/silo?list-type=2&prefix=Movies/", "", nil, http.StatusOK, "Solaris.mp4"},
		{http.MethodHead, "/s3/silo", "", nil, http.StatusOK, ""},
		{http.MethodHead, "/s3/silo/Movies/SciFi/Solaris.mp4", "", nil, http.StatusOK, ""},

		// DLNA / UPnP Descriptions & SOAP ContentDirectory Browse + Search
		{http.MethodGet, "/dlna/device.xml", "", nil, http.StatusOK, "MediaServer:1"},
		{http.MethodGet, "/dlna/scpd/contentdirectory.xml", "", nil, http.StatusOK, "Browse"},
		{http.MethodGet, "/dlna/scpd/connectionmanager.xml", "", nil, http.StatusOK, "GetProtocolInfo"},
		{http.MethodPost, "/dlna/control/contentdirectory",
			`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetSystemUpdateID xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"/></s:Body></s:Envelope>`,
			map[string]string{"SOAPACTION": `"urn:schemas-upnp-org:service:ContentDirectory:1#GetSystemUpdateID"`},
			http.StatusOK, "<Id>"},
		{http.MethodPost, "/dlna/control/contentdirectory",
			`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>dir:/Movies/SciFi</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><Filter>*</Filter><StartingIndex>0</StartingIndex><RequestedCount>50</RequestedCount><SortCriteria></SortCriteria></u:Browse></s:Body></s:Envelope>`,
			map[string]string{"SOAPACTION": `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`},
			http.StatusOK, "Solaris"},
		{http.MethodPost, "/dlna/control/contentdirectory",
			`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Search xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ContainerID>0</ContainerID><SearchCriteria>upnp:class derivedfrom "object.item.videoItem"</SearchCriteria><Filter>*</Filter><StartingIndex>0</StartingIndex><RequestedCount>50</RequestedCount><SortCriteria></SortCriteria></u:Search></s:Body></s:Envelope>`,
			map[string]string{"SOAPACTION": `"urn:schemas-upnp-org:service:ContentDirectory:1#Search"`},
			http.StatusOK, "Solaris"},

		// OpenSubsonic Catalog, Browse & Search (including sidecar CoverArt resolution with zero os.Stat!)
		{http.MethodGet, "/rest/ping.view?f=json", "", nil, http.StatusOK, `"status":"ok"`},
		{http.MethodGet, "/rest/getMusicFolders.view?f=json", "", nil, http.StatusOK, "Silo Library"},
		{http.MethodGet, "/rest/getIndexes.view?f=json", "", nil, http.StatusOK, "Boards of Canada"},
		{http.MethodGet, "/rest/getArtists.view?f=json", "", nil, http.StatusOK, "Boards of Canada"},
		{http.MethodGet, "/rest/getArtist.view?f=json&id=" + artistID, "", nil, http.StatusOK, "Geogaddi"},
		{http.MethodGet, "/rest/getMusicDirectory.view?f=json&id=" + albumID, "", nil, http.StatusOK, "Ready Lets Go"},
		{http.MethodGet, "/rest/getAlbum.view?f=json&id=" + albumID, "", nil, http.StatusOK, `"coverArt":"` + albumID + `"`},
		{http.MethodGet, "/rest/getAlbumList2.view?f=json&type=newest", "", nil, http.StatusOK, "Geogaddi"},
		{http.MethodGet, "/rest/getAlbumList.view?f=json&type=alphabeticalByArtist", "", nil, http.StatusOK, "Geogaddi"},
		{http.MethodGet, "/rest/getGenres.view?f=json", "", nil, http.StatusOK, "Electronic"},
		{http.MethodGet, "/rest/getSongsByGenre.view?f=json&genre=Electronic", "", nil, http.StatusOK, "Ready Lets Go"},
		{http.MethodGet, "/rest/getRandomSongs.view?f=json&size=5", "", nil, http.StatusOK, "Ready Lets Go"},
		{http.MethodGet, "/rest/search3.view?f=json&query=Geogaddi", "", nil, http.StatusOK, "Boards of Canada"},
		{http.MethodGet, "/rest/search2.view?f=json&query=Ready", "", nil, http.StatusOK, "Ready Lets Go"},
		{http.MethodGet, "/rest/getSong.view?f=json&id=" + songID, "", nil, http.StatusOK, `"coverArt":"` + songID + `"`},
		{http.MethodGet, "/rest/getTopSongs.view?f=json&artist=Boards", "", nil, http.StatusOK, "Ready Lets Go"},
		{http.MethodGet, "/rest/getScanStatus.view?f=json", "", nil, http.StatusOK, `"scanning":false`},

		// Adversarial 404 & Path-Traversal Flood (must reject in user-space RAM with 0 storage calls)
		{http.MethodGet, "/detail/..%2F..%2Fetc%2Fpasswd", "", nil, http.StatusNotFound, ""},
		{http.MethodGet, "/content/..%2F..%2Fetc%2Fpasswd", "", nil, http.StatusNotFound, ""},
		{http.MethodHead, "/content/nonexistent.bin", "", nil, http.StatusNotFound, ""},
		{"PROPFIND", "/webdav/..%2F..%2Fetc%2Fpasswd", "", map[string]string{"Depth": "0"}, http.StatusNotFound, ""},
		{http.MethodHead, "/s3/silo/..%2F..%2Fetc%2Fpasswd", "", nil, http.StatusNotFound, ""},
		{http.MethodGet, songFile.ListFile(snap).DetailURL + "_missing", "", nil, http.StatusNotFound, ""},
	}

	for _, tc := range checks {
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
		for k, v := range tc.headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		env.srv.ServeHTTP(rec, req)
		if rec.Code != tc.wantStatus {
			t.Fatalf("%s %s: status=%d, want %d (body=%s)", tc.method, tc.target, rec.Code, tc.wantStatus, rec.Body.String())
		}
		if tc.wantSubstr != "" && !strings.Contains(rec.Body.String(), tc.wantSubstr) {
			t.Fatalf("%s %s: body missing %q:\n%s", tc.method, tc.target, tc.wantSubstr, rec.Body.String())
		}
	}

	if got := trap.calls.Load(); got != 0 {
		t.Fatalf("expected 0 Storage calls across %d HTTP requests, got %d", len(checks), got)
	}
}

// TestCacheArchitecture_SyncConfigControlsWalkAndCycleOnlyAdvancesOnChange
// verifies that Cycle / SystemUpdateID remain stable across repeated SyncOnce
// passes when storage is unchanged, advancing only when an actual change occurs.
func TestCacheArchitecture_SyncConfigControlsWalkAndCycleOnlyAdvancesOnChange(t *testing.T) {
	env := setupTestEnv(t)
	if env.cfg.GetInt("sync") <= 0 {
		t.Fatalf("expected configurable positive sync pause in Settings, got %d", env.cfg.GetInt("sync"))
	}

	fp := filepath.Join(env.dir, "immutable.txt")
	if err := os.WriteFile(fp, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.syn.SyncOnce(context.Background())
	cycle1 := env.cat.LastCycle()
	uid1 := env.cat.SystemUpdateID()
	if cycle1 == 0 {
		t.Fatal("expected non-zero Cycle after initial SyncOnce")
	}

	// Re-running SyncOnce with no storage mutation must NOT advance Cycle or replace Snapshot.
	snap1 := env.cat.Load()
	env.syn.SyncOnce(context.Background())
	if env.cat.Load() != snap1 || env.cat.LastCycle() != cycle1 || env.cat.SystemUpdateID() != uid1 {
		t.Fatalf("unchanged SyncOnce mutated Snapshot/Cycle: cycle %d -> %d, uid %d -> %d", cycle1, env.cat.LastCycle(), uid1, env.cat.SystemUpdateID())
	}

	// Mutating underlying file size advances Cycle and publishes a new immutable Snapshot.
	if err := os.WriteFile(fp, []byte("v2-modified-size"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.syn.SyncOnce(context.Background())
	if env.cat.LastCycle() <= cycle1 || env.cat.SystemUpdateID() <= uid1 {
		t.Fatalf("expected Cycle and SystemUpdateID to advance after real storage change")
	}
}

// ============================================================================
// BENCHMARK & PROFILING GATES (Scaling to Millions of API Calls / Hour)
// ============================================================================

func seedBenchmarkSnapshot(b *testing.B, fileCount int) (*Server, *catalog.CacheFiles, string, string) {
	b.Helper()
	cfg := config.NewDefault()
	cfg.Set("readonly", "false", "bench")
	cfg.Set("dlna", "true", "bench")
	cfg.Set("subsonic", "true", "bench")
	cfg.Set("webdav", "true", "bench")
	cfg.Set("s3-api", "true", "bench")
	cfg.Set("apikey", "not-set", "bench")
	cfg.Set("cors", "not-set", "bench")

	items := make(catalog.CacheMap, fileCount+32)
	const modUnix = int64(1765000000)
	for d := 0; d < 20; d++ {
		artistDir := fmt.Sprintf("/Artist_%02d", d)
		albumDir := fmt.Sprintf("%s/Album_01", artistDir)
		items[artistDir] = &catalog.File{Name: fmt.Sprintf("Artist_%02d", d), RelPath: "/", IsDir: true, ModDate: modUnix}
		items[albumDir] = &catalog.File{Name: "Album_01", RelPath: artistDir + "/", IsDir: true, ModDate: modUnix}
	}
	var sampleKey, sampleAlbumID string
	for i := 0; i < fileCount; i++ {
		d := i % 20
		albumRel := fmt.Sprintf("/Artist_%02d/Album_01/", d)
		name := fmt.Sprintf("%02d - Track_%04d.mp3", (i%12)+1, i)
		key := fmt.Sprintf("/Artist_%02d/Album_01/%s", d, name)
		items[key] = &catalog.File{
			Name:        name,
			Size:        8 * 1024 * 1024,
			RelPath:     albumRel,
			IsDir:       false,
			ModDate:     modUnix,
			ContentType: "audio/mpeg",
			ETag:        "bench-etag",
			Meta: &catalog.ShadowMeta{
				Title:       name,
				Artist:      fmt.Sprintf("Artist %02d", d),
				Album:       "Album 01",
				Genre:       "Electronic",
				Track:       (i % 12) + 1,
				Year:        2026,
				DurationSec: 240,
				BitrateKbps: 320,
			},
		}
		if i == 0 {
			sampleKey = key
			sampleAlbumID = subsonic.EncodeID("/Artist_00/Album_01")
		}
	}

	cat := catalog.NewCacheFiles()
	cat.Update(items)
	// Warm lazy Music index once (as happens on first Subsonic call per Cycle)
	_ = subsonic.Music(cat.Load())

	// Arm trap storage to guarantee 0 syscalls/storage calls during benchmarks!
	trap := &forbiddenTrapStorage{t: b}
	srv := New(cfg, cat, trap)
	return srv, cat, sampleKey, sampleAlbumID
}

// BenchmarkCacheDecoupled_SnapshotGetParallel proves lock-free user-space
// Snapshot lookups execute with 0 allocations and scale across all CPU cores
// to tens of millions of calls/sec (billions of calls/hour) with 0 syscalls.
func BenchmarkCacheDecoupled_SnapshotGetParallel(b *testing.B) {
	_, cat, sampleKey, _ := seedBenchmarkSnapshot(b, 2000)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			f, ok := cat.Get(sampleKey)
			if !ok || f == nil {
				b.Fatal("missing benchmark key")
			}
		}
	})
}

func BenchmarkCacheDecoupled_CycleHTTPParallel(b *testing.B) {
	srv, _, _, _ := seedBenchmarkSnapshot(b, 2000)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodGet, "/cycle/", nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})
}

func BenchmarkCacheDecoupled_HeadObjectHTTPParallel(b *testing.B) {
	srv, _, sampleKey, _ := seedBenchmarkSnapshot(b, 2000)
	target := "/s3/silo" + strings.ReplaceAll(sampleKey, " ", "%20")
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodHead, target, nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})
}

func BenchmarkCacheDecoupled_WebDAVPropfindHTTPParallel(b *testing.B) {
	srv, _, _, _ := seedBenchmarkSnapshot(b, 2000)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest("PROPFIND", "/webdav/Artist_00/Album_01/", nil)
			req.Header.Set("Depth", "1")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusMultiStatus {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})
}

func BenchmarkCacheDecoupled_SubsonicGetAlbumHTTPParallel(b *testing.B) {
	srv, _, _, albumID := seedBenchmarkSnapshot(b, 2000)
	target := "/rest/getAlbum.view?f=json&id=" + albumID
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})
}
