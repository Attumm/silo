package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var webFS embed.FS

//go:embed index.html
var legacyIndexHTML []byte

var videoTmpl = template.Must(template.New("video").Parse(`<!DOCTYPE html>
<html>
<body>
	<video width="640" height="360" autoplay controls>
		<source src="{{ .ContentURL }}">
		{{ if .SubtitleURL }}<track kind="subtitles" label="Subtitles" src="{{ .SubtitleURL }}" default>{{ end }}
	</video>
</body>
</html>`))

var srtTimingRe = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})\s*-->\s*(\d{2}:\d{2}:\d{2}),(\d{3})`)

func ErrorResponse(w http.ResponseWriter, reason string, httpStatus int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	json.NewEncoder(w).Encode(ErrorMsg{Error: "Error", Reason: reason, HTTPStatus: httpStatus})
}

func checkAPIKey(w http.ResponseWriter, r *http.Request) bool {
	apiKey := SETTINGS.Get("apikey")
	if apiKey != "" && apiKey != "not-set" {
		got := r.Header.Get("X-API-Key")
		if got == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				got = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if !secretEqual(got, apiKey) {
			ErrorResponse(w, "Unauthorized", http.StatusUnauthorized)
			return false
		}
	}
	return true
}

func checkWriteAccess(w http.ResponseWriter, r *http.Request) bool {
	if SETTINGS.Get("readonly") == "true" {
		ErrorResponse(w, "Server is in read-only mode", http.StatusForbidden)
		return false
	}
	return checkAPIKey(w, r)
}

// decodeRouteKey extracts the encoded Cache key after prefix from r.URL.EscapedPath()
// and unescapes it ONCE, preserving literal '%' in filenames and handling Go 1.22+ '%2F'.
func decodeRouteKey(r *http.Request, prefix string) (string, error) {
	escaped := r.URL.EscapedPath()
	if escaped == "" {
		escaped = r.URL.Path
	}
	trimmed := strings.TrimPrefix(escaped, prefix)
	trimmed = strings.TrimPrefix(trimmed, "/")
	unescaped, err := url.PathUnescape(trimmed)
	if err != nil {
		return "", err
	}
	return "/" + strings.TrimLeft(unescaped, "/"), nil
}

func resolveOverrideContentType(asParam, fallback string) string {
	as := strings.TrimSpace(strings.ToLower(asParam))
	switch as {
	case "":
		return fallback
	case "video":
		return "video/mp4"
	case "audio":
		return "audio/mpeg"
	case "image", "img":
		return "image/jpeg"
	case "text", "txt":
		return "text/plain; charset=utf-8"
	case "vtt":
		return "text/vtt; charset=utf-8"
	case "pdf":
		return "application/pdf"
	}
	// Explicit MIME overrides are limited to passive media types so ?as= can
	// never turn an uploaded file into HTML/SVG/JS on silo's own origin.
	mt, _, err := mime.ParseMediaType(as)
	if err != nil || mt == "image/svg+xml" {
		return fallback
	}
	switch {
	case strings.HasPrefix(mt, "video/"), strings.HasPrefix(mt, "audio/"), strings.HasPrefix(mt, "image/"),
		mt == "text/plain", mt == "text/vtt", mt == "application/pdf", mt == "application/json", mt == "application/octet-stream":
		return mt
	}
	return fallback
}

// isActiveContentType reports whether a browser would execute script in ct.
func isActiveContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.Contains(ct, "html") || strings.Contains(ct, "xml") || strings.Contains(ct, "svg") || strings.Contains(ct, "javascript")
}

// sizeOnlyReadSeeker satisfies http.ServeContent on HEAD requests purely from
// in-memory Snapshot metadata without opening a file descriptor or S3 stream.
type sizeOnlyReadSeeker struct {
	size int64
	pos  int64
}

func (s *sizeOnlyReadSeeker) Read(_ []byte) (int, error) { return 0, io.EOF }
func (s *sizeOnlyReadSeeker) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = s.pos + offset
	case io.SeekEnd:
		next = s.size + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek position")
	}
	s.pos = next
	return next, nil
}

func serveFileFromStorage(w http.ResponseWriter, r *http.Request, file *File) {
	asParam := r.URL.Query().Get("as")
	isVTTConvert := strings.EqualFold(asParam, "vtt") && strings.HasSuffix(strings.ToLower(file.Name), ".srt")
	ct := resolveOverrideContentType(asParam, file.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}

	// Zero-syscall HEAD fast path: serve Content-Length, Last-Modified, ETag,
	// conditional 304, and DLNA headers directly from the in-memory Snapshot.
	if r.Method == http.MethodHead && !isVTTConvert && file.Size >= 0 {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", ct)
		if isActiveContentType(ct) {
			w.Header().Set("Content-Security-Policy", "sandbox")
		}
		setDLNAStreamHeaders(w, r, file, ct)
		http.ServeContent(w, r, file.Name, time.Unix(file.ModDate, 0), &sizeOnlyReadSeeker{size: file.Size})
		return
	}

	rsc, err := activeStorage().Open(r.Context(), file)
	if err != nil {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	defer rsc.Close()

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if isVTTConvert {
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(convertSRTToVTT(rsc)))
		return
	}

	w.Header().Set("Content-Type", ct)
	if isActiveContentType(ct) {
		// Stored files are untrusted: render HTML/SVG in an opaque origin.
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	setDLNAStreamHeaders(w, r, file, ct)
	http.ServeContent(w, r, file.Name, time.Unix(file.ModDate, 0), rsc)
}

func handleParameters(w http.ResponseWriter, r *http.Request) []ListFile {
	q := r.URL.Query()
	filters, filterGiven := q["filter"]
	dirs, dirsGiven := q["dirs"]
	orderby, orderByGiven := q["orderby"]
	excludes, excludeGiven := q["exclude"]
	limitStr, limitGiven := q["limit"]
	pageStr, pageGiven := q["page"]
	pageSizeStr, pageSizeGiven := q["pagesize"]
	typeAhead, typeAheadGiven := q["typeahead"]
	searchQ := strings.TrimSpace(q.Get("q"))
	mediaType := strings.TrimSpace(q.Get("type"))

	snap := Cache.Load()
	var listItems []ListFile
	if filterGiven {
		listItems = filter(snap, filters)
	} else if typeAheadGiven {
		listItems = listTypeAhead(snap, typeAhead[0])
		sortBy(listItems, "name")
	} else {
		listItems = list(snap)
	}

	if searchQ != "" {
		lq := strings.ToLower(searchQ)
		filtered := []ListFile{}
		for _, item := range listItems {
			if strings.Contains(strings.ToLower(item.Name), lq) {
				filtered = append(filtered, item)
			}
		}
		listItems = filtered
	}

	if mediaType != "" {
		listItems = filterByType(listItems, mediaType)
	}

	if excludeGiven {
		listItems = exclude(listItems, excludes)
	}

	if dirsGiven {
		listItems = filterDirs(listItems, dirs)
	}

	if orderByGiven {
		sortBy(listItems, orderby[0])
	}

	// Set Total-Items BEFORE pagination/limit slicing
	w.Header().Set("Total-Items", strconv.Itoa(len(listItems)))

	if pageGiven || pageSizeGiven {
		pageSize := 10
		if pageSizeGiven {
			pageSize = intMoreDefault(pageSizeStr[0], 1)
		}
		page := 1
		if pageGiven {
			page = intMoreDefault(pageStr[0], 1)
		}
		w.Header().Set("Page", strconv.Itoa(page))
		w.Header().Set("Page-Size", strconv.Itoa(pageSize))
		listItems = pageOf(listItems, page, pageSize)
	}
	if limitGiven {
		if limit := intMoreDefault(limitStr[0], 1); limit < len(listItems) {
			listItems = listItems[:limit]
		}
	}
	return listItems
}

// pageOf returns the 1-based page of items without overflowing on huge inputs.
func pageOf(items []ListFile, page, pageSize int) []ListFile {
	if page < 1 || pageSize < 1 || page-1 > len(items)/pageSize {
		return []ListFile{}
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []ListFile{}
	}
	end := len(items)
	if pageSize < end-start {
		end = start + pageSize
	}
	return items[start:end]
}

// REST API functions
func healthRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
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
	})
}

func listRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	items := handleParameters(w, r)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(items)
}

func listGroupedRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	items := handleParameters(w, r)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(ListFileToGrouped(items))
}

func detailRest(w http.ResponseWriter, r *http.Request) {
	filename, err := decodeRouteKey(r, "/detail")
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := Cache.Load()
	file, found := snap.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(file.listFile(snap))
}

func contentRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	filename, err := decodeRouteKey(r, "/content")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := Cache.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		serveFileFromStorage(w, r, file)
		return
	case http.MethodDelete:
		if !checkWriteAccess(w, r) {
			return
		}
		if err := activeStorage().Delete(r.Context(), file); err != nil {
			ErrorResponse(w, "File not found", http.StatusNotFound)
			return
		}
		// Cache remains strictly read-only for HTTP requests; sync goroutine updates Cache.
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		ErrorResponse(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
}

func deleteRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	if !checkWriteAccess(w, r) {
		return
	}
	filename, err := decodeRouteKey(r, "/delete")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := Cache.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	if err := activeStorage().Delete(r.Context(), file); err != nil {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func uploadRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	if !checkWriteAccess(w, r) {
		return
	}
	handleMultipartUpload(w, r, nil)
}

// inboxRest provides write-only dropbox isolation into /inbox/<sender>/
// (enabled when -inbox=true, even if main archive is -readonly=true).
func inboxRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	if r.Method != http.MethodPost {
		ErrorResponse(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if SETTINGS.Get("inbox") != "true" {
		if !checkWriteAccess(w, r) {
			return
		}
	} else if !checkAPIKey(w, r) {
		return
	}
	box := cleanFilename(r.URL.Query().Get("user"))
	prefix := []string{"inbox"}
	if box != "" {
		prefix = append(prefix, box)
	}
	handleMultipartUpload(w, r, prefix)
}

func handleMultipartUpload(w http.ResponseWriter, r *http.Request, forcedPrefix []string) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		ErrorResponse(w, "Unable to handle Multipart form", http.StatusBadRequest)
		return
	}
	file, handler, err := r.FormFile("uploadfile")
	if err != nil {
		ErrorResponse(w, "Unable to handle Multipart form", http.StatusBadRequest)
		return
	}
	defer file.Close()

	dirs := append([]string{}, forcedPrefix...)
	if len(forcedPrefix) == 0 {
		if val, ok := r.PostForm["dirs[]"]; ok {
			dirs = append(dirs, val...)
		} else if dir := strings.TrimSpace(r.PostForm.Get("dir")); dir != "" {
			dirs = append(dirs, dir)
		}
	}

	clFilename := cleanFilename(handler.Filename)
	var relKey string
	var dirOut []string
	if forcedPrefix == nil {
		relKey, dirOut, err = activeStorage().Put(r.Context(), dirs, clFilename, file)
	} else {
		// Inbox is write-only: never replace an earlier drop, pick "name (n).ext".
		relKey, dirOut, clFilename, err = createUnique(r, dirs, clFilename, file)
	}
	if err != nil {
		ErrorResponse(w, "Invalid filename or directory", http.StatusBadRequest)
		return
	}

	// Cache is NOT mutated here; background sync loop owns Cache updates.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(UploadSuccesResponse{
		Message:     "Upload succeeded",
		Filename:    clFilename,
		ContentURL:  "/content/" + url.PathEscape(relKey),
		Directories: dirOut,
	})
}

func createUnique(r *http.Request, dirs []string, filename string, src io.ReadSeeker) (string, []string, string, error) {
	ext := filepath.Ext(filename)
	stem := strings.TrimSuffix(filename, ext)
	for i := 0; i < 100; i++ {
		name := filename
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return "", nil, "", err
		}
		relKey, dirOut, err := activeStorage().Create(r.Context(), dirs, name, src)
		if !errors.Is(err, os.ErrExist) {
			return relKey, dirOut, name, err
		}
	}
	return "", nil, "", os.ErrExist
}

func cycleRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(strconv.Itoa(Cache.LastCycleSec()))
}

// ============================================================================
// Subtitles (.srt -> WebVTT on the fly) & Opt-in Container Remuxing (ffmpeg)
// ============================================================================

const maxSubtitleBytes = 10 << 20

func convertSRTToVTT(r io.Reader) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	scanner := bufio.NewScanner(io.LimitReader(r, maxSubtitleBytes))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		line = strings.TrimPrefix(line, "\ufeff")
		line = srtTimingRe.ReplaceAllString(line, "$1.$2 --> $3.$4")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func vttRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	key, err := decodeRouteKey(r, "/vtt")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, ok := Cache.Get(key)
	if !ok || file.IsDir {
		ErrorResponse(w, "Subtitle not found", http.StatusNotFound)
		return
	}
	if file.Size > maxSubtitleBytes {
		ErrorResponse(w, "Subtitle exceeds size limit", http.StatusRequestEntityTooLarge)
		return
	}
	rsc, err := activeStorage().Open(r.Context(), file)
	if err != nil {
		ErrorResponse(w, "Subtitle not found", http.StatusNotFound)
		return
	}
	defer rsc.Close()

	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	if strings.HasSuffix(strings.ToLower(file.Name), ".vtt") {
		http.ServeContent(w, r, file.Name, time.Unix(file.ModDate, 0), rsc)
		return
	}
	vtt := convertSRTToVTT(rsc)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(vtt))
}

func hasFFmpeg() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

var remuxSem = make(chan struct{}, 4)

func remuxRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	if SETTINGS.Get("remux") != "true" || !hasFFmpeg() {
		ErrorResponse(w, "Remuxing is disabled or ffmpeg is unavailable", http.StatusNotImplemented)
		return
	}
	key, err := decodeRouteKey(r, "/remux")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, ok := Cache.Get(key)
	if !ok || file.IsDir {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}

	select {
	case remuxSem <- struct{}{}:
		defer func() { <-remuxSem }()
	case <-r.Context().Done():
		return
	}

	// If backed by LocalStorage (or cached local file), pass the seekable OS file path directly
	// to ffmpeg so non-faststart MP4/MOV files (moov atom at EOF) remux cleanly!
	inputSpec := "pipe:0"
	var src io.ReadSeekCloser
	if file.AbsPath != "" {
		if st, statErr := os.Stat(file.fullPath()); statErr == nil && !st.IsDir() {
			inputSpec = file.fullPath()
		}
	}
	if inputSpec == "pipe:0" {
		opened, openErr := activeStorage().Open(r.Context(), file)
		if openErr != nil {
			ErrorResponse(w, "File not found", http.StatusNotFound)
			return
		}
		defer opened.Close()
		if osf, isOSFile := opened.(*os.File); isOSFile {
			if st, statErr := osf.Stat(); statErr == nil && st.Mode().IsRegular() {
				inputSpec = osf.Name()
			}
		}
		if inputSpec == "pipe:0" {
			src = opened
		}
	}

	cmd := exec.CommandContext(
		r.Context(),
		"ffmpeg",
		"-loglevel", "error",
		"-i", inputSpec,
		"-c:v", "copy",
		"-c:a", "aac",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4",
		"pipe:1",
	)
	if src != nil {
		cmd.Stdin = src
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		ErrorResponse(w, "Unable to initialize remux stream", http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		ErrorResponse(w, "Unable to start ffmpeg", http.StatusInternalServerError)
		return
	}
	// Read initial bytes before committing 200 OK so immediate container/moov failures return 502!
	firstChunk := make([]byte, 4096)
	nFirst, firstErr := stdout.Read(firstChunk)
	if nFirst == 0 {
		_ = cmd.Wait()
		if firstErr != nil && firstErr != io.EOF {
			ErrorResponse(w, "Unable to remux media stream", http.StatusBadGateway)
			return
		}
		ErrorResponse(w, "Unable to remux media stream", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(firstChunk[:nFirst])
	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

// ============================================================================
// Embedded Web Frontend & Semantic Autoindex / HTML Views
// ============================================================================

func webHandler() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("unable to load embedded web assets: %v", err)
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setHeader(w)
		fileServer.ServeHTTP(w, r)
	})
}

// itemsView serves clean single-anchor Apache/Nginx-style Autoindex HTML
// (compatible with rclone :http:, wget -r, curl, Kodi HTTP sources, and VLC).
func itemsView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	listItems := handleParameters(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\"><title>Index of /</title></head><body>\n<h1>Index of /</h1>\n<ul>\n")
	for _, item := range listItems {
		name := template.HTMLEscapeString(item.Name)
		if item.IsDir {
			q := url.Values{}
			for _, d := range item.Directories {
				q.Add("dirs", d)
			}
			q.Add("dirs", item.Name)
			b.WriteString(fmt.Sprintf("  <li><a href=\"/items?%s\">%s/</a></li>\n", q.Encode(), name))
			continue
		}
		b.WriteString(fmt.Sprintf("  <li><a href=\"%s\">%s</a></li>\n", item.ContentURL, name))
	}
	b.WriteString("</ul>\n</body></html>\n")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(b.String()))
}

func viewView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	filename, err := decodeRouteKey(r, "/view")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := Cache.Load()
	file, found := snap.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	lf := file.listFile(snap)
	safeName := template.HTMLEscapeString(file.Name)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><body>
		<h1>%s</h1>
		<p>Video <a href="%s">%s</a> | <a href="%s">Open in VLC (.xspf)</a></p>
		<p>Content <a href="%s" download>download</a></p>
		<p>Image <img src="%s"></p>
	</body></html>`, safeName, lf.VideoURL, safeName, lf.VlcURL, lf.ContentURL, lf.ContentURL)
}

func videoView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	filename, err := decodeRouteKey(r, "/video")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := Cache.Load()
	file, found := snap.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := videoTmpl.Execute(w, file.listFile(snap)); err != nil {
		log.Printf("videoView template error: %v", err)
	}
}

func addView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html><html><body>
		<form enctype="multipart/form-data" action="/upload/" method="post">
			<input type="file" name="uploadfile" />
			<input type="text" name="dirs[]" value=""/>
			<input type="submit" value="upload" />
		</form>
	</body></html>`)
}
