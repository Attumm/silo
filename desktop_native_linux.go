//go:build linux && cgo && silodesktop

package main

/*
#cgo LDFLAGS: -ldl

#include <stdlib.h>

extern int siloLinuxRunApp(const char *cURL, char *errBuf, int errBufLen);
extern void siloLinuxQuitApp(void);
extern void siloLinuxFocusWindow(void);
extern void siloLinuxUpdateTray(int running, int port, const char *cFolder);
extern char *siloLinuxPickFolder(const char *cInitialDir, int *outCancelled, int *outSupported);
*/
import "C"

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"
)

func init() {
	runtime.LockOSThread()
}

var (
	linuxMu     sync.Mutex
	linuxServer *desktopServer
	linuxOnExit func()
)

//export goSiloLinuxWillTerminate
func goSiloLinuxWillTerminate() {
	linuxMu.Lock()
	fn := linuxOnExit
	linuxOnExit = nil
	linuxMu.Unlock()
	if fn != nil {
		fn()
	}
}

//export goSiloLinuxTrayAction
func goSiloLinuxTrayAction(action C.int) {
	linuxMu.Lock()
	ds := linuxServer
	linuxMu.Unlock()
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

//export goSiloLinuxOpenExternal
func goSiloLinuxOpenExternal(cURI *C.char) {
	if cURI == nil {
		return
	}
	uri := C.GoString(cURI)
	if uri == "" {
		return
	}
	go func() {
		_ = openSystemURL(uri)
	}()
}

func hasEmbeddedNativeWebView() bool {
	return true
}

func nativePickerAvailable() bool {
	return true
}

func runNativeDesktopUI(ctx context.Context, launchURL string, ds *desktopServer, onExit func()) error {
	linuxMu.Lock()
	linuxServer = ds
	linuxOnExit = onExit
	linuxMu.Unlock()

	go func() {
		<-ctx.Done()
		requestNativeDesktopQuit()
	}()

	cURL := C.CString(launchURL)
	defer C.free(unsafe.Pointer(cURL))
	var errBuf [256]C.char
	rc := C.siloLinuxRunApp(cURL, &errBuf[0], 256)
	if rc != 0 {
		onExit()
		return errors.New(C.GoString(&errBuf[0]))
	}
	onExit()
	return nil
}

func requestNativeDesktopQuit() {
	C.siloLinuxQuitApp()
}

func focusNativeDesktopWindow() {
	C.siloLinuxFocusWindow()
}

func updateNativeTrayState(running bool, port int, folder string) {
	runInt := C.int(0)
	if running {
		runInt = 1
	}
	cFolder := C.CString(folder)
	defer C.free(unsafe.Pointer(cFolder))
	C.siloLinuxUpdateTray(runInt, C.int(port), cFolder)
}

func pickFolderNativeModal(initialDir string) (string, bool, bool, error) {
	cInit := C.CString(initialDir)
	defer C.free(unsafe.Pointer(cInit))
	var cancelled C.int
	var supported C.int
	cRes := C.siloLinuxPickFolder(cInit, &cancelled, &supported)
	if cRes != nil {
		defer C.free(unsafe.Pointer(cRes))
	}
	if supported == 0 {
		return pickFolderNativeOS(initialDir)
	}
	if cancelled != 0 || cRes == nil {
		return "", true, true, nil
	}
	return filepath.Clean(C.GoString(cRes)), false, true, nil
}
