package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed web/*
var webFS embed.FS

var videoTmpl = template.Must(template.New("video").Parse(`
	<html>
	<body>
		<video width="320" height="240" autoplay controls>
		<source src="{{ .ContentURL }}">
		</video>
	</body>
	</html>`))

func ErrorResponse(w http.ResponseWriter, reason string, httpStatus int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	json.NewEncoder(w).Encode(ErrorMsg{Error: "Error", Reason: reason, HTTPStatus: httpStatus})
}

func checkWriteAccess(w http.ResponseWriter, r *http.Request) bool {
	if SETTINGS.Get("readonly") == "true" {
		ErrorResponse(w, "Server is in read-only mode", http.StatusForbidden)
		return false
	}
	apiKey := SETTINGS.Get("apikey")
	if apiKey != "" && apiKey != "not-set" {
		got := r.Header.Get("X-API-Key")
		if got == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				got = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if got != apiKey {
			ErrorResponse(w, "Unauthorized", http.StatusUnauthorized)
			return false
		}
	}
	return true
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

	var listItems []ListFile
	if filterGiven {
		listItems = filter(Cache, filters)
	} else if typeAheadGiven {
		listItems = listTypeAhead(Cache, typeAhead[0])
		sortBy(listItems, "name")
	} else {
		listItems = list(Cache)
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

	if !limitGiven && !pageGiven {
		return listItems
	}

	limit := len(listItems)
	if limitGiven {
		limit = intMoreDefault(limitStr[0], 1)
	}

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

	start := (page - 1) * pageSize
	if start >= len(listItems) {
		return []ListFile{}
	}
	end := start + pageSize
	if end > len(listItems) {
		end = len(listItems)
	}
	if len(listItems) <= limit {
		return listItems[start:end]
	}
	listItems = listItems[start:end]
	if len(listItems) < limit {
		return listItems
	}
	return listItems[:limit]
}

// REST API functions
func healthRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"status":    "ok",
		"items":     Cache.Length(),
		"lastCycle": Cache.LastCycleSec(),
		"readonly":  SETTINGS.Get("readonly") == "true",
	})
}

func listRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	items := handleParameters(w, r)

	w.Header().Set("Total-Items", strconv.Itoa(len(items)))
	w.WriteHeader(http.StatusOK)

	json.NewEncoder(w).Encode(items)
}

func listGroupedRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	items := handleParameters(w, r)

	w.Header().Set("Total-Items", strconv.Itoa(len(items)))
	w.WriteHeader(http.StatusOK)

	json.NewEncoder(w).Encode(ListFileToGrouped(items))
}

func cleanRoutePath(rawPath, prefix string) (string, error) {
	trimmed := strings.TrimPrefix(rawPath, prefix)
	unescaped, err := url.PathUnescape(trimmed)
	if err != nil {
		return "", err
	}
	return "/" + strings.TrimLeft(unescaped, "/"), nil
}

func detailRest(w http.ResponseWriter, r *http.Request) {
	filename, err := cleanRoutePath(r.URL.Path, "/detail")
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := Cache.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(file.ListFile())
}

func contentRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	filename, err := cleanRoutePath(r.URL.Path, "/content")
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
		http.ServeFile(w, r, file.fullPath())
		return
	case http.MethodDelete:
		if !checkWriteAccess(w, r) {
			return
		}
		if err := os.Remove(file.fullPath()); err != nil {
			ErrorResponse(w, "File not found", http.StatusNotFound)
			return
		}
		Cache.Delete(filename)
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
	filename, err := cleanRoutePath(r.URL.Path, "/delete")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := Cache.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	if err := os.Remove(file.fullPath()); err != nil {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	Cache.Delete(filename)
	w.WriteHeader(http.StatusNoContent)
}

func uploadRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	if !checkWriteAccess(w, r) {
		return
	}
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

	dirs := []string{}
	if val, ok := r.PostForm["dirs[]"]; ok {
		dirs = val
	} else if dir := strings.TrimSpace(r.PostForm.Get("dir")); dir != "" {
		dirs = []string{dir}
	}

	clFilename := cleanFilename(handler.Filename)
	fp, err := safeJoinBase(SETTINGS.Get("base"), dirs, clFilename)
	if err != nil {
		ErrorResponse(w, "Invalid filename or directory", http.StatusBadRequest)
		return
	}

	if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
		ErrorResponse(w, "Unable to create directory", http.StatusInternalServerError)
		return
	}

	f, err := os.OpenFile(fp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		ErrorResponse(w, "Unable to store file", http.StatusBadRequest)
		return
	}
	if _, err := io.Copy(f, file); err != nil {
		f.Close()
		ErrorResponse(w, "Unable to write file", http.StatusInternalServerError)
		return
	}
	if err := f.Close(); err != nil {
		ErrorResponse(w, "Unable to finalize file", http.StatusInternalServerError)
		return
	}

	info, err := os.Stat(fp)
	absBase, _ := filepath.Abs(SETTINGS.Get("base"))
	relPath := strings.TrimPrefix(fp, absBase)
	relDir := filepath.Dir(relPath)
	if !strings.HasSuffix(relDir, string(filepath.Separator)) {
		relDir += string(filepath.Separator)
	}

	if err == nil {
		cached := &File{
			Name:    clFilename,
			Size:    info.Size(),
			AbsPath: filepath.Dir(fp),
			RelPath: relDir,
			IsDir:   false,
			ModDate: info.ModTime().Unix(),
		}
		cached.SetContentType()
		Cache.Set(cached.relativePath(), cached)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(UploadSuccesResponse{
		Message:     "Upload succeeded",
		Filename:    clFilename,
		ContentURL:  "/content/" + url.PathEscape(relPath),
		Directories: removeEmpty(strings.Split(filepath.ToSlash(relDir), "/")),
	})
}

func cycleRest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	setHeader(w)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(strconv.Itoa(Cache.LastCycleSec()))
}

// Embedded Web Frontend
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

// Legacy HTML Views
func itemsView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	listItems := handleParameters(w, r)
	items := []string{}
	for _, item := range listItems {
		items = append(items, fmt.Sprintf("<a href=\"%s\">%s</a>", item.ViewURL, template.HTMLEscapeString(item.Name)))
	}
	fmt.Fprintf(w, "<html><body>%s</body></html>", strings.Join(items, "<br>"))
}

func viewView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	filename, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/view"))
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := Cache.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	safeName := template.HTMLEscapeString(file.Name)
	fmt.Fprintf(w, `<html><body>
		<h1>%s</h1>
		<p>Video <a href="/video%s">%s</a></p>
		<p>Content <a href="/content%s" download>download</a></p>
		<p>Image <img src="/content%s"></p>
	</body></html>`, safeName, file.urlEncoded(), safeName, file.urlEncoded(), file.urlEncoded())
}

func videoView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	filename, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/video"))
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	file, found := Cache.Get(filename)
	if !found {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	if err := videoTmpl.Execute(w, file.ListFile()); err != nil {
		log.Printf("videoView template error: %v", err)
	}
}

func addView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	fmt.Fprint(w, `<html><body>
		<form enctype="multipart/form-data" action="/upload/" method="post">
			<input type="file" name="uploadfile" />
			<input type="text" name="dirs[]" value=""/>
			<input type="submit" value="upload" />
		</form>
	</body></html>`)
}
