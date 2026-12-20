//go:build (!darwin && !linux && !windows) || ((darwin || linux) && !cgo)

package nativeui

import "context"

func HasEmbeddedWebView() bool {
	return false
}

func PickerAvailable(cb Callbacks) bool {
	if cb != nil {
		return cb.FallbackPickerAvailable()
	}
	return false
}

func Run(ctx context.Context, _ string, _ Callbacks, _ func()) error {
	<-ctx.Done()
	return nil
}

func RequestQuit() {}

func FocusWindow() {}

func UpdateTrayState(_ bool, _ int, _ string) {}

func PickFolderModal(cb Callbacks, initialDir string) (string, bool, bool, error) {
	if cb != nil {
		return cb.FallbackPickFolder(initialDir)
	}
	return "", false, false, nil
}
