//go:build !silodesktop

package main

func isDesktopBuild() bool {
	return false
}
