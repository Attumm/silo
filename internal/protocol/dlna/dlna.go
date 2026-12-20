package dlna

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
)

const (
	ssdpMulticastAddr  = "239.255.255.250:1900"
	dlnaFlagsStreaming = "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	dlnaFlagsImage     = "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=00f00000000000000000000000000000"
)

type Service struct {
	Cfg       *config.Settings
	Cat       catalog.Reader
	SetHeader func(http.ResponseWriter)
}

func New(cfg *config.Settings, cat catalog.Reader, setHeader func(http.ResponseWriter)) *Service {
	return &Service{
		Cfg:       cfg,
		Cat:       cat,
		SetHeader: setHeader,
	}
}

func (s *Service) UDN() string {
	host, _ := os.Hostname()
	raw := sha1.Sum([]byte("silo-dlna:" + host + ":" + s.Cfg.Get("host") + ":" + s.Cfg.Get("base")))
	h := hex.EncodeToString(raw[:16])
	return fmt.Sprintf("uuid:%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

func (s *Service) FriendlyName() string {
	name := strings.TrimSpace(s.Cfg.Get("dlna-name"))
	if name == "" || name == "not-set" {
		host, err := os.Hostname()
		if err == nil && host != "" {
			return "Silo (" + host + ")"
		}
		return "Silo Media Server"
	}
	return name
}

func LocalIPForPeer(peerIP net.IP) string {
	if peerIP != nil {
		if conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: peerIP, Port: 1900}); err == nil {
			defer conn.Close()
			if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && !ua.IP.IsLoopback() {
				return ua.IP.String()
			}
		}
	}
	for _, iface := range MulticastIPv4Interfaces() {
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
				return ipnet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}

func MulticastIPv4Interfaces() []net.Interface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.Interface
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		hasV4 := false
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
				hasV4 = true
				break
			}
		}
		if hasV4 {
			out = append(out, iface)
		}
	}
	return out
}

func dlnaFeaturesForFile(f *catalog.File, ct string) string {
	baseFlags := dlnaFlagsStreaming
	if strings.HasPrefix(ct, "image/") {
		baseFlags = dlnaFlagsImage
	}
	prof := ""
	if f != nil {
		if f.Meta != nil && f.Meta.DLNAProfile != "" {
			prof = f.Meta.DLNAProfile
		} else {
			prof = catalog.InferDLNAProfile(filepath.Ext(f.Name), "", "", 0, 0)
		}
	}
	if prof != "" {
		return "DLNA.ORG_PN=" + prof + ";" + baseFlags
	}
	return baseFlags
}

func formatDLNADuration(sec float64) string {
	if sec <= 0 {
		return ""
	}
	totalMs := int64(math.Round(sec * 1000))
	h := totalMs / 3600000
	rem := totalMs % 3600000
	m := rem / 60000
	rem %= 60000
	secPart := rem / 1000
	ms := rem % 1000
	return fmt.Sprintf("%d:%02d:%02d.%03d", h, m, secPart, ms)
}

func (s *Service) SetStreamHeaders(w http.ResponseWriter, r *http.Request, file *catalog.File, ct string) {
	if s.Cfg.Get("dlna") != "true" {
		return
	}
	isMedia := strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/")
	isImage := strings.HasPrefix(ct, "image/")
	if r.Header.Get("getcontentFeatures.dlna.org") == "1" || isMedia || isImage {
		w.Header().Set("contentFeatures.dlna.org", dlnaFeaturesForFile(file, ct))
	}
	if reqTM := r.Header.Get("transferMode.dlna.org"); reqTM != "" {
		w.Header().Set("transferMode.dlna.org", reqTM)
	} else if isMedia {
		w.Header().Set("transferMode.dlna.org", "Streaming")
	} else if isImage {
		w.Header().Set("transferMode.dlna.org", "Interactive")
	}
	if tsReq := r.Header.Get("TimeSeekRange.dlna.org"); tsReq != "" && file != nil && file.Meta != nil && file.Meta.DurationSec > 0 {
		dur := formatDLNADuration(file.Meta.DurationSec)
		startNPT := "0.000"
		if idx := strings.Index(strings.ToLower(tsReq), "npt="); idx >= 0 {
			val := strings.TrimSpace(tsReq[idx+4:])
			if dash := strings.IndexByte(val, '-'); dash > 0 {
				startNPT = strings.TrimSpace(val[:dash])
			}
		}
		endByte := int64(0)
		if file.Size > 0 {
			endByte = file.Size - 1
		}
		w.Header().Set("TimeSeekRange.dlna.org", fmt.Sprintf("npt=%s-%s/%s bytes=0-%d/%d", startNPT, dur, dur, endByte, file.Size))
	}
	if r.Header.Get("getCaptionInfo.sec") == "1" && file != nil {
		if sub, hasSub := s.Cat.Load().Subtitle(file); hasSub {
			w.Header().Set("CaptionInfo.sec", s.Cfg.BaseExternalURL(r)+sub.URLFor("content"))
		}
	}
}

var ssdpSearchTargets = []string{
	"upnp:rootdevice",
	"urn:schemas-upnp-org:device:MediaServer:1",
	"urn:schemas-upnp-org:service:ContentDirectory:1",
	"urn:schemas-upnp-org:service:ConnectionManager:1",
}

func (s *Service) StartSSDP(ctx context.Context) {
	_, _ = s.StartSSDPWithDone(ctx)
}

func (s *Service) StartSSDPWithDone(ctx context.Context) (<-chan struct{}, bool) {
	done := make(chan struct{})
	if s.Cfg.Get("dlna") != "true" {
		close(done)
		return done, false
	}
	maddr, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		log.Printf("dlna: resolve multicast addr failed: %v", err)
		close(done)
		return done, false
	}

	udn := s.UDN()
	port := s.Cfg.ListenPort()
	ifaces := MulticastIPv4Interfaces()

	var conns []*net.UDPConn
	if len(ifaces) > 0 {
		for i := range ifaces {
			ifc := ifaces[i]
			c, err := net.ListenMulticastUDP("udp4", &ifc, maddr)
			if err == nil {
				_ = c.SetReadBuffer(65536)
				conns = append(conns, c)
			}
		}
	}
	if len(conns) == 0 {
		c, err := net.ListenMulticastUDP("udp4", nil, maddr)
		if err != nil {
			log.Printf("dlna: listen multicast %s failed (HTTP DLNA still active): %v", ssdpMulticastAddr, err)
			close(done)
			return done, false
		}
		_ = c.SetReadBuffer(65536)
		conns = append(conns, c)
	}

	fmt.Printf("DLNA/UPnP enabled: %q (%s) on %d multicast interface(s)\n", s.FriendlyName(), udn, len(conns))

	go func() {
		defer close(done)
		s.sendSSDPNotify("ssdp:alive", udn, port)
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				s.sendSSDPNotify("ssdp:byebye", udn, port)
				for _, c := range conns {
					_ = c.Close()
				}
				return
			case <-ticker.C:
				s.sendSSDPNotify("ssdp:alive", udn, port)
			}
		}
	}()

	for _, c := range conns {
		go s.ServeSSDPConn(ctx, c, udn, port)
	}
	return done, true
}

func (s *Service) ServeSSDPConn(ctx context.Context, conn *net.UDPConn, udn, port string) {
	buf := make([]byte, 4096)
	for {
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				return
			}
		}
		pkt := string(buf[:n])
		if !strings.HasPrefix(pkt, "M-SEARCH * HTTP/1.1") {
			continue
		}
		st := ExtractSSDPHeader(pkt, "ST")
		if st == "" {
			continue
		}
		targets := MatchSSDPTargets(st, udn)
		if len(targets) == 0 {
			continue
		}
		loc := s.AdvertiseDeviceLocation(src.IP, port)
		go ReplySSDPSearch(src, loc, udn, targets)
	}
}

func (s *Service) AdvertiseDeviceLocation(peerIP net.IP, port string) string {
	if ext := s.Cfg.ConfiguredExternalURL(); ext != "" {
		return ext + "/dlna/device.xml"
	}
	return fmt.Sprintf("http://%s:%s/dlna/device.xml", LocalIPForPeer(peerIP), port)
}

func ExtractSSDPHeader(pkt, name string) string {
	prefix := strings.ToLower(name) + ":"
	for _, line := range strings.Split(pkt, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), prefix) {
			return strings.TrimSpace(line[len(prefix):])
		}
	}
	return ""
}

func MatchSSDPTargets(st, udn string) []string {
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

func USNFor(udn, target string) string {
	if target == udn {
		return udn
	}
	return udn + "::" + target
}

func ReplySSDPSearch(dst *net.UDPAddr, location, udn string, targets []string) {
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
			"SERVER: Linux/5.0 UPnP/1.1 Silo/1.0",
			"ST: " + st,
			"USN: " + USNFor(udn, st),
			"", "",
		}, "\r\n")
		_, _ = uconn.Write([]byte(msg))
	}
}

func (s *Service) sendSSDPNotify(nts, udn, port string) {
	dst, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		return
	}
	uconn, err := net.DialUDP("udp4", nil, dst)
	if err != nil {
		return
	}
	defer uconn.Close()

	loc := s.AdvertiseDeviceLocation(nil, port)
	allTargets := append([]string{udn}, ssdpSearchTargets...)
	for _, nt := range allTargets {
		lines := []string{
			"NOTIFY * HTTP/1.1",
			"HOST: " + ssdpMulticastAddr,
			"NT: " + nt,
			"NTS: " + nts,
			"USN: " + USNFor(udn, nt),
		}
		if nts == "ssdp:alive" {
			lines = append(lines,
				"CACHE-CONTROL: max-age=1800",
				"LOCATION: "+loc,
				"SERVER: Linux/5.0 UPnP/1.1 Silo/1.0",
			)
		}
		lines = append(lines, "", "")
		_, _ = uconn.Write([]byte(strings.Join(lines, "\r\n")))
	}
}

func (s *Service) Handler(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Get("dlna") != "true" {
		http.NotFound(w, r)
		return
	}
	if s.SetHeader != nil {
		s.SetHeader(w)
	}
	switch r.URL.Path {
	case "/dlna/device.xml", "/dlna", "/dlna/":
		s.deviceXML(w, r)
	case "/dlna/scpd/contentdirectory.xml":
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(contentDirectorySCPD))
	case "/dlna/scpd/connectionmanager.xml":
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(connectionManagerSCPD))
	case "/dlna/control/contentdirectory":
		s.ContentDirectoryControl(w, r)
	case "/dlna/control/connectionmanager":
		s.connectionManagerControl(w, r)
	case "/dlna/event/contentdirectory", "/dlna/event/connectionmanager":
		if r.Method == "SUBSCRIBE" {
			w.Header().Set("SID", s.UDN()+"-sub")
			w.Header().Set("TIMEOUT", "Second-1800")
		}
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func (s *Service) deviceXML(w http.ResponseWriter, _ *http.Request) {
	udn := s.UDN()
	name := XMLEscape(s.FriendlyName())

	body := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:dlna="urn:schemas-dlna-org:device-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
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
</root>`, name, XMLEscape(udn))

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(body))
}

var soapTagRe = map[string]*regexp.Regexp{
	"ObjectID":       regexp.MustCompile(`(?s)<(?:\w+:)?ObjectID[^>]*>(.*?)</(?:\w+:)?ObjectID>`),
	"ContainerID":    regexp.MustCompile(`(?s)<(?:\w+:)?ContainerID[^>]*>(.*?)</(?:\w+:)?ContainerID>`),
	"BrowseFlag":     regexp.MustCompile(`(?s)<(?:\w+:)?BrowseFlag[^>]*>(.*?)</(?:\w+:)?BrowseFlag>`),
	"StartingIndex":  regexp.MustCompile(`(?s)<(?:\w+:)?StartingIndex[^>]*>(.*?)</(?:\w+:)?StartingIndex>`),
	"RequestedCount": regexp.MustCompile(`(?s)<(?:\w+:)?RequestedCount[^>]*>(.*?)</(?:\w+:)?RequestedCount>`),
	"SortCriteria":   regexp.MustCompile(`(?s)<(?:\w+:)?SortCriteria[^>]*>(.*?)</(?:\w+:)?SortCriteria>`),
	"SearchCriteria": regexp.MustCompile(`(?s)<(?:\w+:)?SearchCriteria[^>]*>(.*?)</(?:\w+:)?SearchCriteria>`),
}

func extractSOAPActionName(r *http.Request, raw string) string {
	if hdr := strings.Trim(strings.TrimSpace(r.Header.Get("SOAPAction")), `"`); hdr != "" {
		if hash := strings.LastIndexByte(hdr, '#'); hash >= 0 {
			return strings.TrimSpace(hdr[hash+1:])
		}
		return hdr
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	inBody := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok {
			if strings.EqualFold(se.Name.Local, "Body") {
				inBody = true
				continue
			}
			if inBody {
				return se.Name.Local
			}
		}
	}
	return ""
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

func (s *Service) connectionManagerControl(w http.ResponseWriter, r *http.Request) {
	rawBytes, _ := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	r.Body.Close()
	action := extractSOAPActionName(r, string(rawBytes))
	var inner string
	switch action {
	case "GetCurrentConnectionIDs":
		inner = `<u:GetCurrentConnectionIDsResponse xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1"><ConnectionIDs>0</ConnectionIDs></u:GetCurrentConnectionIDsResponse>`
	case "GetCurrentConnectionInfo":
		inner = `<u:GetCurrentConnectionInfoResponse xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1"><RcsID>-1</RcsID><AVTransportID>-1</AVTransportID><ProtocolInfo></ProtocolInfo><PeerConnectionManager></PeerConnectionManager><PeerConnectionID>-1</PeerConnectionID><Direction>Output</Direction><Status>OK</Status></u:GetCurrentConnectionInfoResponse>`
	case "GetProtocolInfo":
		sources := strings.Join([]string{
			"http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_MP_HD_720p_AAC",
			"http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_MP_HD_1080i_AAC",
			"http-get:*:video/x-matroska:DLNA.ORG_PN=MATROSKA",
			"http-get:*:video/webm:*",
			"http-get:*:video/x-msvideo:DLNA.ORG_PN=AVI",
			"http-get:*:video/quicktime:*",
			"http-get:*:audio/mpeg:DLNA.ORG_PN=MP3",
			"http-get:*:audio/flac:*",
			"http-get:*:audio/mp4:DLNA.ORG_PN=AAC_ISO_320",
			"http-get:*:audio/ogg:*",
			"http-get:*:image/jpeg:DLNA.ORG_PN=JPEG_LRG",
			"http-get:*:image/png:DLNA.ORG_PN=PNG_LRG",
			"http-get:*:image/webp:*",
		}, ",")
		inner = `<u:GetProtocolInfoResponse xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1"><Source>` + sources + `</Source><Sink></Sink></u:GetProtocolInfoResponse>`
	default:
		writeSOAPFault(w, 401, "Invalid Action")
		return
	}
	writeSOAPEnvelope(w, inner)
}

func (s *Service) ContentDirectoryControl(w http.ResponseWriter, r *http.Request) {
	rawBytes, _ := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	r.Body.Close()
	raw := string(rawBytes)
	action := extractSOAPActionName(r, raw)

	updateID := s.Cat.SystemUpdateID()

	switch action {
	case "GetSearchCapabilities":
		writeSOAPEnvelope(w, `<u:GetSearchCapabilitiesResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><SearchCaps>dc:title,upnp:class</SearchCaps></u:GetSearchCapabilitiesResponse>`)
	case "GetSortCapabilities":
		writeSOAPEnvelope(w, `<u:GetSortCapabilitiesResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><SortCaps>dc:title,dc:date</SortCaps></u:GetSortCapabilitiesResponse>`)
	case "GetSystemUpdateID":
		writeSOAPEnvelope(w, fmt.Sprintf(`<u:GetSystemUpdateIDResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Id>%d</Id></u:GetSystemUpdateIDResponse>`, updateID))
	case "Search":
		s.handleSearch(w, r, raw, updateID)
	case "Browse":
		s.handleBrowse(w, r, raw, updateID)
	default:
		writeSOAPFault(w, 401, "Invalid Action")
	}
}

func dlnaObjectID(f *catalog.File) string {
	if f.IsDir {
		return "dir:" + f.RelativePath()
	}
	return "item:" + f.RelativePath()
}

func dlnaParentID(relPath string) string {
	parent := path.Dir(strings.TrimRight(relPath, "/"))
	if parent == "/" || parent == "." || parent == "" {
		return "0"
	}
	return "dir:" + parent
}

func upnpClassFor(f *catalog.File) (string, bool) {
	if f.IsDir {
		return "object.container.storageFolder", true
	}
	if strings.HasSuffix(f.Name, catalog.CoverSidecarSuffix) {
		return "", false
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

func dlnaDirectChildren(snap *catalog.Snapshot, dirRel string) []*catalog.File {
	var out []*catalog.File
	for _, item := range snap.Children(dirRel) {
		if _, ok := upnpClassFor(item); ok {
			out = append(out, item)
		}
	}
	return out
}

func pageBounds(total, start, count int) (int, int) {
	if start < 0 || start > total {
		start = min(max(start, 0), total)
	}
	end := total
	if count > 0 && count < total-start {
		end = start + count
	}
	return start, end
}

func dlnaTitleFor(f *catalog.File) string {
	if f.Meta != nil && f.Meta.Title != "" {
		return f.Meta.Title
	}
	return f.Name
}

func SortDLNAItems(items []*catalog.File, sortCriteria string) {
	sc := strings.ToLower(strings.TrimSpace(sortCriteria))
	descDate := strings.Contains(sc, "-dc:date")
	ascDate := !descDate && (strings.Contains(sc, "+dc:date") || strings.Contains(sc, "dc:date"))
	descTitle := strings.Contains(sc, "-dc:title")

	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		if descDate {
			return items[i].ModDate > items[j].ModDate
		}
		if ascDate {
			return items[i].ModDate < items[j].ModDate
		}
		ti := strings.ToLower(dlnaTitleFor(items[i]))
		tj := strings.ToLower(dlnaTitleFor(items[j]))
		if descTitle {
			return ti > tj
		}
		return ti < tj
	})
}

func (s *Service) handleBrowse(w http.ResponseWriter, r *http.Request, raw string, updateID uint32) {
	objectID := extractSOAPParam(raw, "ObjectID")
	if objectID == "" {
		objectID = "0"
	}
	browseFlag := extractSOAPParam(raw, "BrowseFlag")
	startIdx, _ := strconv.Atoi(extractSOAPParam(raw, "StartingIndex"))
	reqCount, _ := strconv.Atoi(extractSOAPParam(raw, "RequestedCount"))
	sortCrit := extractSOAPParam(raw, "SortCriteria")

	base := s.Cfg.BaseExternalURL(r)
	snap := s.Cat.Load()

	if strings.EqualFold(browseFlag, "BrowseMetadata") {
		didl, ok := s.buildBrowseMetadataDIDL(snap, base, objectID)
		if !ok {
			writeSOAPFault(w, 701, "No such object")
			return
		}
		resp := fmt.Sprintf(
			`<u:BrowseResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Result>%s</Result><NumberReturned>1</NumberReturned><TotalMatches>1</TotalMatches><UpdateID>%d</UpdateID></u:BrowseResponse>`,
			XMLEscape(didl), updateID,
		)
		writeSOAPEnvelope(w, resp)
		return
	}

	var dirRel string
	if objectID == "0" {
		dirRel = "/"
	} else if strings.HasPrefix(objectID, "dir:") {
		dirRel = strings.TrimPrefix(objectID, "dir:")
		if f, ok := snap.Get(dirRel); !ok || !f.IsDir {
			writeSOAPFault(w, 701, "No such object")
			return
		}
	} else {
		writeSOAPFault(w, 701, "No such object")
		return
	}

	children := dlnaDirectChildren(snap, dirRel)
	if sortCrit != "" {
		SortDLNAItems(children, sortCrit)
	}
	total := len(children)
	startIdx, endIdx := pageBounds(total, startIdx, reqCount)
	page := children[startIdx:endIdx]

	didl := buildDIDLList(snap, base, page)
	resp := fmt.Sprintf(
		`<u:BrowseResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>%d</TotalMatches><UpdateID>%d</UpdateID></u:BrowseResponse>`,
		XMLEscape(didl), len(page), total, updateID,
	)
	writeSOAPEnvelope(w, resp)
}

var searchTitleRe = regexp.MustCompile(`(?i)dc:title\s+(?:contains|=)\s+"([^"]+)"`)

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request, raw string, updateID uint32) {
	containerID := extractSOAPParam(raw, "ContainerID")
	if containerID == "" {
		containerID = extractSOAPParam(raw, "ObjectID")
	}
	snap := s.Cat.Load()
	dirPrefix := ""
	if containerID != "" && containerID != "0" {
		if !strings.HasPrefix(containerID, "dir:") {
			writeSOAPFault(w, 710, "No such container")
			return
		}
		dirRel := strings.TrimPrefix(containerID, "dir:")
		if f, ok := snap.Get(dirRel); !ok || !f.IsDir {
			writeSOAPFault(w, 710, "No such container")
			return
		}
		dirPrefix = strings.TrimRight(dirRel, "/") + "/"
	}

	rawCriteria := extractSOAPParam(raw, "SearchCriteria")
	criteria := strings.ToLower(rawCriteria)
	titleSubstr := ""
	if m := searchTitleRe.FindStringSubmatch(rawCriteria); len(m) == 2 {
		titleSubstr = strings.ToLower(m[1])
	}

	startIdx, _ := strconv.Atoi(extractSOAPParam(raw, "StartingIndex"))
	reqCount, _ := strconv.Atoi(extractSOAPParam(raw, "RequestedCount"))
	sortCrit := extractSOAPParam(raw, "SortCriteria")

	var wantClasses []string
	for _, c := range []string{"videoItem", "audioItem", "imageItem"} {
		if strings.Contains(criteria, strings.ToLower(c)) {
			wantClasses = append(wantClasses, c)
		}
	}

	var matched []*catalog.File
	for _, f := range snap.Items {
		if f.IsDir {
			continue
		}
		if dirPrefix != "" && !strings.HasPrefix(f.RelativePath(), dirPrefix) {
			continue
		}
		cls, ok := upnpClassFor(f)
		if !ok {
			continue
		}
		if len(wantClasses) > 0 && !slices.ContainsFunc(wantClasses, func(c string) bool { return strings.Contains(cls, c) }) {
			continue
		}
		if titleSubstr != "" && !strings.Contains(strings.ToLower(dlnaTitleFor(f)), titleSubstr) && !strings.Contains(strings.ToLower(f.Name), titleSubstr) {
			continue
		}
		matched = append(matched, f)
	}

	SortDLNAItems(matched, sortCrit)
	total := len(matched)
	startIdx, endIdx := pageBounds(total, startIdx, reqCount)
	page := matched[startIdx:endIdx]
	didl := buildDIDLList(snap, s.Cfg.BaseExternalURL(r), page)
	resp := fmt.Sprintf(
		`<u:SearchResponse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>%d</TotalMatches><UpdateID>%d</UpdateID></u:SearchResponse>`,
		XMLEscape(didl), len(page), total, updateID,
	)
	writeSOAPEnvelope(w, resp)
}

func (s *Service) buildBrowseMetadataDIDL(snap *catalog.Snapshot, base, objectID string) (string, bool) {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:sec="http://www.sec.co.kr/">`)
	if objectID == "0" {
		cnt := len(dlnaDirectChildren(snap, "/"))
		b.WriteString(fmt.Sprintf(`<container id="0" parentID="-1" restricted="1" searchable="1" childCount="%d"><dc:title>%s</dc:title><upnp:class>object.container.storageFolder</upnp:class></container>`, cnt, XMLEscape(s.FriendlyName())))
		b.WriteString(`</DIDL-Lite>`)
		return b.String(), true
	}
	key := strings.TrimPrefix(strings.TrimPrefix(objectID, "dir:"), "item:")
	f, ok := snap.Get(key)
	if !ok {
		return "", false
	}
	writeDIDLEntry(&b, snap, base, f)
	b.WriteString(`</DIDL-Lite>`)
	return b.String(), true
}

func buildDIDLList(snap *catalog.Snapshot, base string, items []*catalog.File) string {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:sec="http://www.sec.co.kr/">`)
	for _, f := range items {
		writeDIDLEntry(&b, snap, base, f)
	}
	b.WriteString(`</DIDL-Lite>`)
	return b.String()
}

func writeDIDLEntry(b *strings.Builder, snap *catalog.Snapshot, base string, f *catalog.File) {
	rel := f.RelativePath()
	parentID := dlnaParentID(rel)
	id := dlnaObjectID(f)
	title := f.Name
	if f.Meta != nil && f.Meta.Title != "" {
		title = f.Meta.Title
	}
	if f.IsDir {
		childCnt := len(dlnaDirectChildren(snap, rel))
		b.WriteString(fmt.Sprintf(
			`<container id="%s" parentID="%s" restricted="1" searchable="1" childCount="%d"><dc:title>%s</dc:title><upnp:class>object.container.storageFolder</upnp:class></container>`,
			XMLEscape(id), XMLEscape(parentID), childCnt, XMLEscape(title),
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
	features := dlnaFeaturesForFile(f, ct)
	contentURL := base + f.URLFor("content")
	dateStr := time.Unix(f.ModDate, 0).UTC().Format("2006-01-02")

	var resAttrs strings.Builder
	fmt.Fprintf(&resAttrs, `size="%d"`, f.Size)
	if f.Meta != nil {
		if durStr := formatDLNADuration(f.Meta.DurationSec); durStr != "" {
			fmt.Fprintf(&resAttrs, ` duration="%s"`, durStr)
		}
		if f.Meta.Width > 0 && f.Meta.Height > 0 {
			fmt.Fprintf(&resAttrs, ` resolution="%dx%d"`, f.Meta.Width, f.Meta.Height)
		}
		if f.Meta.BitrateKbps > 0 {
			fmt.Fprintf(&resAttrs, ` bitrate="%d"`, (f.Meta.BitrateKbps*1000)/8)
		}
	}
	fmt.Fprintf(&resAttrs, ` protocolInfo="http-get:*:%s:%s"`, XMLEscape(ct), XMLEscape(features))

	b.WriteString(fmt.Sprintf(`<item id="%s" parentID="%s" restricted="1">`, XMLEscape(id), XMLEscape(parentID)))
	b.WriteString(`<dc:title>` + XMLEscape(title) + `</dc:title>`)
	b.WriteString(`<dc:date>` + dateStr + `</dc:date>`)
	if f.Meta != nil {
		if f.Meta.Artist != "" {
			b.WriteString(`<upnp:artist>` + XMLEscape(f.Meta.Artist) + `</upnp:artist>`)
		}
		if f.Meta.Album != "" {
			b.WriteString(`<upnp:album>` + XMLEscape(f.Meta.Album) + `</upnp:album>`)
		}
		if f.Meta.Genre != "" {
			b.WriteString(`<upnp:genre>` + XMLEscape(f.Meta.Genre) + `</upnp:genre>`)
		}
		if f.Meta.Track > 0 {
			b.WriteString(fmt.Sprintf(`<upnp:originalTrackNumber>%d</upnp:originalTrackNumber>`, f.Meta.Track))
		}
	}
	b.WriteString(`<upnp:class>` + cls + `</upnp:class>`)
	b.WriteString(fmt.Sprintf(`<res %s>%s</res>`, resAttrs.String(), XMLEscape(contentURL)))

	if sub, hasSub := snap.Subtitle(f); hasSub {
		subURL := base + sub.URLFor("content")
		b.WriteString(`<sec:CaptionInfoEx sec:type="srt">` + XMLEscape(subURL) + `</sec:CaptionInfoEx>`)
		b.WriteString(`<sec:CaptionInfo sec:type="srt">` + XMLEscape(subURL) + `</sec:CaptionInfo>`)
		b.WriteString(fmt.Sprintf(`<res protocolInfo="http-get:*:text/srt:*">%s</res>`, XMLEscape(subURL)))
	}
	b.WriteString(`</item>`)
}

func XMLEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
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

func writeSOAPFault(w http.ResponseWriter, errCode int, errDesc string) {
	fault := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>`+
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`+
		`<s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring>`+
		`<detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%d</errorCode><errorDescription>%s</errorDescription></UPnPError></detail>`+
		`</s:Fault></s:Body></s:Envelope>`, errCode, XMLEscape(errDesc))
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("EXT", "")
	w.WriteHeader(http.StatusInternalServerError)
	w.Write([]byte(fault))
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
      <name>Search</name>
      <argumentList>
        <argument><name>ContainerID</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_ObjectID</relatedStateVariable></argument>
        <argument><name>SearchCriteria</name><direction>in</direction><relatedStateVariable>A_ARG_TYPE_SearchCriteria</relatedStateVariable></argument>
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
    <stateVariable sendEvents="no"><name>A_ARG_TYPE_SearchCriteria</name><dataType>string</dataType></stateVariable>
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
