package main

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

func baseExternalURL(r *http.Request) string {
	if ext := configuredExternalURL(); ext != "" {
		return ext
	}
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
	snap := Cache.Load()
	f, ok := snap.Get(key)
	if !ok {
		return ""
	}
	sub, ok := snap.Subtitle(f)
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
	snap := Cache.Load()
	f, ok := snap.Get(key)
	if !ok || f.IsDir {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	lf := f.listFile(snap)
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

func decodeSubPath(r *http.Request, mountPrefix string) (string, error) {
	escaped := r.URL.EscapedPath()
	if escaped == "" {
		escaped = r.URL.Path
	}
	trimmed := strings.TrimPrefix(escaped, mountPrefix)
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return "/", nil
	}
	segs := strings.Split(trimmed, "/")
	for i, s := range segs {
		u, err := url.PathUnescape(s)
		if err != nil {
			return "", err
		}
		segs[i] = u
	}
	return "/" + strings.Join(segs, "/"), nil
}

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

	rel, err := decodeSubPath(r, "/webdav")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	switch r.Method {
	case "PROPFIND":
		handleWebDAVPropfind(w, r, rel)
	case http.MethodGet, http.MethodHead:
		f, ok := Cache.Get(rel)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if f.IsDir {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				w.Write([]byte("<!DOCTYPE html><html><body><h1>Collection " + xmlEscape(rel) + "</h1></body></html>"))
			}
			return
		}
		serveFileFromStorage(w, r, f)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

type propfindMode int

const (
	propfindAllProp propfindMode = iota
	propfindPropName
	propfindSelected
)

func parsePropfindRequest(r *http.Request) (propfindMode, []xml.Name, error) {
	if r.Body == nil {
		return propfindAllProp, nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 128*1024))
	if err != nil {
		return propfindAllProp, nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return propfindAllProp, nil, nil
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	seenPropfind := false
	inProp := false
	propDepth := 0
	depth := 0
	mode := propfindAllProp
	var requested []xml.Name

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return propfindAllProp, nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if t.Name.Local != "propfind" {
					return propfindAllProp, nil, errors.New("expected propfind root")
				}
				seenPropfind = true
				continue
			}
			if !inProp && depth == 2 && t.Name.Space == "DAV:" {
				switch t.Name.Local {
				case "propname":
					mode = propfindPropName
				case "allprop":
					mode = propfindAllProp
				case "prop":
					mode = propfindSelected
					inProp = true
					propDepth = depth
				}
				continue
			}
			if inProp && depth == propDepth+1 {
				requested = append(requested, t.Name)
			}
		case xml.EndElement:
			if inProp && depth == propDepth {
				inProp = false
			}
			depth--
		}
	}
	if !seenPropfind {
		return propfindAllProp, nil, errors.New("invalid propfind xml")
	}
	return mode, requested, nil
}

func handleWebDAVPropfind(w http.ResponseWriter, r *http.Request, rel string) {
	depth := strings.TrimSpace(r.Header.Get("Depth"))
	switch {
	case depth == "" || strings.EqualFold(depth, "infinity"):
		if strings.EqualFold(depth, "infinity") {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><D:error xmlns:D="DAV:"><D:propfind-finite-depth/></D:error>`))
			return
		}
		depth = "1"
	case depth == "0" || depth == "1":
		// valid
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	mode, requestedProps, err := parsePropfindRequest(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	snap := Cache.Load()
	var target *File
	if rel == "/" {
		target = &File{Name: "", RelPath: "/", IsDir: true, ModDate: time.Now().Unix()}
	} else {
		f, ok := snap.Get(rel)
		if !ok {
			http.NotFound(w, r)
			return
		}
		target = f
	}

	var entries []*File
	entries = append(entries, target)

	if target.IsDir && depth != "0" {
		entries = append(entries, snap.Children(rel)...)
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
		writeWebDAVPropstats(&b, item, mode, requestedProps)
		b.WriteString("  </D:response>\n")
	}
	b.WriteString("</D:multistatus>\n")

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	w.Write([]byte(b.String()))
}

func webdavPropValue(item *File, name xml.Name) (string, bool) {
	if name.Space != "DAV:" {
		return "", false
	}
	switch name.Local {
	case "displayname":
		return "<D:displayname>" + xmlEscape(item.Name) + "</D:displayname>", true
	case "getlastmodified":
		return "<D:getlastmodified>" + time.Unix(item.ModDate, 0).UTC().Format(http.TimeFormat) + "</D:getlastmodified>", true
	case "creationdate":
		return "<D:creationdate>" + time.Unix(item.ModDate, 0).UTC().Format(time.RFC3339) + "</D:creationdate>", true
	case "resourcetype":
		if item.IsDir {
			return "<D:resourcetype><D:collection/></D:resourcetype>", true
		}
		return "<D:resourcetype/>", true
	case "getcontentlength":
		if item.IsDir {
			return "", false
		}
		return fmt.Sprintf("<D:getcontentlength>%d</D:getcontentlength>", item.Size), true
	case "getetag":
		etag := item.ETag
		if etag == "" {
			etag = fmt.Sprintf("%x-%x", item.ModDate, item.Size)
		}
		return `<D:getetag>"` + xmlEscape(etag) + `"</D:getetag>`, true
	case "getcontenttype":
		if item.IsDir {
			return "<D:getcontenttype>httpd/unix-directory</D:getcontenttype>", true
		}
		ct := item.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		return "<D:getcontenttype>" + xmlEscape(ct) + "</D:getcontenttype>", true
	case "supportedlock":
		return "<D:supportedlock/>", true
	case "lockdiscovery":
		return "<D:lockdiscovery/>", true
	}
	return "", false
}

func writeWebDAVPropstats(b *strings.Builder, item *File, mode propfindMode, requested []xml.Name) {
	switch mode {
	case propfindPropName:
		b.WriteString("    <D:propstat>\n      <D:prop>\n")
		b.WriteString("        <D:displayname/>\n        <D:getlastmodified/>\n        <D:creationdate/>\n        <D:resourcetype/>\n        <D:getetag/>\n        <D:getcontenttype/>\n")
		if !item.IsDir {
			b.WriteString("        <D:getcontentlength/>\n")
		}
		b.WriteString("      </D:prop>\n      <D:status>HTTP/1.1 200 OK</D:status>\n    </D:propstat>\n")
	case propfindSelected:
		var found []string
		var missing []xml.Name
		for _, p := range requested {
			if val, ok := webdavPropValue(item, p); ok {
				found = append(found, val)
			} else {
				missing = append(missing, p)
			}
		}
		if len(found) > 0 || len(missing) == 0 {
			b.WriteString("    <D:propstat>\n      <D:prop>\n")
			for _, f := range found {
				b.WriteString("        " + f + "\n")
			}
			b.WriteString("      </D:prop>\n      <D:status>HTTP/1.1 200 OK</D:status>\n    </D:propstat>\n")
		}
		if len(missing) > 0 {
			b.WriteString("    <D:propstat>\n      <D:prop>\n")
			for _, idxName := range missing {
				if idxName.Space == "DAV:" || idxName.Space == "" {
					b.WriteString("        <D:" + xmlEscape(idxName.Local) + "/>\n")
				} else {
					b.WriteString(fmt.Sprintf("        <%s xmlns=%q/>\n", xmlEscape(idxName.Local), idxName.Space))
				}
			}
			b.WriteString("      </D:prop>\n      <D:status>HTTP/1.1 404 Not Found</D:status>\n    </D:propstat>\n")
		}
	default:
		allNames := []string{"displayname", "getlastmodified", "creationdate", "resourcetype", "getetag", "getcontenttype"}
		if !item.IsDir {
			allNames = append(allNames, "getcontentlength")
		}
		b.WriteString("    <D:propstat>\n      <D:prop>\n")
		for _, local := range allNames {
			if val, ok := webdavPropValue(item, xml.Name{Space: "DAV:", Local: local}); ok {
				b.WriteString("        " + val + "\n")
			}
		}
		b.WriteString("      </D:prop>\n      <D:status>HTTP/1.1 200 OK</D:status>\n    </D:propstat>\n")
	}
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

// verifyS3WriteAccess enforces readonly + optional -apikey on outbound /s3/ writes/deletes,
// accepting X-API-Key, Bearer token, OR a valid AWS Signature V4 Authorization header signed with secret=apikey.
func verifyS3WriteAccess(w http.ResponseWriter, r *http.Request) bool {
	if SETTINGS.Get("readonly") == "true" {
		ErrorResponse(w, "Server is in read-only mode", http.StatusForbidden)
		return false
	}
	apiKey := SETTINGS.Get("apikey")
	if apiKey == "" || apiKey == "not-set" {
		return true
	}
	if secretEqual(r.Header.Get("X-API-Key"), apiKey) {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") && secretEqual(strings.TrimPrefix(auth, "Bearer "), apiKey) {
		return true
	}
	if payloadHash, ok := checkIncomingSigV4(r, apiKey); ok {
		if isHexSHA256(payloadHash) && r.Body != nil {
			// The signature covers the declared hash; make the body match it.
			r.Body = &sha256VerifyingReader{rc: r.Body, h: sha256.New(), want: payloadHash}
		}
		return true
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>SignatureDoesNotMatch</Code><Message>Access Denied</Message></Error>`))
	return false
}

// sigV4MaxSkew bounds how long a captured signed request can be replayed.
const sigV4MaxSkew = 15 * time.Minute

func verifyIncomingSigV4(r *http.Request, secretKey string) bool {
	_, ok := checkIncomingSigV4(r, secretKey)
	return ok
}

func checkIncomingSigV4(r *http.Request, secretKey string) (string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") {
		return "", false
	}
	rest := strings.TrimPrefix(auth, "AWS4-HMAC-SHA256 ")
	fields := make(map[string]string)
	for _, part := range strings.Split(rest, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			fields[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	cred := fields["Credential"]
	signedHdrsStr := fields["SignedHeaders"]
	gotSig := fields["Signature"]
	if cred == "" || signedHdrsStr == "" || gotSig == "" {
		return "", false
	}
	credParts := strings.Split(cred, "/")
	if len(credParts) != 5 || credParts[4] != "aws4_request" {
		return "", false
	}
	dateStamp, region, service := credParts[1], credParts[2], credParts[3]
	amzDate := r.Header.Get("x-amz-date")
	if amzDate == "" {
		amzDate = r.Header.Get("Date")
	}
	signedAt, err := time.Parse("20060102T150405Z", amzDate)
	if err != nil || time.Since(signedAt).Abs() > sigV4MaxSkew || signedAt.Format("20060102") != dateStamp {
		return "", false
	}
	payloadHash := r.Header.Get("x-amz-content-sha256")
	if payloadHash == "" {
		payloadHash = "UNSIGNED-PAYLOAD"
	}

	canonicalURI := awsEncodePath(r.URL.Path)
	q := r.URL.Query()
	qKeys := make([]string, 0, len(q))
	for k := range q {
		qKeys = append(qKeys, k)
	}
	sort.Strings(qKeys)
	var qParts []string
	for _, k := range qKeys {
		vals := q[k]
		sort.Strings(vals)
		for _, v := range vals {
			qParts = append(qParts, awsEscape(k)+"="+awsEscape(v))
		}
	}
	canonicalQuery := strings.Join(qParts, "&")

	hdrNames := strings.Split(signedHdrsStr, ";")
	var canonHdrs strings.Builder
	for _, hn := range hdrNames {
		hn = strings.ToLower(strings.TrimSpace(hn))
		var val string
		if hn == "host" {
			val = r.Host
		} else {
			val = strings.Join(r.Header.Values(hn), ",")
		}
		val = strings.Join(strings.Fields(strings.TrimSpace(val)), " ")
		canonHdrs.WriteString(hn + ":" + val + "\n")
	}

	canonicalReq := strings.Join([]string{
		r.Method,
		canonicalURI,
		canonicalQuery,
		canonHdrs.String(),
		signedHdrsStr,
		payloadHash,
	}, "\n")

	credScope := strings.Join([]string{dateStamp, region, service, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credScope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	wantSig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
	return payloadHash, subtle.ConstantTimeCompare([]byte(strings.ToLower(gotSig)), []byte(wantSig)) == 1
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// sha256VerifyingReader fails the read at EOF when the body does not match
// the signed hash, so storage never commits a tampered upload.
type sha256VerifyingReader struct {
	rc   io.ReadCloser
	h    hash.Hash
	want string
}

func (v *sha256VerifyingReader) Read(p []byte) (int, error) {
	n, err := v.rc.Read(p)
	v.h.Write(p[:n])
	if err == io.EOF && hex.EncodeToString(v.h.Sum(nil)) != strings.ToLower(v.want) {
		return n, errors.New("x-amz-content-sha256 mismatch")
	}
	return n, err
}

func (v *sha256VerifyingReader) Close() error { return v.rc.Close() }

func s3APIHandler(w http.ResponseWriter, r *http.Request) {
	if SETTINGS.Get("s3-api") != "true" {
		http.NotFound(w, r)
		return
	}
	setHeader(w)
	decodedRel, decErr := decodeSubPath(r, "/s3")
	if decErr != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	trimmed := strings.TrimLeft(decodedRel, "/")

	// Path-style /s3/<bucket> and /s3/<bucket>/<key...>, with fallback for bucketless /s3/<file-at-root>
	snap := Cache.Load()
	key := trimmed
	bucketName := "silo"
	if key != "" {
		if slash := strings.IndexByte(key, '/'); slash < 0 {
			f, exists := snap.Get("/" + key)
			if !exists || f.IsDir {
				bucketName = key
				key = ""
			}
		} else {
			firstSeg := key[:slash]
			rest := key[slash+1:]
			f, exists := snap.Get("/" + key)
			if !exists || f.IsDir {
				bucketName = firstSeg
				key = rest
			}
		}
	}

	if key == "" && r.Method == http.MethodGet {
		handleS3ListObjects(w, r, snap, bucketName)
		return
	}
	if key == "" && r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	cacheKey := "/" + strings.TrimLeft(key, "/")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		f, ok := snap.Get(cacheKey)
		if !ok || f.IsDir {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.ETag != "" {
			w.Header().Set("ETag", `"`+f.ETag+`"`)
		}
		serveFileFromStorage(w, r, f)
	case http.MethodPut:
		if !verifyS3WriteAccess(w, r) {
			return
		}
		defer r.Body.Close()
		parts := removeEmpty(strings.Split(key, "/"))
		if len(parts) == 0 {
			ErrorResponse(w, "Invalid S3 key", http.StatusBadRequest)
			return
		}
		fname := parts[len(parts)-1]
		dirs := parts[:len(parts)-1]
		var bodyReader io.Reader = r.Body
		if strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") ||
			strings.HasPrefix(r.Header.Get("x-amz-content-sha256"), "STREAMING-") {
			bodyReader = newAWSChunkedReader(r.Body)
		}
		hasher := md5.New()
		tee := io.TeeReader(bodyReader, hasher)
		if _, _, err := activeStorage().Put(r.Context(), dirs, fname, tee); err != nil {
			ErrorResponse(w, "Unable to store object", http.StatusBadRequest)
			return
		}
		w.Header().Set("ETag", `"`+hex.EncodeToString(hasher.Sum(nil))+`"`)
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		if !verifyS3WriteAccess(w, r) {
			return
		}
		f, ok := snap.Get(cacheKey)
		if !ok || f.IsDir {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := activeStorage().Delete(r.Context(), f); err != nil {
			ErrorResponse(w, "Unable to delete object", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func handleS3ListObjects(w http.ResponseWriter, r *http.Request, snap *Snapshot, bucket string) {
	q := r.URL.Query()
	prefix := q.Get("prefix")
	delimiter := q.Get("delimiter")
	maxKeys := 1000
	if mk, err := strconv.Atoi(q.Get("max-keys")); err == nil && mk > 0 && mk < maxKeys {
		maxKeys = mk
	}

	// Objects and rolled-up CommonPrefixes form one key-ordered sequence that
	// max-keys and continuation-token page through together, as S3 does.
	type listEntry struct {
		key string
		obj *s3OutObject
	}
	var entries []listEntry
	seenPrefix := make(map[string]bool)
	for _, f := range snap.Items {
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
				if !seenPrefix[cp] {
					seenPrefix[cp] = true
					entries = append(entries, listEntry{key: cp})
				}
				continue
			}
		}
		etag := f.ETag
		if etag == "" {
			etag = fmt.Sprintf("%x-%x", f.ModDate, f.Size)
		}
		entries = append(entries, listEntry{key: s3Key, obj: &s3OutObject{
			Key:          s3Key,
			LastModified: time.Unix(f.ModDate, 0).UTC().Format(time.RFC3339),
			ETag:         `"` + etag + `"`,
			Size:         f.Size,
			StorageClass: "STANDARD",
		}})
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	if tok := q.Get("continuation-token"); tok != "" {
		idx := sort.Search(len(entries), func(i int) bool { return entries[i].key > tok })
		entries = entries[idx:]
	}
	truncated := false
	nextToken := ""
	if len(entries) > maxKeys {
		entries = entries[:maxKeys]
		nextToken = entries[maxKeys-1].key
		truncated = true
	}

	contents := []s3OutObject{}
	var prefixes []s3CommonPrefix
	for _, e := range entries {
		if e.obj != nil {
			contents = append(contents, *e.obj)
		} else {
			prefixes = append(prefixes, s3CommonPrefix{Prefix: e.key})
		}
	}

	resp := s3ListOut{
		Name:                  bucket,
		Prefix:                prefix,
		Delimiter:             delimiter,
		KeyCount:              len(entries),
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

// awsChunkedReader decodes AWS SigV4 streaming payload frames ("<hex-len>;chunk-signature=...\r\n<bytes>\r\n")
// synchronously with zero background goroutines (preventing pipe/goroutine leaks on early close or malformed input).
type awsChunkedReader struct {
	br        *bufio.Reader
	remaining int64
	needCRLF  bool
	eof       bool
}

func newAWSChunkedReader(r io.Reader) io.Reader {
	return &awsChunkedReader{br: bufio.NewReader(r)}
}

func (a *awsChunkedReader) Read(p []byte) (int, error) {
	if a.eof {
		return 0, io.EOF
	}
	for a.remaining == 0 {
		if a.needCRLF {
			if _, err := a.br.ReadString('\n'); err != nil {
				return 0, err
			}
			a.needCRLF = false
		}
		line, err := a.br.ReadString('\n')
		if err != nil {
			return 0, err
		}
		header := strings.TrimSpace(line)
		if semi := strings.IndexByte(header, ';'); semi >= 0 {
			header = strings.TrimSpace(header[:semi])
		}
		if header == "" || len(header) > 16 {
			return 0, errors.New("invalid aws-chunked header")
		}
		sz, err := strconv.ParseInt(header, 16, 64)
		if err != nil || sz < 0 {
			return 0, errors.New("invalid aws-chunked size")
		}
		if sz == 0 {
			a.eof = true
			return 0, io.EOF
		}
		a.remaining = sz
		a.needCRLF = true
	}

	toRead := int64(len(p))
	if toRead > a.remaining {
		toRead = a.remaining
	}
	n, err := a.br.Read(p[:toRead])
	a.remaining -= int64(n)
	if errors.Is(err, io.EOF) && a.remaining > 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

var _ = path.Join
