package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func setupTestServer(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	dir := t.TempDir()
	SETTINGS.Set("base", dir, "test base")
	SETTINGS.Set("readonly", "false", "test readonly")
	SETTINGS.Set("apikey", "not-set", "test apikey")
	SETTINGS.Set("cors", "not-set", "test cors")
	Cache = &CacheFiles{Items: make(CacheMap)}
	return newRouter(), dir
}

func TestSafeJoinBase(t *testing.T) {
	base := t.TempDir()

	got, err := safeJoinBase(base, []string{"sub", "nested"}, "hello.txt")
	if err != nil {
		t.Fatalf("expected valid path, got err: %v", err)
	}
	want := filepath.Join(base, "sub", "nested", "hello.txt")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	badCases := []struct {
		dirs []string
		file string
	}{
		{[]string{".."}, "escape.txt"},
		{[]string{"a/../../etc"}, "passwd"},
		{nil, "../escape.txt"},
		{nil, ""},
		{nil, ".."},
	}
	for _, tc := range badCases {
		if _, err := safeJoinBase(base, tc.dirs, tc.file); err == nil {
			t.Errorf("expected error for dirs=%v file=%q, got nil", tc.dirs, tc.file)
		}
	}
}

func TestUploadListDeleteAndCacheSync(t *testing.T) {
	mux, _ := setupTestServer(t)

	// Upload a file
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("uploadfile", "hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	fw.Write([]byte("hello silo"))
	mw.WriteField("dirs[]", "notes")
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/upload/", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	// Verify immediate cache sync via /api/files
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/files?q=hello", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", rec.Code)
	}
	var items []ListFile
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(items) != 1 || items[0].Name != "hello.txt" {
		t.Fatalf("expected 1 cached item hello.txt, got %+v", items)
	}

	// Delete via DELETE /content/...
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, items[0].ContentURL, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204; body = %s", rec.Code, rec.Body.String())
	}

	// Verify immediate removal from cache
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/files?q=hello", nil))
	items = nil
	json.Unmarshal(rec.Body.Bytes(), &items)
	if len(items) != 0 {
		t.Fatalf("expected 0 items after delete, got %+v", items)
	}
}

func TestVideoView404DoesNotCrash(t *testing.T) {
	mux, _ := setupTestServer(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/video/nonexistent.mp4", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestReadOnlyModeBlocksUpload(t *testing.T) {
	mux, _ := setupTestServer(t)
	SETTINGS.Set("readonly", "true", "readonly")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/upload/", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestHealthAndEmbeddedFrontend(t *testing.T) {
	mux, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health unexpected: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(strings.ToLower(rec.Body.String()), "silo") {
		t.Fatalf("frontend / unexpected: %d", rec.Code)
	}
}
