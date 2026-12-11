package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func FuzzSafeJoinBaseAndCleanFilename(f *testing.F) {
	seeds := [][2]string{
		{"docs/2026", "report.pdf"},
		{"../etc", "passwd"},
		{"..\\windows\\system32", "cmd.exe"},
		{"a/./b", ".."},
		{"", "Vacation (2026) 東京.jpg"},
		{"dir\x00null", "file\x00.txt"},
		{"...", "...hidden..file..mp4"},
	}
	for _, s := range seeds {
		f.Add(s[0], s[1])
	}
	base := f.TempDir()
	absBase, _ := filepath.Abs(base)

	f.Fuzz(func(t *testing.T, dirInput, fileInput string) {
		cleaned := cleanFilename(fileInput)
		if strings.ContainsAny(cleaned, "/\\\x00") || strings.HasPrefix(cleaned, ".") || strings.Contains(cleaned, "..") {
			t.Fatalf("cleanFilename(%q) produced unsafe output %q", fileInput, cleaned)
		}

		for _, cand := range []string{fileInput, cleaned} {
			joined, err := safeJoinBase(absBase, []string{dirInput}, cand)
			if err != nil {
				continue
			}
			rel, relErr := filepath.Rel(absBase, joined)
			if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				t.Fatalf("safeJoinBase escaped base! base=%q dir=%q file=%q -> %q", absBase, dirInput, cand, joined)
			}
		}
	})
}

func FuzzAWSChunkedReaderNoGoroutineLeak(f *testing.F) {
	f.Add("5;chunk-signature=deadbeef\r\nhello\r\n0;chunk-signature=end\r\n\r\n", 64)
	f.Add("a\r\n0123456789\r\n0\r\n\r\n", 2)
	f.Add("fffffffffffffffff\r\nbad", 4)
	f.Add("-5\r\nneg", 8)
	f.Add("3\r\ntrunc", 10)
	f.Add("", 1)

	f.Fuzz(func(t *testing.T, payload string, maxRead int) {
		if maxRead <= 0 {
			maxRead = 1
		}
		if maxRead > 4096 {
			maxRead = 4096
		}
		before := runtime.NumGoroutine()
		r := newAWSChunkedReader(strings.NewReader(payload))
		_, _ = io.ReadAll(io.LimitReader(r, int64(maxRead)))
		after := runtime.NumGoroutine()
		if after > before+1 {
			t.Fatalf("goroutine leak in awsChunkedReader: before=%d after=%d", before, after)
		}
	})
}

func FuzzDLNASOAPAndSSDPParsers(f *testing.F) {
	f.Add(
		`"urn:schemas-upnp-org:service:ContentDirectory:1#Search"`,
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Search><ContainerID>0</ContainerID><SearchCriteria>dc:title contains "x"</SearchCriteria><StartingIndex>-99</StartingIndex><RequestedCount>5</RequestedCount></u:Search></s:Body></s:Envelope>`,
	)
	f.Add("", `<broken><ObjectID>dir:/../etc</ObjectID>`)
	f.Add(`"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`, `<s:Envelope><s:Body><u:Browse><ObjectID>0</ObjectID><BrowseFlag>BrowseMetadata</BrowseFlag></u:Browse></s:Body></s:Envelope>`)

	SETTINGS.Set("dlna", "true", "enable dlna")

	f.Fuzz(func(t *testing.T, soapAction, body string) {
		_ = extractSSDPHeader(body, "ST")
		_ = matchSSDPTargets(soapAction, "uuid:test")

		req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(body))
		if soapAction != "" {
			req.Header.Set("SOAPAction", soapAction)
		}
		rec := httptest.NewRecorder()
		dlnaContentDirectoryControl(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
			t.Fatalf("unexpected status %d", rec.Code)
		}
	})
}

func FuzzConvertSRTToVTTAndPropfind(f *testing.F) {
	f.Add("1\r\n00:00:01,250 --> 00:00:04,500\r\nHello\r\n")
	f.Add("\ufeff" + strings.Repeat("A", 100000) + "\n00:01:02,003 --> 00:01:05,999\nLine\n")
	f.Add(`<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:prop><D:displayname/><D:unknown/></D:prop></D:propfind>`)

	f.Fuzz(func(t *testing.T, data string) {
		out := convertSRTToVTT(strings.NewReader(data))
		if !strings.HasPrefix(out, "WEBVTT\n\n") {
			t.Fatalf("missing WEBVTT header: %q", out)
		}
		req := httptest.NewRequest("PROPFIND", "/webdav/", strings.NewReader(data))
		_, _, _ = parsePropfindRequest(req)
	})
}
