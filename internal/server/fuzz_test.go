package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Attumm/silo/internal/protocol/webdav"
)

func FuzzConvertSRTToVTTAndPropfind(f *testing.F) {
	f.Add("1\r\n00:00:01,250 --> 00:00:04,500\r\nHello\r\n")
	f.Add("\ufeff" + strings.Repeat("A", 100000) + "\n00:01:02,003 --> 00:01:05,999\nLine\n")
	f.Add(`<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:prop><D:displayname/><D:unknown/></D:prop></D:propfind>`)

	f.Fuzz(func(t *testing.T, data string) {
		out := ConvertSRTToVTT(strings.NewReader(data))
		if !strings.HasPrefix(out, "WEBVTT\n\n") {
			t.Fatalf("missing WEBVTT header: %q", out)
		}
		req := httptest.NewRequest("PROPFIND", "/webdav/", strings.NewReader(data))
		_, _, _ = webdav.ParsePropfindRequest(req)
	})
}
