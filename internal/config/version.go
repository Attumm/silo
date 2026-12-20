package config

import (
	_ "embed"
	"runtime"
	"strings"
)

//go:embed VERSION
var embeddedVersion string

// buildVersion can be overridden at link time via:
// -ldflags="-X github.com/Attumm/silo/internal/config.buildVersion=X.Y.Z"
var buildVersion string

// EmbeddedVersionRaw returns the raw embedded VERSION file contents for parity tests.
func EmbeddedVersionRaw() string {
	return embeddedVersion
}

// SetBuildVersion overrides the build version (used in unit tests or main link-time bridge).
func SetBuildVersion(v string) {
	buildVersion = v
}

// BuildVersionOverride returns the current link-time buildVersion override.
func BuildVersionOverride() string {
	return buildVersion
}

// Version returns the semantic version of silo from compile-time memory with zero syscalls.
func Version() string {
	if v := strings.TrimSpace(buildVersion); v != "" {
		return strings.TrimPrefix(v, "v")
	}
	if v := strings.TrimSpace(embeddedVersion); v != "" {
		return strings.TrimPrefix(v, "v")
	}
	return "dev"
}

// VersionBanner formats the human-readable CLI version string.
func VersionBanner() string {
	return "silo v" + Version() + " (" + runtime.GOOS + "/" + runtime.GOARCH + ")"
}
