package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestVersionAndHealthSurface(t *testing.T) {
	v := Version()
	if v == "" || v == "dev" {
		t.Fatalf("expected embedded semantic version, got %q", v)
	}
	banner := VersionBanner()
	if !strings.Contains(banner, "silo v"+v) || !strings.Contains(banner, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("unexpected VersionBanner: %q", banner)
	}

	// Verify link-time -X main.version override precedence
	prev := version
	version = "v9.8.7"
	if got := Version(); got != "9.8.7" {
		version = prev
		t.Fatalf("Version() override = %q, want 9.8.7", got)
	}
	version = prev

	mux, _ := setupTestServer(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/health status = %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal /health: %v", err)
	}
	if payload["version"] != v {
		t.Fatalf("/health version = %v, want %q", payload["version"], v)
	}
}
