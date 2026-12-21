package server

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/protocol/dlna"
)

func (s *Server) pairedRawSubtitleURL(base string, item catalog.ListFile) string {
	if item.ContentURL == "" {
		return ""
	}
	key, err := url.PathUnescape(strings.TrimPrefix(item.ContentURL, "/content/"))
	if err != nil {
		return ""
	}
	snap := s.Cat.Load()
	f, ok := snap.Get(key)
	if !ok {
		return ""
	}
	sub, ok := snap.Subtitle(f)
	if !ok {
		return ""
	}
	return base + sub.URLFor("content")
}

func (s *Server) listM3URest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	items := s.handleParameters(w, r)
	base := s.Cfg.BaseExternalURL(r)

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
		if subURL := s.pairedRawSubtitleURL(base, item); subURL != "" {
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

func (s *Server) listXSPFRest(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	items := s.handleParameters(w, r)
	s.writeXSPFResponse(w, r, "Silo Playlist", items)
}

func (s *Server) singleVLCView(w http.ResponseWriter, r *http.Request) {
	s.SetHeader(w)
	key, err := decodeRouteKey(r, "/vlc")
	if err != nil {
		ErrorResponse(w, "Unable to parse URL", http.StatusBadRequest)
		return
	}
	snap := s.Cat.Load()
	f, ok := snap.Get(key)
	if !ok || f.IsDir {
		ErrorResponse(w, "File not found", http.StatusNotFound)
		return
	}
	lf := f.ListFile(snap)
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", f.Name+".xspf"))
	s.writeXSPFResponse(w, r, f.Name, []catalog.ListFile{lf})
}

func (s *Server) writeXSPFResponse(w http.ResponseWriter, r *http.Request, playlistTitle string, items []catalog.ListFile) {
	base := s.Cfg.BaseExternalURL(r)
	w.Header().Set("Content-Type", "application/xspf+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	trackIDByURL := make(map[string]int)
	var tracks []catalog.ListFile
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
	b.WriteString("  <title>" + dlna.XMLEscape(playlistTitle) + "</title>\n")
	b.WriteString("  <trackList>\n")
	for id, item := range tracks {
		title := item.Name
		if item.Meta != nil && item.Meta.Title != "" {
			title = item.Meta.Title
		}
		b.WriteString("    <track>\n")
		b.WriteString("      <location>" + dlna.XMLEscape(base+item.ContentURL) + "</location>\n")
		b.WriteString("      <title>" + dlna.XMLEscape(title) + "</title>\n")
		if item.Meta != nil && item.Meta.Description != "" {
			b.WriteString("      <annotation>" + dlna.XMLEscape(item.Meta.Description) + "</annotation>\n")
		}
		b.WriteString(fmt.Sprintf("      <extension application=\"http://www.videolan.org/vlc/playlist/0\">\n        <vlc:id>%d</vlc:id>\n", id))
		if subURL := s.pairedRawSubtitleURL(base, item); subURL != "" {
			b.WriteString("        <vlc:option>sub-file=" + dlna.XMLEscape(subURL) + "</vlc:option>\n")
		}
		b.WriteString("      </extension>\n")
		b.WriteString("    </track>\n")
	}
	b.WriteString("  </trackList>\n")

	grouped := catalog.ListFileToGrouped(items)
	b.WriteString("  <extension application=\"http://www.videolan.org/vlc/playlist/0\">\n")
	writeVLCNodes(&b, grouped.Grouped, trackIDByURL, "    ")
	b.WriteString("  </extension>\n")
	b.WriteString("</playlist>\n")
	w.Write([]byte(b.String()))
}

func writeVLCNodes(b *strings.Builder, nodes []*catalog.ListFileGrouped, trackIDs map[string]int, indent string) {
	for _, n := range nodes {
		if n.IsDir {
			b.WriteString(indent + `<vlc:node title="` + dlna.XMLEscape(n.Name) + `">` + "\n")
			writeVLCNodes(b, n.Grouped, trackIDs, indent+"  ")
			b.WriteString(indent + "</vlc:node>\n")
		} else if tid, ok := trackIDs[n.ContentURL]; ok {
			b.WriteString(fmt.Sprintf("%s<vlc:item tid=\"%d\"/>\n", indent, tid))
		}
	}
}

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

func (s *Server) listRSSRest(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Get("rss") == "false" {
		ErrorResponse(w, "Podcast RSS feed is disabled", http.StatusNotFound)
		return
	}
	s.SetHeader(w)
	items := s.handleParameters(w, r)
	base := s.Cfg.BaseExternalURL(r)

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

func (s *Server) listOPDSRest(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Get("opds") == "false" {
		ErrorResponse(w, "OPDS catalog is disabled", http.StatusNotFound)
		return
	}
	s.SetHeader(w)
	items := s.handleParameters(w, r)
	base := s.Cfg.BaseExternalURL(r)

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
