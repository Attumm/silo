package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVersionBannerOverrideAndRootParity(t *testing.T) {
	v := Version()
	if v == "" || v == "dev" {
		t.Fatalf("expected embedded semantic version, got %q", v)
	}
	banner := VersionBanner()
	if !strings.Contains(banner, "silo v"+v) || !strings.Contains(banner, runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("unexpected VersionBanner: %q", banner)
	}

	// Verify root VERSION and internal/config/VERSION stay byte-identical.
	rootRaw, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	if err != nil {
		t.Fatalf("read root VERSION: %v", err)
	}
	if string(rootRaw) != EmbeddedVersionRaw() {
		t.Fatalf("VERSION drift: root=%q embedded=%q", string(rootRaw), EmbeddedVersionRaw())
	}

	// Verify link-time -X github.com/Attumm/silo/internal/config.buildVersion override precedence
	prev := BuildVersionOverride()
	SetBuildVersion("v9.8.7")
	if got := Version(); got != "9.8.7" {
		SetBuildVersion(prev)
		t.Fatalf("Version() override = %q, want 9.8.7", got)
	}
	SetBuildVersion(prev)
}
