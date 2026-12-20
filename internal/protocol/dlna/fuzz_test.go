package dlna

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Attumm/silo/internal/catalog"
	"github.com/Attumm/silo/internal/config"
)

func FuzzDLNASOAPAndSSDPParsers(f *testing.F) {
	f.Add(
		`"urn:schemas-upnp-org:service:ContentDirectory:1#Search"`,
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Search><ContainerID>0</ContainerID><SearchCriteria>dc:title contains "x"</SearchCriteria><StartingIndex>-99</StartingIndex><RequestedCount>5</RequestedCount></u:Search></s:Body></s:Envelope>`,
	)
	f.Add("", `<broken><ObjectID>dir:/../etc</ObjectID>`)
	f.Add(`"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`, `<s:Envelope><s:Body><u:Browse><ObjectID>0</ObjectID><BrowseFlag>BrowseMetadata</BrowseFlag></u:Browse></s:Body></s:Envelope>`)

	cfg := config.NewDefault()
	cfg.Set("dlna", "true", "enable dlna")
	svc := New(cfg, catalog.NewCacheFiles(), nil)

	f.Fuzz(func(t *testing.T, soapAction, body string) {
		_ = ExtractSSDPHeader(body, "ST")
		_ = MatchSSDPTargets(soapAction, "uuid:test")

		req := httptest.NewRequest(http.MethodPost, "/dlna/control/contentdirectory", strings.NewReader(body))
		if soapAction != "" {
			req.Header.Set("SOAPAction", soapAction)
		}
		rec := httptest.NewRecorder()
		svc.ContentDirectoryControl(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
			t.Fatalf("unexpected status %d", rec.Code)
		}
	})
}
