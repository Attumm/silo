//go:build darwin && cgo

package nativeui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=11.0 -Wunguarded-availability -Werror=unguarded-availability
#cgo LDFLAGS: -framework Cocoa -framework WebKit -mmacosx-version-min=11.0

#include <stdlib.h>

extern void siloDarwinSetIcons(
	const void *tray16, int tray16Len,
	const void *tray22, int tray22Len,
	const void *tray32, int tray32Len,
	const void *app256, int app256Len
);
extern void siloDarwinRunApp(const char *cURL);
extern void siloDarwinQuitApp(void);
extern void siloDarwinFocusWindow(void);
extern void siloDarwinUpdateTray(int running, int port, const char *cFolder);
extern char *siloDarwinPickFolder(const char *cInitialDir, int *outCancelled);
*/
import "C"

import (
	"context"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"
)

func init() {
	// Pin main.main to macOS thread 0 as required by AppKit / WKWebView.
	runtime.LockOSThread()
}

var (
	darwinMu     sync.Mutex
	darwinCb     Callbacks
	darwinOnExit func()
)

//export goSiloDarwinWillTerminate
func goSiloDarwinWillTerminate() {
	darwinMu.Lock()
	fn := darwinOnExit
	darwinOnExit = nil
	darwinMu.Unlock()
	if fn != nil {
		fn()
	}
}

//export goSiloDarwinTrayAction
func goSiloDarwinTrayAction(action C.int) {
	darwinMu.Lock()
	cb := darwinCb
	darwinMu.Unlock()
	if cb == nil {
		return
	}
	go func() {
		switch int(action) {
		case 1:
			cb.TrayTogglePower()
		case 2:
			cb.TrayPickAndApplyFolder()
		case 3:
			cb.TrayMountWebDAV()
		case 4:
			cb.TrayOpenBrowser()
		}
	}()
}

func HasEmbeddedWebView() bool {
	return true
}

func PickerAvailable(_ Callbacks) bool {
	return true
}

func slicePtr(b []byte) unsafe.Pointer {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Pointer(&b[0])
}

func Run(ctx context.Context, launchURL string, cb Callbacks, onExit func()) error {
	darwinMu.Lock()
	darwinCb = cb
	darwinOnExit = onExit
	darwinMu.Unlock()

	C.siloDarwinSetIcons(
		slicePtr(Tray16PNG), C.int(len(Tray16PNG)),
		slicePtr(Tray22PNG), C.int(len(Tray22PNG)),
		slicePtr(Tray32PNG), C.int(len(Tray32PNG)),
		slicePtr(Icon256PNG), C.int(len(Icon256PNG)),
	)

	go func() {
		<-ctx.Done()
		RequestQuit()
	}()

	cURL := C.CString(launchURL)
	defer C.free(unsafe.Pointer(cURL))
	C.siloDarwinRunApp(cURL)
	return nil
}

func RequestQuit() {
	C.siloDarwinQuitApp()
}

func FocusWindow() {
	C.siloDarwinFocusWindow()
}

func UpdateTrayState(running bool, port int, folder string) {
	runInt := C.int(0)
	if running {
		runInt = 1
	}
	cFolder := C.CString(folder)
	defer C.free(unsafe.Pointer(cFolder))
	C.siloDarwinUpdateTray(runInt, C.int(port), cFolder)
}

func PickFolderModal(_ Callbacks, initialDir string) (string, bool, bool, error) {
	cInit := C.CString(initialDir)
	defer C.free(unsafe.Pointer(cInit))
	var cancelled C.int
	cRes := C.siloDarwinPickFolder(cInit, &cancelled)
	if cRes != nil {
		defer C.free(unsafe.Pointer(cRes))
	}
	if cancelled != 0 || cRes == nil {
		return "", true, true, nil
	}
	return filepath.Clean(C.GoString(cRes)), false, true, nil
}
