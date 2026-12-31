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

func TestWorkflowMacOSRunnerBudget(t *testing.T) {
	countMacOSRunsOn := func(relPath string) int {
		raw, err := os.ReadFile(filepath.Join("..", "..", relPath))
		if err != nil {
			t.Fatalf("read %s: %v", relPath, err)
		}
		n := 0
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "runs-on:") && strings.Contains(trimmed, "macos") {
				n++
			}
		}
		return n
	}

	if got := countMacOSRunsOn(".github/workflows/ci.yml"); got != 1 {
		t.Fatalf("ci.yml macOS runner job count = %d, want 1 (avoid sequential macos-15 queue starvation)", got)
	}
	if got := countMacOSRunsOn(".github/workflows/release.yml"); got != 1 {
		t.Fatalf("release.yml macOS runner job count = %d, want 1 (avoid sequential macos-15 queue starvation)", got)
	}
	if got := countMacOSRunsOn(".github/workflows/deploy_docs.yml"); got != 0 {
		t.Fatalf("deploy_docs.yml macOS runner job count = %d, want 0", got)
	}

	retryRaw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "retry-unacquired-runners.yml"))
	if err != nil {
		t.Fatalf("missing retry-unacquired-runners.yml workflow: %v", err)
	}
	retryTxt := string(retryRaw)
	for _, needle := range []string{"workflow_run:", "Quality Gate", "Build and Release Binaries", "gh run rerun"} {
		if !strings.Contains(retryTxt, needle) {
			t.Fatalf("retry-unacquired-runners.yml missing required directive %q", needle)
		}
	}
}

func TestReadmeVideoQRAndNASTaglineContract(t *testing.T) {
	readmeRaw, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	readme := string(readmeRaw)

	for _, want := range []string{
		"Make any directory into a NAS shareable across your network, no more USBs.",
		"silo-demo.mp4",
		"silo-demo.gif",
		"Instant Wi-Fi QR: no more USBs",
		"docs/static/hero-desktop-light.png",
	} {
		if !strings.Contains(readme, want) {
			t.Fatalf("README.md missing required showcase element %q", want)
		}
	}
	for _, forbidden := range []string{
		"NAS shareable across your network —",
		"NAS — no more USBs",
		"QR — no more USBs",
		"Scan the QR code —",
		"with your phone or tablet camera on Wi-Fi —",
	} {
		if strings.Contains(readme, forbidden) {
			t.Fatalf("README.md still contains forbidden em-dash phrasing %q", forbidden)
		}
	}

	for _, asset := range []string{
		"docs/static/readme-hero.png",
		"docs/static/silo-demo.mp4",
		"docs/static/silo-demo.gif",
		"docs/static/hero-desktop-light.png",
		"docs/static/hero-desktop-dark.png",
	} {
		info, err := os.Stat(filepath.Join("..", "..", asset))
		if err != nil || info.Size() < 10*1024 {
			t.Fatalf("expected non-empty media asset %s (err=%v)", asset, err)
		}
	}
}
