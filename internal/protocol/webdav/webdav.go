package webdav

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/pathutil"
)

type Service struct {
	Cfg        *config.Settings
	Cat        catalog.Reader
	SetHeader  func(http.ResponseWriter)
	StreamFile func(http.ResponseWriter, *http.Request, *catalog.File)
}

func New(
	cfg *config.Settings,
	cat catalog.Reader,
	setHeader func(http.ResponseWriter),
	streamFile func(http.ResponseWriter, *http.Request, *catalog.File),
) *Service {
	return &Service{
		Cfg:        cfg,
		Cat:        cat,
		SetHeader:  setHeader,
		StreamFile: streamFile,
	}
}

func DecodeSubPath(r *http.Request, mountPrefix string) (string, error) {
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

func (s *Service) Handler(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Get("webdav") != "true" {
		if r.Body != nil && r.ContentLength >= 0 && r.ContentLength <= 64<<10 {
			_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
		}
		http.NotFound(w, r)
		return
	}
	if s.SetHeader != nil {
		s.SetHeader(w)
	}
	w.Header().Set("DAV", "1")
	w.Header().Set("MS-Author-Via", "DAV")
	w.Header().Set("Allow", "OPTIONS, GET, HEAD, PROPFIND")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	rel, err := DecodeSubPath(r, "/webdav")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	switch r.Method {
	case "PROPFIND":
		s.handlePropfind(w, r, rel)
	case http.MethodGet, http.MethodHead:
		f, ok := s.Cat.Get(rel)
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
		s.StreamFile(w, r, f)
	default:
		if r.Body != nil && r.ContentLength >= 0 && r.ContentLength <= 64<<10 {
			_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

type PropfindMode int

const (
	PropfindAllProp PropfindMode = iota
	PropfindPropName
	PropfindSelected
)

func ParsePropfindRequest(r *http.Request) (PropfindMode, []xml.Name, error) {
	if r.Body == nil {
		return PropfindAllProp, nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 128*1024))
	if err != nil {
		return PropfindAllProp, nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return PropfindAllProp, nil, nil
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	seenPropfind := false
	inProp := false
	propDepth := 0
	depth := 0
	mode := PropfindAllProp
	var requested []xml.Name

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return PropfindAllProp, nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if t.Name.Local != "propfind" {
					return PropfindAllProp, nil, errors.New("expected propfind root")
				}
				seenPropfind = true
				continue
			}
			if !inProp && depth == 2 && t.Name.Space == "DAV:" {
				switch t.Name.Local {
				case "propname":
					mode = PropfindPropName
				case "allprop":
					mode = PropfindAllProp
				case "prop":
					mode = PropfindSelected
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
		return PropfindAllProp, nil, errors.New("invalid propfind xml")
	}
	return mode, requested, nil
}

func (s *Service) handlePropfind(w http.ResponseWriter, r *http.Request, rel string) {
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
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	mode, requestedProps, err := ParsePropfindRequest(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	snap := s.Cat.Load()
	var target *catalog.File
	if rel == "/" {
		target = &catalog.File{Name: "", RelPath: "/", IsDir: true, ModDate: time.Now().Unix()}
	} else {
		f, ok := snap.Get(rel)
		if !ok {
			http.NotFound(w, r)
			return
		}
		target = f
	}

	var entries []*catalog.File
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
			segs := pathutil.RemoveEmpty(strings.Split(item.RelativePath(), "/"))
			for i, seg := range segs {
				segs[i] = url.PathEscape(seg)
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

func webdavPropValue(item *catalog.File, name xml.Name) (string, bool) {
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

func writeWebDAVPropstats(b *strings.Builder, item *catalog.File, mode PropfindMode, requested []xml.Name) {
	switch mode {
	case PropfindPropName:
		b.WriteString("    <D:propstat>\n      <D:prop>\n")
		b.WriteString("        <D:displayname/>\n        <D:getlastmodified/>\n        <D:creationdate/>\n        <D:resourcetype/>\n        <D:getetag/>\n        <D:getcontenttype/>\n")
		if !item.IsDir {
			b.WriteString("        <D:getcontentlength/>\n")
		}
		b.WriteString("      </D:prop>\n      <D:status>HTTP/1.1 200 OK</D:status>\n    </D:propstat>\n")
	case PropfindSelected:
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

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
