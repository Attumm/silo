package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ssdpMulticastAddr = "239.255.255.250:1900"
	dlnaFlagsStreaming = "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	dlnaFlagsImage     = "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=00f00000000000000000000000000000"
)

func dlnaUDN() string {
	host, _ := os.Hostname()
	raw := sha1.Sum([]byte("silo-dlna:" + host + ":" + SETTINGS.Get("host") + ":" + SETTINGS.Get("base")))
	h := hex.EncodeToString(raw[:16])
	return fmt.Sprintf("uuid:%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

func dlnaFriendlyName() string {
	name := strings.TrimSpace(SETTINGS.Get("dlna-name"))
	if name == "" || name == "not-set" {
		host, err := os.Hostname()
		if err == nil && host != "" {
			return "Silo (" + host + ")"
		}
		return "Silo Media Server"
	}
	return name
}

func listenPort() string {
	_, port, err := net.SplitHostPort(SETTINGS.Get("host"))
	if err != nil || port == "" {
		return "8000"
	}
	return port
}

func localIPForPeer(peerIP net.IP) string {
	if peerIP != nil {
		if conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: peerIP, Port: 1900}); err == nil {
			defer conn.Close()
			if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && !ua.IP.IsLoopback() {
				return ua.IP.String()
			}
		}
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
					return ipnet.IP.String()
				}
			}
		}
	}
	return "127.0.0.1"
}

// setDLNAStreamHeaders adds DLNA byte-range & transferMode headers expected by Samsung, LG, and Sony Smart TVs.
func setDLNAStreamHeaders(w http.ResponseWriter, r *http.Request, ct string) {
	if SETTINGS.Get("dlna") != "true" {
		return
	}
	isMedia := strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/")
	isImage := strings.HasPrefix(ct, "image/")
	if r.Header.Get("getcontentFeatures.dlna.org") == "1" || isMedia || isImage {
		if isImage {
			w.Header().Set("contentFeatures.dlna.org", dlnaFlagsImage)
		} else {
			w.Header().Set("contentFeatures.dlna.org", dlnaFlagsStreaming)
		}
	}
	if reqTM := r.Header.Get("transferMode.dlna.org"); reqTM != "" {
		w.Header().Set("transferMode.dlna.org", reqTM)
	} else if isMedia {
		w.Header().Set("transferMode.dlna.org", "Streaming")
	} else if isImage {
		w.Header().Set("transferMode.dlna.org", "Interactive")
	}
}

// ============================================================================
// SSDP Multicast Responder & Periodic NOTIFY Broadcaster (UDP 239.255.255.250:1900)
// ============================================================================

var ssdpSearchTargets = []string{
	"upnp:rootdevice",
	"urn:schemas-upnp-org:device:MediaServer:1",
	"urn:schemas-upnp-org:service:ContentDirectory:1",
	"urn:schemas-upnp-org:service:ConnectionManager:1",
}

func startDLNASSDP(ctx context.Context) {
	if SETTINGS.Get("dlna") != "true" {
		return
	}
	maddr, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		log.Printf("dlna: resolve multicast addr failed: %v", err)
		return
	}

	conn, err := net.ListenMulticastUDP("udp4", nil, maddr)
	if err != nil {
		log.Printf("dlna: listen multicast %s failed (SSDP discovery inactive, HTTP DLNA still active): %v", ssdpMulticastAddr, err)
		return
	}
	_ = conn.SetReadBuffer(65536)

	udn := dlnaUDN()
	port := listenPort()
	fmt.Printf("DLNA/UPnP enabled: %q (%s)\n", dlnaFriendlyName(), udn)

	// Broadcast initial NOTIFY ssdp:alive and repeat periodically for Samsung/LG TVs
	go func() {
		sendSSDPNotify("ssdp:alive", udn, port)
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				sendSSDPNotify("ssdp:byebye", udn, port)
				_ = conn.Close()
				return
			case <-ticker.C:
				sendSSDPNotify("ssdp:alive", udn, port)
			}
		}
	}()

	buf := make([]byte, 4096)
	for {
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				continue
			}
		}
		pkt := string(buf[:n])
		if !strings.HasPrefix(pkt, "M-SEARCH * HTTP/1.1") {
			continue
		}
		st := extractSSDPHeader(pkt, "ST")
		if st == "" {
			continue
		}
		targets := matchSSDPTargets(st, udn)
		if len(targets) == 0 {
			continue
		}
		ip := localIPForPeer(src.IP)
		loc := fmt.Sprintf("http://%s:%s/dlna/device.xml", ip, port)
		go replySSDPSearch(src, loc, udn, targets)
	}
}

func extractSSDPHeader(pkt, name string) string {
	prefix := strings.ToLower(name) + ":"
	for _, line := range strings.Split(pkt, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), prefix) {
			return strings.TrimSpace(line[len(prefix):])
		}
	}
	return ""
}

func matchSSDPTargets(st, udn string) []string {
	if strings.EqualFold(st, "ssdp:all") {
		return append([]string{udn}, ssdpSearchTargets...)
	}
	if strings.EqualFold(st, udn) {
		return []string{udn}
	}
	for _, t := range ssdpSearchTargets {
		if strings.EqualFold(st, t) {
			return []string{t}
		}
	}
	return nil
}

func usnFor(udn, target string) string {
	if target == udn {
		return udn
	}
	return udn + "::" + target
}

func replySSDPSearch(dst *net.UDPAddr, location, udn string, targets []string) {
	uconn, err := net.DialUDP("udp4", nil, dst)
	if err != nil {
		return
	}
	defer uconn.Close()

	now := time.Now().UTC().Format(http.TimeFormat)
	for _, st := range targets {
		msg := strings.Join([]string{
			"HTTP/1.1 200 OK",
			"CACHE-CONTROL: max-age=1800",
			"DATE: " + now,
			"EXT:",
			"LOCATION: " + location,
			"SERVER: Linux/5.0 UPnP/1.0 Silo/1.0",
			"ST: " + st,
			"USN: " + usnFor(udn, st),
			"", "",
		}, "\r\n")
		_, _ = uconn.Write([]byte(msg))
	}
}

func sendSSDPNotify(nts, udn, port string) {
	dst, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		return
	}
	uconn, err := net.DialUDP("udp4", nil, dst)
	if err != nil {
		return
	}
	defer uconn.Close()

	ip := localIPForPeer(nil)
	loc := fmt.Sprintf("http://%s:%s/dlna/device.xml", ip, port)
	allTargets := append([]string{udn}, ssdpSearchTargets...)
	for _, nt := range allTargets {
		lines := []string{
			"NOTIFY * HTTP/1.1",
			"HOST: " + ssdpMulticastAddr,
			"NT: " + nt,
			"NTS: " + nts,
			"USN: " + usnFor(udn, nt),
		}
		if nts == "ssdp:alive" {
			lines = append(lines,
				"CACHE-CONTROL: max-age=1800",
				"LOCATION: "+loc,
				"SERVER: Linux/5.0 UPnP/1.0 Silo/1.0",
			)
		}
		lines = append(lines, "", "")
		_, _ = uconn.Write([]byte(strings.Join(lines, "\r\n")))
	}
}

// ============================================================================
// UPnP Device XML, SCPDs, GENA Event Stub & SOAP ContentDirectory over Cache
// ============================================================================

func dlnaHandler(w http.ResponseWriter, r *http.Request) {
	if SETTINGS.Get("dlna") != "true" {
		http.NotFound(w, r)
		return
	}
	setHeader(w)
	switch r.URL.Path {
	case "/dlna/device.xml", "/dlna", "/dlna/":
		dlnaDeviceXML(w, r)
	case "/dlna/scpd/contentdirectory.xml":
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(contentDirectorySCPD))
	case "/dlna/scpd/connectionmanager.xml":
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(connectionManagerSCPD))
	case "/dlna/control/contentdirectory":
		dlnaContentDirectoryControl(w, r)
	case "/dlna/control/connectionmanager":
		dlnaConnectionManagerControl(w, r)
	case "/dlna/event/contentdirectory", "/dlna/event/connectionmanager":
		// GENA SUBSCRIBE / UNSUBSCRIBE stub so Samsung/Sony Smart TVs stay happy
		if r.Method == "SUBSCRIBE" {
			w.Header().Set("SID", dlnaUDN()+"-sub")
			w.Header().Set("TIMEOUT", "Second-1800")
		}
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func dlnaDeviceXML(w http.ResponseWriter, r *http.Request) {
	udn := dlnaUDN()
	name := xmlEscape(dlnaFriendlyName())
	base := baseExternalURL(r)

	body := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:dlna="urn:schemas-dlna-org:device-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <URLBase>%s</URLBase>
  <device>
    <deviceType>urn:schemas-upnp-org:device:MediaServer:1</deviceType>
    <friendlyName>%s</friendlyName>
    <manufacturer>Attumm</manufacturer>
    <modelName>Silo Media Server</modelName>
    <modelNumber>1.0</modelNumber>
    <UDN>%s</UDN>
    <dlna:X_DLNADOC xmlns:dlna="urn:schemas-dlna-org:device-1-0">DMS-1.50</dlna:X_DLNADOC>
    <serviceList>
      <service>
        <serviceType>urn:schemas-upnp-org:service:ContentDirectory:1</serviceType>
        <serviceId>urn:upnp-org:serviceId:ContentDirectory</serviceId>
        <SCPDURL>/dlna/scpd/contentdirectory.xml</SCPDURL>
        <controlURL>/dlna/control/contentdirectory</controlURL>
        <eventSubURL>/dlna/event/contentdirectory</eventSubURL>
      </service>
      <service>
        <serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType>
        <serviceId>urn:upnp-org:serviceId:ConnectionManager</serviceId>
        <SCPDURL>/dlna/scpd/connectionmanager.xml</SCPDURL>
        <controlURL>/dlna/control/connectionmanager</controlURL>
        <eventSubURL>/dlna/event/connectionmanager</eventSubURL>
      </service>
    </serviceList>
  </device>
</root>`, xmlEscape(base), name, xmlEscape(udn))

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(body))
}

var soapTagRe = map[string]*regexp.Regexp{
	"ObjectID":       regexp.MustCompile(`(?s)<(?:\w+:)?ObjectID[^>]*>(.*?)</(?:\w+:)?ObjectID>`),
	"BrowseFlag":     regexp.MustCompile(`(?s)<(?:\w+:)?BrowseFlag[^>]*>(.*?)</(?:\w+:)?BrowseFlag>`),
	"StartingIndex":  regexp.MustCompile(`(?s)<(?:\w+:)?StartingIndex[^>]*>(.*?)</(?:\w+:)?StartingIndex>`),
	"RequestedCount": regexp.MustCompile(`(?s)<(?:\w+:)?RequestedCount[^>]*>(.*?)</(?:\w+:)?RequestedCount>`),
	"SearchCriteria": regexp.MustCompile(`(?s)<(?:\w+:)?SearchCriteria[^>]*>(.*?)</(?:\w+:)?SearchCriteria>`),
}

func extractSOAPParam(body, name string) string {
	re, ok := soapTagRe[name]
	if !ok {
		return ""
	}
	m := re.FindStringSubmatch(body)
	if len(m) < 2 {
		return ""
	}
	var unescaped string
	if err := xml.Unmarshal([]byte("<v>"+m[1]+"</v>"), &unescaped); err == nil {
		return strings.TrimSpace(unescaped)
	}
	return strings.TrimSpace(m[1])
}

func dlnaConnectionManagerControl(w http.ResponseWriter, r *http.Request) {
	action := r.Header.Get("SOAPAction")
	var inner string
	switch {
	case strings.Contains(action, "GetCurrentConnectionIDs"):
		inner = `<u:GetCurrentConnectionIDsResponse xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1"><ConnectionIDs>0</ConnectionIDs></u:GetCurrentConnectionIDsResponse>`
	case strings.Contains(action, "GetCurrentConnectionInfo"):
		inner = `<u:GetCurrentConnectionInfoResponse xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1"><RcsID>-1</RcsID><AVTransportID>-1</AVTransportID><ProtocolInfo></ProtocolInfo><PeerConnectionManager></PeerConnectionManager><PeerConnectionID>-1</PeerConnectionID><Direction>Output</Direction><Status>OK</Status></u:GetCurrentConnectionInfoResponse>`
	default:
		sources := strings.Join([]string{
			"http-get:*:video/mp4:*",
			"http-get:*:video/x-matroska:*",
			"http-get:*:video/webm:*",
			"http-get:*:video/x-msvideo:*",
			"http-get:*:video/quicktime:*",
			"http-get:*:audio/mpeg:*",
			"http-get:*:audio/flac:*",
			"http-get:*:audio/mp4:*",
			"http-get:*:audio/ogg:*",
			"http-get:*:image/jpeg:*",
			"http-get:*:image/png:*",
			"http-get:*:image/webp:*",
		}, ",")
		inner = `<u:GetProtocolInfoResponse xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1"><Source>` + sources + `</Source><Sink></Sink></u:GetProtocolInfoResponse>`
	}
	writeSOAPEnvelope(w, inner)
}

func dlnaContentDirectoryControl(w http.ResponseWriter, r *http.Request) {
	rawBytes, _ := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	r.Body.Close()
	raw := string(rawBytes)
	action := r.Header.Get("SOAPAction")

	updateID := Cache.LastCycleSec()
	if updateID <= 0 {
		updateID = 1
	}

	switch {
	case strings.Contains(action, "GetSearchCapabilities") || strings.Contains(raw, "GetSearchCapabilities"):
		writeSOAPEnvelope(w, `<u:GetSearchCapabilitiesResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><SearchCaps>dc:title,upnp:class</SearchCaps></u:GetSearchCapabilitiesResponse>`)
	case strings.Contains(action, "GetSortCapabilities") || strings.Contains(raw, "GetSortCapabilities"):
		writeSOAPEnvelope(w, `<u:GetSortCapabilitiesResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><SortCaps>dc:title,dc:date</SortCaps></u:GetSortCapabilitiesResponse>`)
	case strings.Contains(action, "GetSystemUpdateID") || strings.Contains(raw, "GetSystemUpdateID"):
		writeSOAPEnvelope(w, fmt.Sprintf(`<u:GetSystemUpdateIDResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Id>%d</Id></u:GetSystemUpdateIDResponse>`, updateID))
	case strings.Contains(action, "Search") || strings.Contains(raw, ":Search"):
		dlnaHandleSearch(w, r, raw, updateID)
	default:
		dlnaHandleBrowse(w, r, raw, updateID)
	}
}

func dlnaObjectID(f *File) string {
	if f.IsDir {
		return "dir:" + f.relativePath()
	}
	return "item:" + f.relativePath()
}

func dlnaParentID(relPath string) string {
	parent := path.Dir(strings.TrimRight(relPath, "/"))
	if parent == "/" || parent == "." || parent == "" {
		return "0"
	}
	return "dir:" + parent
}

func upnpClassFor(f *File) (string, bool) {
	if f.IsDir {
		return "object.container.storageFolder", true
	}
	ct := strings.ToLower(f.ContentType)
	switch {
	case strings.HasPrefix(ct, "video/"):
		return "object.item.videoItem", true
	case strings.HasPrefix(ct, "audio/"):
		return "object.item.audioItem.musicTrack", true
	case strings.HasPrefix(ct, "image/"):
		return "object.item.imageItem.photo", true
	default:
		return "", false
	}
}

func dlnaDirectChildren(dirRel string) []*File {
	wantDirs := removeEmpty(strings.Split(dirRel, "/"))
	var out []*File
	Cache.Mu.RLock()
	for _, item := range Cache.Items {
		itemDirs := removeEmpty(strings.Split(toSlashPath(item.RelPath), "/"))
		if len(itemDirs) != len(wantDirs) || !equalSlice(itemDirs, wantDirs) {
			continue
		}
		if _, ok := upnpClassFor(item); ok {
			out = append(out, item)
		}
	}
	Cache.Mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func dlnaHandleBrowse(w http.ResponseWriter, r *http.Request, raw string, updateID int) {
	objectID := extractSOAPParam(raw, "ObjectID")
	if objectID == "" {
		objectID = "0"
	}
	browseFlag := extractSOAPParam(raw, "BrowseFlag")
	startIdx, _ := strconv.Atoi(extractSOAPParam(raw, "StartingIndex"))
	reqCount, _ := strconv.Atoi(extractSOAPParam(raw, "RequestedCount"))

	base := baseExternalURL(r)

	if strings.EqualFold(browseFlag, "BrowseMetadata") {
		didl, ok := buildBrowseMetadataDIDL(base, objectID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := fmt.Sprintf(
			`<u:BrowseResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Result>%s</Result><NumberReturned>1</NumberReturned><TotalMatches>1</TotalMatches><UpdateID>%d</UpdateID></u:BrowseResponse>`,
			xmlEscape(didl), updateID,
		)
		writeSOAPEnvelope(w, resp)
		return
	}

	// BrowseDirectChildren
	var dirRel string
	if objectID == "0" {
		dirRel = "/"
	} else if strings.HasPrefix(objectID, "dir:") {
		dirRel = strings.TrimPrefix(objectID, "dir:")
	} else {
		dirRel = "/" + strings.TrimLeft(objectID, "/")
	}

	children := dlnaDirectChildren(dirRel)
	total := len(children)
	if startIdx < 0 {
		startIdx = 0
	}
	if startIdx > total {
		startIdx = total
	}
	endIdx := total
	if reqCount > 0 && startIdx+reqCount < endIdx {
		endIdx = startIdx + reqCount
	}
	page := children[startIdx:endIdx]

	didl := buildDIDLList(base, page)
	resp := fmt.Sprintf(
		`<u:BrowseResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>%d</TotalMatches><UpdateID>%d</UpdateID></u:BrowseResponse>`,
		xmlEscape(didl), len(page), total, updateID,
	)
	writeSOAPEnvelope(w, resp)
}

func dlnaHandleSearch(w http.ResponseWriter, r *http.Request, raw string, updateID int) {
	criteria := strings.ToLower(extractSOAPParam(raw, "SearchCriteria"))
	startIdx, _ := strconv.Atoi(extractSOAPParam(raw, "StartingIndex"))
	reqCount, _ := strconv.Atoi(extractSOAPParam(raw, "RequestedCount"))

	var matched []*File
	Cache.Mu.RLock()
	for _, f := range Cache.Items {
		if f.IsDir {
			continue
		}
		cls, ok := upnpClassFor(f)
		if !ok {
			continue
		}
		if strings.Contains(criteria, "videoitem") && !strings.Contains(cls, "videoItem") {
			continue
		}
		if strings.Contains(criteria, "audioitem") && !strings.Contains(cls, "audioItem") {
			continue
		}
		if strings.Contains(criteria, "imageitem") && !strings.Contains(cls, "imageItem") {
			continue
		}
		matched = append(matched, f)
	}
	Cache.Mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool { return matched[i].Name < matched[j].Name })
	total := len(matched)
	if startIdx > total {
		startIdx = total
	}
	endIdx := total
	if reqCount > 0 && startIdx+reqCount < endIdx {
		endIdx = startIdx + reqCount
	}
	page := matched[startIdx:endIdx]
	didl := buildDIDLList(baseExternalURL(r), page)
	resp := fmt.Sprintf(
		`<u:SearchResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>%d</TotalMatches><UpdateID>%d</UpdateID></u:SearchResponse>`,
		xmlEscape(didl), len(page), total, updateID,
	)
	writeSOAPEnvelope(w, resp)
}

func buildBrowseMetadataDIDL(base, objectID string) (string, bool) {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:sec="http://www.sec.co.kr/">`)
	if objectID == "0" {
		cnt := len(dlnaDirectChildren("/"))
		b.WriteString(fmt.Sprintf(`<container id="0" parentID="-1" restricted="1" searchable="1" childCount="%d"><dc:title>%s</dc:title><upnp:class>object.container.storageFolder</upnp:class></container>`, cnt, xmlEscape(dlnaFriendlyName())))
		b.WriteString(`</DIDL-Lite>`)
		return b.String(), true
	}
	key := strings.TrimPrefix(strings.TrimPrefix(objectID, "dir:"), "item:")
	f, ok := Cache.Get(key)
	if !ok {
		return "", false
	}
	writeDIDLEntry(&b, base, f)
	b.WriteString(`</DIDL-Lite>`)
	return b.String(), true
}

func buildDIDLList(base string, items []*File) string {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:sec="http://www.sec.co.kr/">`)
	for _, f := range items {
		writeDIDLEntry(&b, base, f)
	}
	b.WriteString(`</DIDL-Lite>`)
	return b.String()
}

func writeDIDLEntry(b *strings.Builder, base string, f *File) {
	rel := f.relativePath()
	parentID := dlnaParentID(rel)
	id := dlnaObjectID(f)
	title := f.Name
	if f.Meta != nil && f.Meta.Title != "" {
		title = f.Meta.Title
	}
	if f.IsDir {
		childCnt := len(dlnaDirectChildren(rel))
		b.WriteString(fmt.Sprintf(
			`<container id="%s" parentID="%s" restricted="1" searchable="1" childCount="%d"><dc:title>%s</dc:title><upnp:class>object.container.storageFolder</upnp:class></container>`,
			xmlEscape(id), xmlEscape(parentID), childCnt, xmlEscape(title),
		))
		return
	}

	cls, ok := upnpClassFor(f)
	if !ok {
		return
	}
	ct := f.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	flags := dlnaFlagsStreaming
	if strings.HasPrefix(ct, "image/") {
		flags = dlnaFlagsImage
	}
	contentURL := base + f.urlFor("content")
	dateStr := time.Unix(f.ModDate, 0).UTC().Format("2006-01-02")

	b.WriteString(fmt.Sprintf(`<item id="%s" parentID="%s" restricted="1">`, xmlEscape(id), xmlEscape(parentID)))
	b.WriteString(`<dc:title>` + xmlEscape(title) + `</dc:title>`)
	b.WriteString(`<dc:date>` + dateStr + `</dc:date>`)
	b.WriteString(`<upnp:class>` + cls + `</upnp:class>`)
	b.WriteString(fmt.Sprintf(`<res size="%d" protocolInfo="http-get:*:%s:%s">%s</res>`, f.Size, xmlEscape(ct), flags, xmlEscape(contentURL)))

	// Attach external subtitles for both Samsung TVs (<sec:CaptionInfoEx>) and LG/Sony/VLC (<res text/srt>)
	if sub, hasSub := findPairedSubtitle(Cache, *f); hasSub {
		subURL := base + sub.urlFor("content")
		b.WriteString(`<sec:CaptionInfoEx sec:type="srt">` + xmlEscape(subURL) + `</sec:CaptionInfoEx>`)
		b.WriteString(`<sec:CaptionInfo sec:type="srt">` + xmlEscape(subURL) + `</sec:CaptionInfo>`)
		b.WriteString(fmt.Sprintf(`<res protocolInfo="http-get:*:text/srt:*">%s</res>`, xmlEscape(subURL)))
	}
	b.WriteString(`</item>`)
}

func writeSOAPEnvelope(w http.ResponseWriter, bodyInner string) {
	env := `<?xml version="1.0" encoding="utf-8"?>` +
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">` +
		`<s:Body>` + bodyInner + `</s:Body></s:Envelope>`
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("EXT", "")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(env))
}

const contentDirectorySCPD = `<?xml version="1.0" encoding="utf-8"?>
<scpd xmlns="urn:schemas-upnp-org:service-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <actionList>
    <action>
      <name>Browse</name>
      <argumentList>
        <argument><name>ObjectID</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_ObjectID</relatedStateVariable></argument>
        <argument><name>BrowseFlag</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_BrowseFlag</relatedStateVariable></argument>
        <argument><name>Filter</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_Filter</relatedStateVariable></argument>
        <argument><name>StartingIndex</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_Index</relatedStateVariable></argument>
        <argument><name>RequestedCount</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_Count</relatedStateVariable></argument>
        <argument><name>SortCriteria</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_SortCriteria</relatedStateVariable></argument>
        <argument><name>Result</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Result</relatedStateVariable></argument>
        <argument><name>NumberReturned</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Count</relatedStateVariable></argument>
        <argument><name>TotalMatches</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Count</relatedStateVariable></argument>
        <argument><name>UpdateID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_UpdateID</relatedStateVariable></argument>
      </argumentList>
    </action>
    <action>
      <name>GetSearchCapabilities</name>
      <argumentList><argument><name>SearchCaps</name><direction>out</direction><relatedStateVariable>SearchCapabilities</relatedStateVariable></argument></argumentList>
    </action>
    <action>
      <name>GetSortCapabilities</name>
      <argumentList><argument><name>SortCaps</name><direction>out</direction><relatedStateVariable>SortCapabilities</relatedStateVariable></argument></argumentList>
    </action>
    <action>
      <name>GetSystemUpdateID</name>
      <argumentList><argument><name>Id</name><direction>out</direction><relatedStateVariable>SystemUpdateID</relatedStateVariable></argument></argumentList>
    </action>
  </actionList>
  <serviceStateTable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_ObjectID</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_Result</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_BrowseFlag</name><dataType>string</dataType><allowedValueList><allowedValue>BrowseMetadata</allowedValue><allowedValue>BrowseDirectChildren</allowedValue></allowedValueList></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_Filter</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_SortCriteria</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_Index</name><dataType>ui4</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_Count</name><dataType>ui4</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_UpdateID</name><dataType>ui4</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>SearchCapabilities</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>SortCapabilities</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="yes"><name>SystemUpdateID</name><dataType>ui4</dataType></stateVariable>
  </serviceStateTable>
</scpd>`

const connectionManagerSCPD = `<?xml version="1.0" encoding="utf-8"?>
<scpd xmlns="urn:schemas-upnp-org:service-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <actionList>
    <action>
      <name>GetProtocolInfo</name>
      <argumentList>
        <argument><name>Source</name><direction>out</direction><relatedStateVariable>SourceProtocolInfo</relatedStateVariable></argument>
        <argument><name>Sink</name><direction>out</direction><relatedStateVariable>SinkProtocolInfo</relatedStateVariable></argument>
      </argumentList>
    </action>
    <action>
      <name>GetCurrentConnectionIDs</name>
      <argumentList><argument><name>ConnectionIDs</name><direction>out</direction><relatedStateVariable>CurrentConnectionIDs</relatedStateVariable></argument></argumentList>
    </action>
    <action>
      <name>GetCurrentConnectionInfo</name>
      <argumentList>
        <argument><name>ConnectionID</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_ConnectionID</relatedStateVariable></argument>
        <argument><name>RcsID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_RcsID</relatedStateVariable></argument>
        <argument><name>AVTransportID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_AVTransportID</relatedStateVariable></argument>
        <argument><name>ProtocolInfo</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ProtocolInfo</relatedStateVariable></argument>
        <argument><name>PeerConnectionManager</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ConnectionManager</relatedStateVariable></argument>
        <argument><name>PeerConnectionID</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ConnectionID</relatedStateVariable></argument>
        <argument><name>Direction</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_Direction</relatedStateVariable></argument>
        <argument><name>Status</name><direction>out</direction><relatedStateVariable>A_ARG_TYPE_ConnectionStatus</relatedStateVariable></argument>
      </argumentList>
    </action>
  </actionList>
  <serviceStateTable>
    <stateVariable sendEvents="yes"><name>SourceProtocolInfo</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="yes"><name>SinkProtocolInfo</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="yes"><name>CurrentConnectionIDs</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_ConnectionStatus</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_ConnectionManager</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_Direction</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_ProtocolInfo</name><dataType>string</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_ConnectionID</name><dataType>i4</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_AVTransportID</name><dataType>i4</dataType></stateVariable>
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_RcsID</name><dataType>i4</dataType></stateVariable>
  </serviceStateTable>
</scpd>`
