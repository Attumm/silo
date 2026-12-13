package main

import (
	_ "embed"
	"runtime"
	"strings"
)

//go:embed VERSION
var embeddedVersion string

// version can be overridden at link time via -ldflags="-X main.version=X.Y.Z".
var version string

// Version returns the semantic version of silo from compile-time memory with zero syscalls.
func Version() string {
	if v := strings.TrimSpace(version); v != "" {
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
