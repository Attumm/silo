//go:build !silodesktop

package main

import "context"

func hasEmbeddedNativeWebView() bool {
	return false
}

func nativePickerAvailable() bool {
	return nativePickerAvailableOS()
}

func runNativeDesktopUI(ctx context.Context, _ string, _ *desktopServer, _ func()) error {
	<-ctx.Done()
	return nil
}

func requestNativeDesktopQuit() {}

func focusNativeDesktopWindow() {}

func updateNativeTrayState(_ bool, _ int, _ string) {}

func pickFolderNativeModal(initialDir string) (string, bool, bool, error) {
	return pickFolderNativeOS(initialDir)
}
