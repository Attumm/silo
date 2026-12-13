//go:build darwin && cgo && silodesktop

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#include <stdlib.h>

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
	darwinServer *desktopServer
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
	ds := darwinServer
	darwinMu.Unlock()
	if ds == nil {
		return
	}
	go func() {
		switch int(action) {
		case 1:
			ds.trayTogglePower()
		case 2:
			ds.trayPickAndApplyFolder()
		case 3:
			ds.trayMountWebDAV()
		case 4:
			ds.trayOpenBrowser()
		}
	}()
}

func hasEmbeddedNativeWebView() bool {
	return true
}

func nativePickerAvailable() bool {
	return true
}

func runNativeDesktopUI(ctx context.Context, launchURL string, ds *desktopServer, onExit func()) error {
	darwinMu.Lock()
	darwinServer = ds
	darwinOnExit = onExit
	darwinMu.Unlock()

	go func() {
		<-ctx.Done()
		requestNativeDesktopQuit()
	}()

	cURL := C.CString(launchURL)
	defer C.free(unsafe.Pointer(cURL))
	C.siloDarwinRunApp(cURL)
	return nil
}

func requestNativeDesktopQuit() {
	C.siloDarwinQuitApp()
}

func focusNativeDesktopWindow() {
	C.siloDarwinFocusWindow()
}

func updateNativeTrayState(running bool, port int, folder string) {
	runInt := C.int(0)
	if running {
		runInt = 1
	}
	cFolder := C.CString(folder)
	defer C.free(unsafe.Pointer(cFolder))
	C.siloDarwinUpdateTray(runInt, C.int(port), cFolder)
}

func pickFolderNativeModal(initialDir string) (string, bool, bool, error) {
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
