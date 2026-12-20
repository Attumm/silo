package nativeui

// Callbacks decouples OS-specific window/tray bindings (Cocoa/WKWebView,
// GTK3/WebKit2GTK, Win32/WebView2) from the pure-Go Desktop controller.
type Callbacks interface {
	ConfigDir() string
	TrayTogglePower()
	TrayPickAndApplyFolder()
	TrayMountWebDAV()
	TrayOpenBrowser()
	OpenExternalURL(target string)
	FallbackPickFolder(initialDir string) (path string, cancelled bool, supported bool, err error)
	FallbackPickerAvailable() bool
}
