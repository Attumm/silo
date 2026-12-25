package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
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

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/pathutil"
	"github.com/Attumm/silo/web"
)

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
	json.NewEncoder(w).Encode(catalog.ErrorMsg{Error: "Error", Reason: reason, HTTPStatus: httpStatus})
}

func drainSmallUnreadBody(r *http.Request) {
	if r != nil && r.Body != nil && r.ContentLength >= 0 && r.ContentLength <= 64<<10 {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
	}
}

func (s *Server) checkAPIKey(w http.ResponseWriter, r *http.Request) bool {
	apiKey := s.Cfg.Get("apikey")
	if apiKey != "" && apiKey != "not-set" {
		got := r.Header.Get("X-API-Key")
		if got == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				got = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if !pathutil.SecretEqual(got, apiKey) {
			drainSmallUnreadBody(r)
			ErrorResponse(w, "Unauthorized", http.StatusUnauthorized)
			return false
		}
	}
	return true
}

func (s *Server) checkWriteAccess(w http.ResponseWriter, r *http.Request) bool {
	if s.Cfg.Get("readonly") == "true" {
		drainSmallUnreadBody(r)
		ErrorResponse(w, "Server is in read-only mode", http.StatusForbidden)
		return false
	}
	return s.checkAPIKey(w, r)
}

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

func isActiveContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.Contains(ct, "html") || strings.Contains(ct, "xml") || strings.Contains(ct, "svg") || strings.Contains(ct, "javascript")
}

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

func (s *Server) ServeFileFromStorage(w http.ResponseWriter, r *http.Request, file *catalog.File) {
	asParam := r.URL.Query().Get("as")
	isVTTConvert := strings.EqualFold(asParam, "vtt") && strings.HasSuffix(strings.ToLower(file.Name), ".srt")
	ct := resolveOverrideContentType(asParam, file.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}

	if r.Method == http.MethodHead && !isVTTConvert && file.Size >= 0 {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", ct)
		if isActiveContentType(ct) {
			w.Header().Set("Content-Security-Policy", "sandbox")
		}
		s.DLNA.SetStreamHeaders(w, r, file, ct)
		http.ServeContent(w, r, file.Name, time.Unix(file.ModDate, 0), &sizeOnlyReadSeeker{size: file.Size})
		return
	}

	rsc, err := s.Store().Open(r.Context(), file)
	if err != nil {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	defer rsc.Close()

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if isVTTConvert {
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(ConvertSRTToVTT(rsc)))
		return
	}

	w.Header().Set("Content-Type", ct)
	if isActiveContentType(ct) {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	s.DLNA.SetStreamHeaders(w, r, file, ct)
	http.ServeContent(w, r, file.Name, time.Unix(file.ModDate, 0), rsc)
}

func (s *Server) handleParameters(w http.ResponseWriter, r *http.Request) []catalog.ListFile {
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

	snap := s.Cat.Load()
	var listItems []catalog.ListFile
	if filterGiven {
		listItems = catalog.Filter(snap, filters)
	} else if typeAheadGiven {
		listItems = catalog.ListTypeAhead(snap, typeAhead[0])
		catalog.SortBy(listItems, "name")
	} else {
		listItems = catalog.List(snap)
	}

	if searchQ != "" {
		lq := strings.ToLower(searchQ)
		filtered := []catalog.ListFile{}
		for _, item := range listItems {
			if strings.Contains(strings.ToLower(item.Name), lq) {
				filtered = append(filtered, item)
			}
		}
		listItems = filtered
	}

	if mediaType != "" {
		listItems = catalog.FilterByType(listItems, mediaType)
	}

	if excludeGiven {
		listItems = catalog.Exclude(listItems, excludes)
	}

	if dirsGiven {
		listItems = catalog.FilterDirs(listItems, dirs)
	}

	if q.Get("direct") == "1" && searchQ == "" && (mediaType == "" || mediaType == "all") && !filterGiven && !typeAheadGiven {
		listItems = directChildrenOf(listItems, dirs)
	}

	if orderByGiven {
		catalog.SortBy(listItems, orderby[0])
		if q.Get("direct") == "1" {
			dirsFirst := make([]catalog.ListFile, 0, len(listItems))
			for _, it := range listItems {
				if it.IsDir {
					dirsFirst = append(dirsFirst, it)
				}
			}
			for _, it := range listItems {
				if !it.IsDir {
					dirsFirst = append(dirsFirst, it)
				}
			}
			listItems = dirsFirst
		}
	}

	w.Header().Set("Total-Items", strconv.Itoa(len(listItems)))

	if pageGiven || pageSizeGiven {
		pageSize := 10
		if pageSizeGiven {
			pageSize = pathutil.IntMoreDefault(pageSizeStr[0], 1)
		}
		page := 1
		if pageGiven {
			page = pathutil.IntMoreDefault(pageStr[0], 1)
		}
		w.Header().Set("Page", strconv.Itoa(page))
		w.Header().Set("Page-Size", strconv.Itoa(pageSize))
		listItems = pageOf(listItems, page, pageSize)
	}
	if limitGiven {
		if limit := pathutil.IntMoreDefault(limitStr[0], 1); limit < len(listItems) {
			listItems = listItems[:limit]
		}
	}
	return listItems
}

func directChildrenOf(items []catalog.ListFile, cur []string) []catalog.ListFile {
	depth := len(cur)
	direct := make([]catalog.ListFile, 0, 64)
	haveDir := make(map[string]int)
	childFiles := make(map[string]int)
	childSubdirs := make(map[string]map[string]struct{})

	for _, it := range items {
		d := it.Directories
		if len(d) < depth || !catalog.SubDir(d, cur) {
			continue
		}
		if len(d) == depth {
			if it.IsDir {
				if existingIdx, ok := haveDir[it.Name]; ok {
					if it.ModDate < direct[existingIdx].ModDate {
						it.ModDate = direct[existingIdx].ModDate
					}
					direct[existingIdx] = it
					continue
				}
				haveDir[it.Name] = len(direct)
			}
			direct = append(direct, it)
			continue
		}
		subName := d[depth]
		if _, ok := haveDir[subName]; !ok {
			curCopy := make([]string, depth)
			copy(curCopy, cur)
			haveDir[subName] = len(direct)
			direct = append(direct, catalog.ListFile{
				Name:        subName,
				ModDate:     it.ModDate,
				SizeBytes:   "0",
				IsDir:       true,
				Directories: curCopy,
			})
		} else if it.ModDate > direct[haveDir[subName]].ModDate {
			direct[haveDir[subName]].ModDate = it.ModDate
		}
		if len(d) == depth+1 && !it.IsDir {
			childFiles[subName]++
		} else {
			childSub := it.Name
			if len(d) > depth+1 {
				childSub = d[depth+1]
			}
			m := childSubdirs[subName]
			if m == nil {
				m = make(map[string]struct{})
				childSubdirs[subName] = m
			}
			m[childSub] = struct{}{}
		}
	}

	for name, idx := range haveDir {
		direct[idx].ChildCount = childFiles[name] + len(childSubdirs[name])
	}
	return direct
}

func pageOf(items []catalog.ListFile, page, pageSize int) []catalog.ListFile {
	if page < 1 || pageSize < 1 || page-1 > len(items)/pageSize {
		return []catalog.ListFile{}
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []catalog.ListFile{}
	}
	end := len(items)
	if pageSize < end-start {
		end = start + pageSize
	}
	return items[start:end]
}

func (s *Server) healthRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.SetHeader(w)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"status":    "ok",
		"version":   config.Version(),
		"backend":   s.Cfg.Get("backend"),
		"items":     s.Cat.Length(),
		"lastCycle": s.Cat.LastCycleSec(),
		"readonly":  s.Cfg.Get("readonly") == "true",
		"inbox":     s.Cfg.Get("inbox") == "true",
		"remux":     s.Cfg.Get("remux") == "true" && config.HasFFmpeg(),
		"dlna":      s.Cfg.Get("dlna") == "true",
		"dlnaName":  s.DLNA.FriendlyName(),
		"subsonic":  s.Cfg.Get("subsonic") == "true",
		"webdav":    s.Cfg.Get("webdav") == "true",
		"s3Api":     s.Cfg.Get("s3-api") == "true",
	})
}

func (s *Server) listRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.SetHeader(w)
	items := s.handleParameters(w, r)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(items)
}

func (s *Server) listGroupedRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.SetHeader(w)
	items := s.handleParameters(w, r)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(catalog.ListFileToGrouped(items))
}

func (s *Server) detailRest(w http.ResponseWriter, r *http.Request) {
	filename, err := decodeRouteKey(r, "/detail")
	w.Header().Set("Content-Type", "application/json")
	s.SetHeader(w)
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := s.Cat.Load()
	file, found := snap.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(file.ListFile(snap))
}

func (s *Server) contentRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	filename, err := decodeRouteKey(r, "/content")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := s.Cat.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.ServeFileFromStorage(w, r, file)
		return
	case http.MethodDelete:
		if !s.checkWriteAccess(w, r) {
			return
		}
		if err := s.Store().Delete(r.Context(), file); err != nil {
			ErrorResponse(w, "File not found", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		ErrorResponse(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
}

func (s *Server) deleteRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	if !s.checkWriteAccess(w, r) {
		return
	}
	filename, err := decodeRouteKey(r, "/delete")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := s.Cat.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	if err := s.Store().Delete(r.Context(), file); err != nil {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) uploadRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	if !s.checkWriteAccess(w, r) {
		return
	}
	s.handleMultipartUpload(w, r, nil)
}

func (s *Server) inboxRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	if r.Method != http.MethodPost {
		ErrorResponse(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Cfg.Get("inbox") != "true" {
		if !s.checkWriteAccess(w, r) {
			return
		}
	} else if !s.checkAPIKey(w, r) {
		return
	}
	box := pathutil.CleanFilename(r.URL.Query().Get("user"))
	prefix := []string{"inbox"}
	if box != "" {
		prefix = append(prefix, box)
	}
	s.handleMultipartUpload(w, r, prefix)
}

func (s *Server) handleMultipartUpload(w http.ResponseWriter, r *http.Request, forcedPrefix []string) {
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

	clFilename := pathutil.CleanFilename(handler.Filename)
	var relKey string
	var dirOut []string
	if forcedPrefix == nil {
		relKey, dirOut, err = s.Store().Put(r.Context(), dirs, clFilename, file)
	} else {
		relKey, dirOut, clFilename, err = s.createUnique(r, dirs, clFilename, file)
	}
	if err != nil {
		ErrorResponse(w, "Invalid filename or directory", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(catalog.UploadSuccesResponse{
		Message:     "Upload succeeded",
		Filename:    clFilename,
		ContentURL:  "/content/" + url.PathEscape(relKey),
		Directories: dirOut,
	})
}

func (s *Server) createUnique(r *http.Request, dirs []string, filename string, src io.ReadSeeker) (string, []string, string, error) {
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
		relKey, dirOut, err := s.Store().Create(r.Context(), dirs, name, src)
		if !errors.Is(err, os.ErrExist) {
			return relKey, dirOut, name, err
		}
	}
	return "", nil, "", os.ErrExist
}

func (s *Server) cycleRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.SetHeader(w)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(strconv.Itoa(s.Cat.LastCycleSec()))
}

const maxSubtitleBytes = 10 << 20

func ConvertSRTToVTT(r io.Reader) string {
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

func (s *Server) vttRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	key, err := decodeRouteKey(r, "/vtt")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, ok := s.Cat.Get(key)
	if !ok || file.IsDir {
		ErrorResponse(w, "Subtitle not found", http.StatusNotFound)
		return
	}
	if file.Size > maxSubtitleBytes {
		ErrorResponse(w, "Subtitle exceeds size limit", http.StatusRequestEntityTooLarge)
		return
	}
	rsc, err := s.Store().Open(r.Context(), file)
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
	vtt := ConvertSRTToVTT(rsc)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(vtt))
}

func (s *Server) remuxRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	if s.Cfg.Get("remux") != "true" || !config.HasFFmpeg() {
		ErrorResponse(w, "Remuxing is disabled or ffmpeg is unavailable", http.StatusNotImplemented)
		return
	}
	key, err := decodeRouteKey(r, "/remux")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, ok := s.Cat.Get(key)
	if !ok || file.IsDir {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}

	select {
	case s.remuxSem <- struct{}{}:
		defer func() { <-s.remuxSem }()
	case <-r.Context().Done():
		return
	}

	inputSpec := "pipe:0"
	var src io.ReadSeekCloser
	if file.AbsPath != "" {
		if st, statErr := os.Stat(file.FullPath()); statErr == nil && !st.IsDir() {
			inputSpec = file.FullPath()
		}
	}
	if inputSpec == "pipe:0" {
		opened, openErr := s.Store().Open(r.Context(), file)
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

func (s *Server) webHandler() http.Handler {
	fileServer := http.FileServer(http.FS(web.PublicUIFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Cfg.Get("webui") == "false" {
			ErrorResponse(w, "Web UI is disabled", http.StatusNotFound)
			return
		}
		s.SetHeader(w)
		fileServer.ServeHTTP(w, r)
	})
}

func (s *Server) itemsView(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	listItems := s.handleParameters(w, r)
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

func (s *Server) viewView(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	filename, err := decodeRouteKey(r, "/view")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := s.Cat.Load()
	file, found := snap.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	lf := file.ListFile(snap)
	safeName := template.HTMLEscapeString(file.Name)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><body>
		<h1>%s</h1>
		<p>Video <a href="%s">%s</a> | <a href="%s">Open in VLC (.xspf)</a></p>
		<p>Content <a href="%s" download>download</a></p>
		<p>Image <img src="%s"></p>
	</body></html>`, safeName, lf.VideoURL, safeName, lf.VlcURL, lf.ContentURL, lf.ContentURL)
}

func (s *Server) videoView(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	filename, err := decodeRouteKey(r, "/video")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := s.Cat.Load()
	file, found := snap.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := videoTmpl.Execute(w, file.ListFile(snap)); err != nil {
		log.Printf("videoView template error: %v", err)
	}
}

func (s *Server) addView(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html><html><body>
		<form enctype="multipart/form-data" action="/upload/" method="post">
			<input type="file" name="uploadfile" />
			<input type="text" name="dirs[]" value=""/>
			<input type="submit" value="upload" />
		</form>
	</body></html>`)
}
