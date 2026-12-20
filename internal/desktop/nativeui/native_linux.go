//go:build linux && cgo

package nativeui

/*
#cgo LDFLAGS: -ldl

#include <stdlib.h>

extern void siloLinuxSetIcons(const void *icon64, int icon64Len, const void *tray22, int tray22Len);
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
	linuxCb     Callbacks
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
	cb := linuxCb
	linuxMu.Unlock()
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

//export goSiloLinuxOpenExternal
func goSiloLinuxOpenExternal(cURI *C.char) {
	if cURI == nil {
		return
	}
	uri := C.GoString(cURI)
	if uri == "" {
		return
	}
	linuxMu.Lock()
	cb := linuxCb
	linuxMu.Unlock()
	if cb != nil {
		go cb.OpenExternalURL(uri)
	}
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
	linuxMu.Lock()
	linuxCb = cb
	linuxOnExit = onExit
	linuxMu.Unlock()

	C.siloLinuxSetIcons(
		slicePtr(Icon64PNG), C.int(len(Icon64PNG)),
		slicePtr(Tray22PNG), C.int(len(Tray22PNG)),
	)

	go func() {
		<-ctx.Done()
		RequestQuit()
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

func RequestQuit() {
	C.siloLinuxQuitApp()
}

func FocusWindow() {
	C.siloLinuxFocusWindow()
}

func UpdateTrayState(running bool, port int, folder string) {
	runInt := C.int(0)
	if running {
		runInt = 1
	}
	cFolder := C.CString(folder)
	defer C.free(unsafe.Pointer(cFolder))
	C.siloLinuxUpdateTray(runInt, C.int(port), cFolder)
}

func PickFolderModal(cb Callbacks, initialDir string) (string, bool, bool, error) {
	cInit := C.CString(initialDir)
	defer C.free(unsafe.Pointer(cInit))
	var cancelled C.int
	var supported C.int
	cRes := C.siloLinuxPickFolder(cInit, &cancelled, &supported)
	if cRes != nil {
		defer C.free(unsafe.Pointer(cRes))
	}
	if supported == 0 {
		if cb != nil {
			return cb.FallbackPickFolder(initialDir)
		}
		return "", false, false, nil
	}
	if cancelled != 0 || cRes == nil {
		return "", true, true, nil
	}
	return filepath.Clean(C.GoString(cRes)), false, true, nil
}
