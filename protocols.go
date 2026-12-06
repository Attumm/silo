package main

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

func baseExternalURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if fwdHost := r.Header.Get("X-Forwarded-Host"); fwdHost != "" {
		host = fwdHost
	}
	if host == "" {
		host = SETTINGS.Get("host")
	}
	return scheme + "://" + host
}

func pairedRawSubtitleURL(base string, item ListFile) string {
	if item.ContentURL == "" {
		return ""
	}
	// Resolve original File in Cache to attach raw .srt/.ass/.vtt directly for VLC
	key, err := url.PathUnescape(strings.TrimPrefix(item.ContentURL, "/content/"))
	if err != nil {
		return ""
	}
	f, ok := Cache.Get(key)
	if !ok {
		return ""
	}
	sub, ok := findPairedSubtitle(Cache, *f)
	if !ok {
		return ""
	}
	return base + sub.urlFor("content")
}

// ============================================================================
// 1. Dynamic M3U8 Playlist (GET /list/m3u/) — VLC, MPV, IINA, foobar2000
// ============================================================================

func listM3URest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	items := handleParameters(w, r)
	base := baseExternalURL(r)

	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, item := range items {
		if item.IsDir {
			continue
		}
		title := item.Name
		if item.Meta != nil && item.Meta.Title != "" {
			title = item.Meta.Title
		}
		b.WriteString("#EXTINF:-1,")
		b.WriteString(strings.ReplaceAll(title, "\n", " "))
		b.WriteByte('\n')
		if subURL := pairedRawSubtitleURL(base, item); subURL != "" {
			b.WriteString("#EXTVLCOPT:sub-file=")
			b.WriteString(subURL)
			b.WriteByte('\n')
		}
		b.WriteString(base)
		b.WriteString(item.ContentURL)
		b.WriteByte('\n')
	}
	w.Write([]byte(b.String()))
}

// ============================================================================
// 2. VLC Native XSPF Playlist (GET /list/xspf/ & GET /vlc/<encoded-key>)
// Preserves folder hierarchy via <vlc:node> and attaches remote subtitles!
// ============================================================================

func listXSPFRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	items := handleParameters(w, r)
	writeXSPFResponse(w, r, "Silo Playlist", items)
}

func singleVLCView(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	key, err := decodeRouteKey(r, "/vlc")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	f, ok := Cache.Get(key)
	if !ok || f.IsDir {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	lf := f.ListFile()
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", f.Name+".xspf"))
	writeXSPFResponse(w, r, f.Name, []ListFile{lf})
}

func writeXSPFResponse(w http.ResponseWriter, r *http.Request, playlistTitle string, items []ListFile) {
	base := baseExternalURL(r)
	w.Header().Set("Content-Type", "application/xspf+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	trackIDByURL := make(map[string]int)
	var tracks []ListFile
	for _, item := range items {
		if item.IsDir {
			continue
		}
		id := len(tracks)
		trackIDByURL[item.ContentURL] = id
		tracks = append(tracks, item)
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<playlist xmlns="http://xspf.org/ns/0/" xmlns:vlc="http://www.videolan.org/vlc/playlist/ns/0/" version="1">` + "\n")
	b.WriteString("  <title>" + xmlEscape(playlistTitle) + "</title>\n")
	b.WriteString("  <trackList>\n")
	for id, item := range tracks {
		title := item.Name
		if item.Meta != nil && item.Meta.Title != "" {
			title = item.Meta.Title
		}
		b.WriteString("    <track>\n")
		b.WriteString("      <location>" + xmlEscape(base+item.ContentURL) + "</location>\n")
		b.WriteString("      <title>" + xmlEscape(title) + "</title>\n")
		if item.Meta != nil && item.Meta.Description != "" {
			b.WriteString("      <annotation>" + xmlEscape(item.Meta.Description) + "</annotation>\n")
		}
		b.WriteString(fmt.Sprintf("      <extension application=\"http://www.videolan.org/vlc/playlist/0\">\n        <vlc:id>%d</vlc:id>\n", id))
		if subURL := pairedRawSubtitleURL(base, item); subURL != "" {
			b.WriteString("        <vlc:option>sub-file=" + xmlEscape(subURL) + "</vlc:option>\n")
		}
		b.WriteString("      </extension>\n")
		b.WriteString("    </track>\n")
	}
	b.WriteString("  </trackList>\n")

	// Render hierarchical <vlc:node> folder tree from ListFileGrouped
	grouped := ListFileToGrouped(items)
	b.WriteString("  <extension application=\"http://www.videolan.org/vlc/playlist/0\">\n")
	writeVLCNodes(&b, grouped.Grouped, trackIDByURL, "    ")
	b.WriteString("  </extension>\n")
	b.WriteString("</playlist>\n")
	w.Write([]byte(b.String()))
}

func writeVLCNodes(b *strings.Builder, nodes []*ListFileGrouped, trackIDs map[string]int, indent string) {
	for _, n := range nodes {
		if n.IsDir {
			b.WriteString(indent + `<vlc:node title="` + xmlEscape(n.Name) + `">` + "\n")
			writeVLCNodes(b, n.Grouped, trackIDs, indent+"  ")
			b.WriteString(indent + "</vlc:node>\n")
		} else if tid, ok := trackIDs[n.ContentURL]; ok {
			b.WriteString(fmt.Sprintf("%s<vlc:item tid=\"%d\"/>\n", indent, tid))
		}
	}
}

// ============================================================================
// 3. Podcast & Media RSS 2.0 (GET /list/rss/)
// ============================================================================

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string       `xml:"title"`
	Link        string       `xml:"link"`
	GUID        string       `xml:"guid"`
	Description string       `xml:"description,omitempty"`
	PubDate     string       `xml:"pubDate"`
	Enclosure   rssEnclosure `xml:"enclosure"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

func listRSSRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	items := handleParameters(w, r)
	base := baseExternalURL(r)

	feedItems := make([]rssItem, 0, len(items))
	for _, item := range items {
		if item.IsDir {
			continue
		}
		title := item.Name
		desc := ""
		if item.Meta != nil {
			if item.Meta.Title != "" {
				title = item.Meta.Title
			}
			desc = item.Meta.Description
		}
		ct := item.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		contentAbs := base + item.ContentURL
		feedItems = append(feedItems, rssItem{
			Title:       title,
			Link:        base + item.DetailURL,
			GUID:        contentAbs,
			Description: desc,
			PubDate:     time.Unix(item.ModDate, 0).UTC().Format(time.RFC1123Z),
			Enclosure: rssEnclosure{
				URL:    contentAbs,
				Length: item.SizeBytes,
				Type:   ct,
			},
		})
	}

	feed := rssFeed{
		Version: "2.0",
		Channel: rssChannel{
			Title:       "Silo Feed",
			Link:        base + r.URL.RequestURI(),
			Description: "Silo Storage & Retrieval RSS 2.0 Feed",
			Items:       feedItems,
		},
	}

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	_ = enc.Encode(feed)
}

// ============================================================================
// 4. OPDS 1.2 Catalog (GET /list/opds/) — KOReader, Panels, Chunky, Thorium
// ============================================================================

type opdsFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []opdsLink  `xml:"link"`
	Entries []opdsEntry `xml:"entry"`
}

type opdsLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Href string `xml:"href,attr"`
	Type string `xml:"type,attr,omitempty"`
}

type opdsEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Summary string     `xml:"summary,omitempty"`
	Links   []opdsLink `xml:"link"`
}

func listOPDSRest(w http.ResponseWriter, r *http.Request) {
	setHeader(w)
	items := handleParameters(w, r)
	base := baseExternalURL(r)

	entries := make([]opdsEntry, 0, len(items))
	for _, item := range items {
		if item.IsDir {
			continue
		}
		title := item.Name
		summary := ""
		if item.Meta != nil {
			if item.Meta.Title != "" {
				title = item.Meta.Title
			}
			summary = item.Meta.Description
		}
		ct := item.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		entries = append(entries, opdsEntry{
			ID:      base + item.DetailURL,
			Title:   title,
			Updated: time.Unix(item.ModDate, 0).UTC().Format(time.RFC3339),
			Summary: summary,
			Links: []opdsLink{
				{
					Rel:  "http://opds-spec.org/acquisition",
					Href: base + item.ContentURL,
					Type: ct,
				},
			},
		})
	}

	feed := opdsFeed{
		ID:      base + "/list/opds/",
		Title:   "Silo OPDS Catalog",
		Updated: time.Now().UTC().Format(time.RFC3339),
		Links: []opdsLink{
			{Rel: "self", Href: base + r.URL.RequestURI(), Type: "application/atom+xml;profile=opds-catalog;kind=acquisition"},
			{Rel: "start", Href: base + "/list/opds/", Type: "application/atom+xml;profile=opds-catalog;kind=acquisition"},
		},
		Entries: entries,
	}

	w.Header().Set("Content-Type", "application/atom+xml;profile=opds-catalog;kind=acquisition; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	_ = enc.Encode(feed)
}

// ============================================================================
// 5. WebDAV Read-Only Virtual Mount (/webdav/) — Infuse, Kodi, VLC, Finder
// PROPFIND is served 100% from in-memory Cache (zero backend/disk scans)
// ============================================================================

func webdavHandler(w http.ResponseWriter, r *http.Request) {
	if SETTINGS.Get("webdav") != "true" {
		http.NotFound(w, r)
		return
	}
	setHeader(w)
	w.Header().Set("DAV", "1")
	w.Header().Set("MS-Author-Via", "DAV")
	w.Header().Set("Allow", "OPTIONS, GET, HEAD, PROPFIND")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	rel := "/" + strings.Trim(strings.TrimPrefix(r.URL.Path, "/webdav"), "/")
	if rel == "//" {
		rel = "/"
	}

	switch r.Method {
	case "PROPFIND":
		handleWebDAVPropfind(w, r, rel)
	case http.MethodGet, http.MethodHead:
		f, ok := Cache.Get(rel)
		if !ok || f.IsDir {
			http.NotFound(w, r)
			return
		}
		serveFileFromStorage(w, r, f)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func handleWebDAVPropfind(w http.ResponseWriter, r *http.Request, rel string) {
	depth := r.Header.Get("Depth")
	if depth == "" {
		depth = "1"
	}

	var target *File
	if rel == "/" {
		target = &File{Name: "", RelPath: "/", IsDir: true, ModDate: time.Now().Unix()}
	} else {
		f, ok := Cache.Get(rel)
		if !ok {
			http.NotFound(w, r)
			return
		}
		target = f
	}

	var entries []*File
	entries = append(entries, target)

	if target.IsDir && depth != "0" {
		wantDirs := removeEmpty(strings.Split(rel, "/"))
		Cache.Mu.RLock()
		for _, item := range Cache.Items {
			itemDirs := removeEmpty(strings.Split(toSlashPath(item.RelPath), "/"))
			if len(itemDirs) == len(wantDirs) && equalSlice(itemDirs, wantDirs) {
				entries = append(entries, item)
			}
		}
		Cache.Mu.RUnlock()
		sort.Slice(entries[1:], func(i, j int) bool {
			return entries[1+i].Name < entries[1+j].Name
		})
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<D:multistatus xmlns:D="DAV:">` + "\n")
	for idx, item := range entries {
		var href string
		if idx == 0 && rel == "/" {
			href = "/webdav/"
		} else {
			segs := removeEmpty(strings.Split(item.relativePath(), "/"))
			for i, s := range segs {
				segs[i] = url.PathEscape(s)
			}
			href = "/webdav/" + strings.Join(segs, "/")
			if item.IsDir {
				href += "/"
			}
		}
		b.WriteString("  <D:response>\n")
		b.WriteString("    <D:href>" + xmlEscape(href) + "</D:href>\n")
		b.WriteString("    <D:propstat>\n      <D:prop>\n")
		b.WriteString("        <D:displayname>" + xmlEscape(item.Name) + "</D:displayname>\n")
		b.WriteString("        <D:getlastmodified>" + time.Unix(item.ModDate, 0).UTC().Format(http.TimeFormat) + "</D:getlastmodified>\n")
		if item.IsDir {
			b.WriteString("        <D:resourcetype><D:collection/></D:resourcetype>\n")
		} else {
			b.WriteString("        <D:resourcetype/>\n")
			b.WriteString(fmt.Sprintf("        <D:getcontentlength>%d</D:getcontentlength>\n", item.Size))
			ct := item.ContentType
			if ct == "" {
				ct = "application/octet-stream"
			}
			b.WriteString("        <D:getcontenttype>" + xmlEscape(ct) + "</D:getcontenttype>\n")
		}
		b.WriteString("      </D:prop>\n      <D:status>HTTP/1.1 200 OK</D:status>\n    </D:propstat>\n")
		b.WriteString("  </D:response>\n")
	}
	b.WriteString("</D:multistatus>\n")

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	w.Write([]byte(b.String()))
}

// ============================================================================
// 6. Outbound S3-Compatible API Subset (/s3/) — rclone, AWS CLI, Peer Silo Sync
// ListObjectsV2 is served 100% from in-memory Cache!
// ============================================================================

type s3ListOut struct {
	XMLName               xml.Name         `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name                  string           `xml:"Name"`
	Prefix                string           `xml:"Prefix"`
	Delimiter             string           `xml:"Delimiter,omitempty"`
	KeyCount              int              `xml:"KeyCount"`
	MaxKeys               int              `xml:"MaxKeys"`
	IsTruncated           bool             `xml:"IsTruncated"`
	NextContinuationToken string           `xml:"NextContinuationToken,omitempty"`
	Contents              []s3OutObject    `xml:"Contents"`
	CommonPrefixes        []s3CommonPrefix `xml:"CommonPrefixes,omitempty"`
}

type s3OutObject struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
	StorageClass string `xml:"StorageClass"`
}

type s3CommonPrefix struct {
	Prefix string `xml:"Prefix"`
}

func s3APIHandler(w http.ResponseWriter, r *http.Request) {
	if SETTINGS.Get("s3-api") != "true" {
		http.NotFound(w, r)
		return
	}
	setHeader(w)
	trimmed := strings.TrimPrefix(r.URL.Path, "/s3")
	trimmed = strings.TrimLeft(trimmed, "/")

	// Support path-style /s3/<bucket> and /s3/<bucket>/<key...>, as well as bucketless /s3/<key...>
	key := trimmed
	bucketName := "silo"
	if key != "" {
		if slash := strings.IndexByte(key, '/'); slash < 0 {
			if _, isFile := Cache.Get("/" + key); !isFile {
				bucketName = key
				key = ""
			}
		} else {
			firstSeg := key[:slash]
			rest := key[slash+1:]
			if _, isFullFile := Cache.Get("/" + key); !isFullFile {
				bucketName = firstSeg
				key = rest
			}
		}
	}

	if key == "" && r.Method == http.MethodGet {
		handleS3ListObjects(w, r, bucketName)
		return
	}
	if key == "" && r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	cacheKey := "/" + strings.TrimLeft(key, "/")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		f, ok := Cache.Get(cacheKey)
		if !ok || f.IsDir {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.ETag != "" {
			w.Header().Set("ETag", `"`+f.ETag+`"`)
		}
		serveFileFromStorage(w, r, f)
	case http.MethodPut:
		if !checkWriteAccess(w, r) {
			return
		}
		defer r.Body.Close()
		parts := removeEmpty(strings.Split(key, "/"))
		if len(parts) == 0 {
			ErrorResponse(w, "Invalid S3 key", http.StatusBadRequest)
			return
		}
		fname := cleanFilename(parts[len(parts)-1])
		dirs := parts[:len(parts)-1]
		if ActiveStorage == nil {
			ActiveStorage = initStorage()
		}
		if _, _, err := ActiveStorage.Put(r.Context(), dirs, fname, r.Body); err != nil {
			ErrorResponse(w, "Unable to store object", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		if !checkWriteAccess(w, r) {
			return
		}
		f, ok := Cache.Get(cacheKey)
		if !ok || f.IsDir {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if ActiveStorage == nil {
			ActiveStorage = initStorage()
		}
		if err := ActiveStorage.Delete(r.Context(), f); err != nil {
			ErrorResponse(w, "Unable to delete object", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func handleS3ListObjects(w http.ResponseWriter, r *http.Request, bucket string) {
	q := r.URL.Query()
	prefix := q.Get("prefix")
	delimiter := q.Get("delimiter")
	maxKeys := 1000
	if mk, err := strconv.Atoi(q.Get("max-keys")); err == nil && mk > 0 {
		maxKeys = mk
	}

	var contents []s3OutObject
	commonSet := make(map[string]bool)

	Cache.Mu.RLock()
	for _, f := range Cache.Items {
		if f.IsDir {
			continue
		}
		s3Key := strings.TrimLeft(f.relativePath(), "/")
		if prefix != "" && !strings.HasPrefix(s3Key, prefix) {
			continue
		}
		if delimiter != "" {
			rest := strings.TrimPrefix(s3Key, prefix)
			if idx := strings.Index(rest, delimiter); idx >= 0 {
				cp := prefix + rest[:idx+len(delimiter)]
				commonSet[cp] = true
				continue
			}
		}
		etag := f.ETag
		if etag == "" {
			etag = fmt.Sprintf("%x-%x", f.ModDate, f.Size)
		}
		contents = append(contents, s3OutObject{
			Key:          s3Key,
			LastModified: time.Unix(f.ModDate, 0).UTC().Format(time.RFC3339),
			ETag:         `"` + etag + `"`,
			Size:         f.Size,
			StorageClass: "STANDARD",
		})
	}
	Cache.Mu.RUnlock()

	sort.Slice(contents, func(i, j int) bool { return contents[i].Key < contents[j].Key })
	if tok := q.Get("continuation-token"); tok != "" {
		idx := sort.Search(len(contents), func(i int) bool { return contents[i].Key > tok })
		contents = contents[idx:]
	}
	truncated := false
	nextToken := ""
	if len(contents) > maxKeys {
		nextToken = contents[maxKeys-1].Key
		contents = contents[:maxKeys]
		truncated = true
	}

	var prefixes []s3CommonPrefix
	for cp := range commonSet {
		prefixes = append(prefixes, s3CommonPrefix{Prefix: cp})
	}
	sort.Slice(prefixes, func(i, j int) bool { return prefixes[i].Prefix < prefixes[j].Prefix })

	resp := s3ListOut{
		Name:                  bucket,
		Prefix:                prefix,
		Delimiter:             delimiter,
		KeyCount:              len(contents) + len(prefixes),
		MaxKeys:               maxKeys,
		IsTruncated:           truncated,
		NextContinuationToken: nextToken,
		Contents:              contents,
		CommonPrefixes:        prefixes,
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(resp)
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func equalSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func toSlashPath(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

var _ = path.Join
