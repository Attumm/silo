//go:build windows

package nativeui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

func init() {
	runtime.LockOSThread()
}

const (
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmCommand       = 0x0111
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmFocusWindow   = wmApp + 2
	wmQuitApp       = wmApp + 3
	wmPickFolderReq = wmApp + 4

	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	cwUseDefault       = ^uintptr(0x7fffffff)

	swHide           = 0
	swShow           = 5
	swShowNoActivate = 4
	swRestore        = 9

	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString       = 0x00000000
	mfSeparator    = 0x00000800
	mfGrayed       = 0x00000001
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	idTrayOpen    = 1001
	idTrayFolder  = 1002
	idTrayPower   = 1003
	idTrayMount   = 1004
	idTrayBrowser = 1005
	idTrayQuit    = 1006

	coinitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1
	fosPickFolders          = 0x00000020
	fosForceFileSystem      = 0x00000040
	sigdnFileSysPath        = 0x80058000
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procUpdateWindow                  = user32.NewProc("UpdateWindow")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procGetClientRect                 = user32.NewProc("GetClientRect")
	procCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32.NewProc("AppendMenuW")
	procTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	procDestroyMenu                   = user32.NewProc("DestroyMenu")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procCreateIconIndirect            = user32.NewProc("CreateIconIndirect")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procMessageBoxW                   = user32.NewProc("MessageBoxW")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")

	procGetModuleHandleW            = kernel32.NewProc("GetModuleHandleW")
	procRtlMoveMemory               = kernel32.NewProc("RtlMoveMemory")
	procOpenProcess                 = kernel32.NewProc("OpenProcess")
	procWaitForSingleObject         = kernel32.NewProc("WaitForSingleObject")
	procCloseHandle                 = kernel32.NewProc("CloseHandle")
	procShellNotifyIconW            = shell32.NewProc("Shell_NotifyIconW")
	procSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")

	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap     = gdi32.NewProc("CreateBitmap")
	procDeleteObject     = gdi32.NewProc("DeleteObject")

	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")

	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

type winPOINT struct {
	X, Y int32
}

type winRECT struct {
	Left, Top, Right, Bottom int32
}

type minMaxInfo struct {
	PtReserved     winPOINT
	PtMaxSize      winPOINT
	PtMaxPosition  winPOINT
	PtMinTrackSize winPOINT
	PtMaxTrackSize winPOINT
}

type winMSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPOINT
}

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type notifyIconDataW struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// WebView2 COM structures (matching official Microsoft WebView2.h vtable layout)
type iUnknownVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
}

type iCoreWebView2EnvironmentVtbl struct {
	iUnknownVtbl
	CreateCoreWebView2Controller uintptr
}

type iCoreWebView2Environment struct {
	vtbl *iCoreWebView2EnvironmentVtbl
}

type iCoreWebView2ControllerVtbl struct {
	iUnknownVtbl
	GetIsVisible                      uintptr
	PutIsVisible                      uintptr
	GetBounds                         uintptr
	PutBounds                         uintptr
	GetZoomFactor                     uintptr
	PutZoomFactor                     uintptr
	AddZoomFactorChanged              uintptr
	RemoveZoomFactorChanged           uintptr
	SetBoundsAndZoomFactor            uintptr
	MoveFocus                         uintptr
	AddMoveFocusRequested             uintptr
	RemoveMoveFocusRequested          uintptr
	AddGotFocus                       uintptr
	RemoveGotFocus                    uintptr
	AddLostFocus                      uintptr
	RemoveLostFocus                   uintptr
	AddAcceleratorKeyPressed          uintptr
	RemoveAcceleratorKeyPressed       uintptr
	GetParentWindow                   uintptr
	PutParentWindow                   uintptr
	NotifyParentWindowPositionChanged uintptr
	Close                             uintptr
	GetCoreWebView2                   uintptr
}

type iCoreWebView2Controller struct {
	vtbl *iCoreWebView2ControllerVtbl
}

type iCoreWebView2Vtbl struct {
	iUnknownVtbl
	GetSettings                            uintptr
	GetSource                              uintptr
	Navigate                               uintptr
	NavigateToString                       uintptr
	AddNavigationStarting                  uintptr
	RemoveNavigationStarting               uintptr
	AddContentLoading                      uintptr
	RemoveContentLoading                   uintptr
	AddSourceChanged                       uintptr
	RemoveSourceChanged                    uintptr
	AddHistoryChanged                      uintptr
	RemoveHistoryChanged                   uintptr
	AddNavigationCompleted                 uintptr
	RemoveNavigationCompleted              uintptr
	AddFrameNavigationStarting             uintptr
	RemoveFrameNavigationStarting          uintptr
	AddFrameNavigationCompleted            uintptr
	RemoveFrameNavigationCompleted         uintptr
	AddScriptDialogOpening                 uintptr
	RemoveScriptDialogOpening              uintptr
	AddPermissionRequested                 uintptr
	RemovePermissionRequested              uintptr
	AddProcessFailed                       uintptr
	RemoveProcessFailed                    uintptr
	AddScriptToExecuteOnDocumentCreated    uintptr
	RemoveScriptToExecuteOnDocumentCreated uintptr
	ExecuteScript                          uintptr
	CapturePreview                         uintptr
	Reload                                 uintptr
	PostWebMessageAsJSON                   uintptr
	PostWebMessageAsString                 uintptr
	AddWebMessageReceived                  uintptr
	RemoveWebMessageReceived               uintptr
	CallDevToolsProtocolMethod             uintptr
	GetBrowserProcessID                    uintptr
	GetCanGoBack                           uintptr
	GetCanGoForward                        uintptr
	GoBack                                 uintptr
	GoForward                              uintptr
	GetDevToolsProtocolEventReceiver       uintptr
	Stop                                   uintptr
	AddNewWindowRequested                  uintptr
	RemoveNewWindowRequested               uintptr
}

type iCoreWebView2 struct {
	vtbl *iCoreWebView2Vtbl
}

type iCoreWebView2NewWindowRequestedEventArgsVtbl struct {
	iUnknownVtbl
	GetUri             uintptr
	PutNewWindow       uintptr
	GetNewWindow       uintptr
	PutHandled         uintptr
	GetHandled         uintptr
	GetIsUserInitiated uintptr
	GetDeferral        uintptr
	GetWindowFeatures  uintptr
}

type iCoreWebView2NewWindowRequestedEventArgs struct {
	vtbl *iCoreWebView2NewWindowRequestedEventArgsVtbl
}

type comCompletedVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	Invoke         uintptr
}

type comCompletedHandler struct {
	vtbl *comCompletedVtbl
}

// IFileOpenDialog & IShellItem COM layouts for native Windows folder chooser
type iFileOpenDialogVtbl struct {
	iUnknownVtbl
	Show                uintptr // IModalWindow::Show (slot 3)
	SetFileTypes        uintptr
	SetFileTypeIndex    uintptr
	GetFileTypeIndex    uintptr
	Advise              uintptr
	Unadvise            uintptr
	SetOptions          uintptr // slot 9
	GetOptions          uintptr // slot 10
	SetDefaultFolder    uintptr // slot 11
	SetFolder           uintptr // slot 12
	GetFolder           uintptr
	GetCurrentSelection uintptr
	SetFileName         uintptr
	GetFileName         uintptr
	SetTitle            uintptr // slot 17
	SetOkButtonLabel    uintptr // slot 18
	SetFileNameLabel    uintptr
	GetResult           uintptr // slot 20
}

type iFileOpenDialog struct {
	vtbl *iFileOpenDialogVtbl
}

type iShellItemVtbl struct {
	iUnknownVtbl
	BindToHandler  uintptr
	GetParent      uintptr
	GetDisplayName uintptr // slot 5
	GetAttributes  uintptr
	Compare        uintptr
}

type iShellItem struct {
	vtbl *iShellItemVtbl
}

type winFolderPickReq struct {
	initialDir string
	respCh     chan winFolderPickResp
}

type winFolderPickResp struct {
	path      string
	cancelled bool
	err       error
}

var (
	winMu           sync.Mutex
	winHwnd         atomic.Uintptr
	winAppIcon      uintptr
	winAppIconSm    uintptr
	winTrayIcon     uintptr
	winNotifyData   notifyIconDataW
	winController   *iCoreWebView2Controller
	winWebView      *iCoreWebView2
	winLaunchURL    string
	winCb           Callbacks
	winOnExit       func()
	winTrayRunning  = true
	winTrayPort     = 8000
	winTrayFolder   = "Downloads"
	winPickQueue    = make(chan winFolderPickReq, 1)
	envCallbackHold *comCompletedHandler
	ctlCallbackHold *comCompletedHandler
	newWinCbHold    *comCompletedHandler
)

var (
	// IID_IUnknown = {00000000-0000-0000-C000-000000000046}
	iidIUnknown = winGUID{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// IID_ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler = {4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}
	iidEnvCompletedHandler = winGUID{0x4E8A3389, 0xC9D8, 0x4BD2, [8]byte{0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D}}
	// IID_ICoreWebView2CreateCoreWebView2ControllerCompletedHandler = {6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}
	iidCtlCompletedHandler = winGUID{0x6C4819F3, 0xC9B7, 0x4260, [8]byte{0x81, 0x27, 0xC9, 0xF5, 0xBD, 0xE7, 0xF6, 0x8C}}
	// IID_ICoreWebView2NewWindowRequestedEventHandler = {D4C185FE-C81C-4989-97AF-2D3FA7AB5651}
	iidNewWindowRequestedHandler = winGUID{0xD4C185FE, 0xC81C, 0x4989, [8]byte{0x97, 0xAF, 0x2D, 0x3F, 0xA7, 0xAB, 0x56, 0x51}}
)

const (
	hrOK          = uintptr(0)
	hrNoInterface = uintptr(0x80004002)
	hrPointer     = uintptr(0x80004003)
)

func makeStrictQueryInterface(ownIID winGUID) uintptr {
	return syscall.NewCallback(func(this uintptr, riid *winGUID, ppv *uintptr) uintptr {
		if ppv == nil {
			return hrPointer
		}
		if riid == nil {
			*ppv = 0
			return hrPointer
		}
		if *riid == iidIUnknown || *riid == ownIID {
			*ppv = this
			return hrOK
		}
		*ppv = 0
		return hrNoInterface
	})
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func createWinIconFromPNG(pngBytes []byte, whiteTemplate bool) uintptr {
	sz, h, decoded, err := DecodeIconBGRA(pngBytes, whiteTemplate)
	if err != nil || sz <= 0 || h <= 0 || len(decoded) != sz*h {
		return 0
	}
	hdr := bitmapInfoHeader{
		BiSize:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:    int32(sz),
		BiHeight:   -int32(h), // top-down 32-bit BGRA
		BiPlanes:   1,
		BiBitCount: 32,
	}
	var bitsPtr unsafe.Pointer
	hbmColor, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&bitsPtr)), 0, 0)
	if hbmColor == 0 || bitsPtr == nil {
		return 0
	}
	pixels := unsafe.Slice((*uint32)(bitsPtr), sz*h)
	copy(pixels, decoded)

	rowBytes := ((sz + 31) / 32) * 4
	maskBytes := make([]byte, rowBytes*h)
	hbmMask, _, _ := procCreateBitmap.Call(uintptr(sz), uintptr(h), 1, 1, uintptr(unsafe.Pointer(&maskBytes[0])))
	ii := iconInfo{FIcon: 1, HbmMask: hbmMask, HbmColor: hbmColor}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	procDeleteObject.Call(hbmColor)
	if hbmMask != 0 {
		procDeleteObject.Call(hbmMask)
	}
	return hIcon
}

func createSiloWinIcon() uintptr {
	return createWinIconFromPNG(Icon32PNG, false)
}

func createSiloWinTrayIcon() uintptr {
	smCxSmIcon, _, _ := procGetSystemMetrics.Call(49) // SM_CXSMICON
	if smCxSmIcon > 0 && smCxSmIcon <= 16 {
		return createWinIconFromPNG(Tray16PNG, true)
	}
	if smCxSmIcon > 16 && smCxSmIcon <= 24 {
		return createWinIconFromPNG(Tray22PNG, true)
	}
	return createWinIconFromPNG(Tray32PNG, true)
}

func queryRegStringWithAccess(root syscall.Handle, subKey, valName string, extraAccess uintptr) string {
	var hKey syscall.Handle
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return ""
	}
	r0, _, _ := procRegOpenKeyExW.Call(uintptr(root), uintptr(unsafe.Pointer(subPtr)), 0, 0x20019|extraAccess, uintptr(unsafe.Pointer(&hKey)))
	if r0 != 0 {
		return ""
	}
	defer procRegCloseKey.Call(uintptr(hKey))

	valPtr, _ := syscall.UTF16PtrFromString(valName)
	var buf [512]uint16
	bufBytes := uint32(len(buf) * 2)
	var regType uint32
	r1, _, _ := procRegQueryValueExW.Call(
		uintptr(hKey),
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(unsafe.Pointer(&regType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufBytes)),
	)
	if r1 != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func locateEmbeddedWebView2DLL() string {
	archDir := "x64"
	if runtime.GOARCH == "arm64" {
		archDir = "arm64"
	} else if runtime.GOARCH == "386" {
		archDir = "x86"
	}
	if customDir := os.Getenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER"); customDir != "" {
		dll := filepath.Join(customDir, "EBWebView", archDir, "EmbeddedBrowserWebView.dll")
		if st, err := os.Stat(dll); err == nil && !st.IsDir() {
			return dll
		}
	}
	clientGUID := `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	const keyWow6432Key = 0x0200
	statePaths := []struct {
		root   syscall.Handle
		path   string
		access uintptr
	}{
		{syscall.HKEY_CURRENT_USER, `Software\Microsoft\EdgeUpdate\ClientState\` + clientGUID, 0},
		{syscall.HKEY_CURRENT_USER, `Software\Microsoft\EdgeUpdate\ClientState\` + clientGUID, keyWow6432Key},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\ClientState\` + clientGUID, 0},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + clientGUID, keyWow6432Key},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + clientGUID, 0},
	}
	for _, sp := range statePaths {
		if ebDir := queryRegStringWithAccess(sp.root, sp.path, "EBWebView", sp.access); ebDir != "" {
			dll := filepath.Join(ebDir, "EBWebView", archDir, "EmbeddedBrowserWebView.dll")
			if st, err := os.Stat(dll); err == nil && !st.IsDir() {
				return dll
			}
		}
	}
	regPaths := []struct {
		root   syscall.Handle
		path   string
		access uintptr
	}{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + clientGUID, 0},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + clientGUID, keyWow6432Key},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + clientGUID, 0},
		{syscall.HKEY_CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + clientGUID, 0},
	}
	for _, rp := range regPaths {
		loc := queryRegStringWithAccess(rp.root, rp.path, "location", rp.access)
		pv := queryRegStringWithAccess(rp.root, rp.path, "pv", rp.access)
		if loc != "" && pv != "" && pv != "0.0.0.0" {
			dll := filepath.Join(loc, pv, "EBWebView", archDir, "EmbeddedBrowserWebView.dll")
			if st, err := os.Stat(dll); err == nil && !st.IsDir() {
				return dll
			}
		}
	}
	// Fallback direct scan of standard Program Files locations
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		if base == "" {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(base, "Microsoft", "EdgeWebView", "Application", "*", "EBWebView", archDir, "EmbeddedBrowserWebView.dll"))
		if len(matches) > 0 {
			return matches[len(matches)-1]
		}
	}
	return ""
}

func controllerPutBounds(ctl *iCoreWebView2Controller, r winRECT) {
	if ctl == nil || ctl.vtbl == nil {
		return
	}
	if runtime.GOARCH == "arm64" {
		lo := uintptr(uint32(r.Left)) | (uintptr(uint32(r.Top)) << 32)
		hi := uintptr(uint32(r.Right)) | (uintptr(uint32(r.Bottom)) << 32)
		syscall.SyscallN(ctl.vtbl.PutBounds, uintptr(unsafe.Pointer(ctl)), lo, hi)
		return
	}
	syscall.SyscallN(ctl.vtbl.PutBounds, uintptr(unsafe.Pointer(ctl)), uintptr(unsafe.Pointer(&r)))
}

func resizeWebView2ToClient(hwnd uintptr) {
	if winController == nil || hwnd == 0 {
		return
	}
	var rc winRECT
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	controllerPutBounds(winController, rc)
}

func initWebView2InWindow(hwnd uintptr, targetURL string) error {
	dllPath := locateEmbeddedWebView2DLL()
	if dllPath == "" {
		return fmt.Errorf("Microsoft Edge WebView2 Runtime was not found on this Windows system")
	}
	dll, err := syscall.LoadDLL(dllPath)
	if err != nil {
		return err
	}
	createProc, err := dll.FindProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err != nil {
		return err
	}

	addRef := syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	release := syscall.NewCallback(func(this uintptr) uintptr { return 1 })

	newWinVtbl := &comCompletedVtbl{
		QueryInterface: makeStrictQueryInterface(iidNewWindowRequestedHandler),
		AddRef:         addRef,
		Release:        release,
		Invoke: syscall.NewCallback(func(this uintptr, sender *iCoreWebView2, args *iCoreWebView2NewWindowRequestedEventArgs) uintptr {
			if args == nil || args.vtbl == nil {
				return 0
			}
			var rawURI *uint16
			hr, _, _ := syscall.SyscallN(args.vtbl.GetUri, uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&rawURI)))
			if int32(hr) >= 0 && rawURI != nil {
				uri := syscall.UTF16ToString(unsafe.Slice(rawURI, 32768))
				procCoTaskMemFree.Call(uintptr(unsafe.Pointer(rawURI)))
				if uri != "" && winCb != nil {
					winCb.OpenExternalURL(uri)
				}
			}
			syscall.SyscallN(args.vtbl.PutHandled, uintptr(unsafe.Pointer(args)), 1)
			return 0
		}),
	}
	newWinCbHold = &comCompletedHandler{vtbl: newWinVtbl}

	ctlVtbl := &comCompletedVtbl{
		QueryInterface: makeStrictQueryInterface(iidCtlCompletedHandler),
		AddRef:         addRef,
		Release:        release,
		Invoke: syscall.NewCallback(func(this, hr uintptr, ctl *iCoreWebView2Controller) uintptr {
			if int32(hr) < 0 || ctl == nil {
				if winCb != nil {
					_ = os.WriteFile(filepath.Join(winCb.ConfigDir(), "webview2-error.txt"), []byte(fmt.Sprintf("CreateCoreWebView2Controller failed: HRESULT 0x%08X", uint32(hr))), 0o600)
				}
				return 0
			}
			syscall.SyscallN(ctl.vtbl.AddRef, uintptr(unsafe.Pointer(ctl)))
			winController = ctl
			syscall.SyscallN(ctl.vtbl.PutIsVisible, uintptr(unsafe.Pointer(ctl)), 1)
			resizeWebView2ToClient(hwnd)

			var wv *iCoreWebView2
			syscall.SyscallN(ctl.vtbl.GetCoreWebView2, uintptr(unsafe.Pointer(ctl)), uintptr(unsafe.Pointer(&wv)))
			if wv != nil {
				winWebView = wv
				var regToken int64
				syscall.SyscallN(
					wv.vtbl.AddNewWindowRequested,
					uintptr(unsafe.Pointer(wv)),
					uintptr(unsafe.Pointer(newWinCbHold)),
					uintptr(unsafe.Pointer(&regToken)),
				)
				syscall.SyscallN(wv.vtbl.Navigate, uintptr(unsafe.Pointer(wv)), uintptr(unsafe.Pointer(utf16Ptr(targetURL))))
			}
			return 0
		}),
	}
	ctlCallbackHold = &comCompletedHandler{vtbl: ctlVtbl}

	envVtbl := &comCompletedVtbl{
		QueryInterface: makeStrictQueryInterface(iidEnvCompletedHandler),
		AddRef:         addRef,
		Release:        release,
		Invoke: syscall.NewCallback(func(this, hr uintptr, env *iCoreWebView2Environment) uintptr {
			if int32(hr) < 0 || env == nil {
				if winCb != nil {
					_ = os.WriteFile(filepath.Join(winCb.ConfigDir(), "webview2-error.txt"), []byte(fmt.Sprintf("CreateCoreWebView2Environment failed: HRESULT 0x%08X", uint32(hr))), 0o600)
				}
				return 0
			}
			syscall.SyscallN(env.vtbl.CreateCoreWebView2Controller, uintptr(unsafe.Pointer(env)), hwnd, uintptr(unsafe.Pointer(ctlCallbackHold)))
			return 0
		}),
	}
	envCallbackHold = &comCompletedHandler{vtbl: envVtbl}

	cfgDir := ""
	if winCb != nil {
		cfgDir = winCb.ConfigDir()
	}
	if cfgDir == "" {
		cfgDir, _ = os.UserConfigDir()
		cfgDir = filepath.Join(cfgDir, "silo")
	}
	userDataDir := filepath.Join(cfgDir, "WebView2Data")
	_ = os.MkdirAll(userDataDir, 0o700)

	if os.Getenv("CI") != "" && os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") == "" {
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--no-sandbox --disable-gpu")
	}

	hr, _, _ := createProc.Call(
		1,
		0,
		uintptr(unsafe.Pointer(utf16Ptr(userDataDir))),
		0,
		uintptr(unsafe.Pointer(envCallbackHold)),
	)
	if int32(hr) < 0 {
		if cfgDir != "" {
			_ = os.WriteFile(filepath.Join(cfgDir, "webview2-error.txt"), []byte(fmt.Sprintf("CreateWebViewEnvironmentWithOptionsInternal sync call failed: HRESULT 0x%08X (dll=%s)", uint32(hr), dllPath)), 0o600)
		}
		return fmt.Errorf("CreateWebViewEnvironmentWithOptionsInternal failed (HRESULT 0x%X)", uint32(hr))
	}
	return nil
}

func refreshWinTrayTooltip(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	winMu.Lock()
	running := winTrayRunning
	port := winTrayPort
	folder := winTrayFolder
	winMu.Unlock()

	tip := fmt.Sprintf("Silo · Running on :%d (%s)", port, folder)
	if !running {
		tip = fmt.Sprintf("Silo · Stopped (%s)", folder)
	}
	u16, _ := syscall.UTF16FromString(tip)
	for i := range winNotifyData.SzTip {
		winNotifyData.SzTip[i] = 0
	}
	copy(winNotifyData.SzTip[:len(winNotifyData.SzTip)-1], u16)
	winNotifyData.UFlags = nifTip
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&winNotifyData)))
}

func showWinTrayContextMenu(hwnd uintptr) {
	winMu.Lock()
	running := winTrayRunning
	port := winTrayPort
	folder := winTrayFolder
	winMu.Unlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	statusTxt := fmt.Sprintf("Silo Running · Port %d", port)
	powerTxt := "Stop Server"
	if !running {
		statusTxt = fmt.Sprintf("Silo Stopped · Port %d", port)
		powerTxt = "Start Server"
	}

	procAppendMenuW.Call(hMenu, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(utf16Ptr(statusTxt))))
	procAppendMenuW.Call(hMenu, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(utf16Ptr("Folder: "+folder))))
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	procAppendMenuW.Call(hMenu, mfString, idTrayOpen, uintptr(unsafe.Pointer(utf16Ptr("Open Silo Window"))))
	procAppendMenuW.Call(hMenu, mfString, idTrayFolder, uintptr(unsafe.Pointer(utf16Ptr("Choose Folder…"))))
	procAppendMenuW.Call(hMenu, mfString, idTrayPower, uintptr(unsafe.Pointer(utf16Ptr(powerTxt))))
	procAppendMenuW.Call(hMenu, mfString, idTrayMount, uintptr(unsafe.Pointer(utf16Ptr("Mount in Explorer (WebDAV)"))))
	procAppendMenuW.Call(hMenu, mfString, idTrayBrowser, uintptr(unsafe.Pointer(utf16Ptr("Open Web UI in Browser"))))
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	procAppendMenuW.Call(hMenu, mfString, idTrayQuit, uintptr(unsafe.Pointer(utf16Ptr("Quit Silo"))))

	var pt winPOINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
}

func showWinFolderDialogOnUIThread(hwnd uintptr, initialDir string) (string, bool, error) {
	// CLSID_FileOpenDialog = {DC1C5A9C-E88A-4dde-A5A1-60F82A20AEF7}
	clsid := winGUID{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	// IID_IFileOpenDialog  = {D57C7288-D4AD-4768-BE02-9D969532D960}
	iid := winGUID{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}

	var dlg *iFileOpenDialog
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsid)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&dlg)),
	)
	if int32(hr) < 0 || dlg == nil {
		if winCb != nil {
			p, c, _, err := winCb.FallbackPickFolder(initialDir)
			return p, c, err
		}
		return "", false, nil
	}
	defer syscall.SyscallN(dlg.vtbl.Release, uintptr(unsafe.Pointer(dlg)))

	var opts uint32
	syscall.SyscallN(dlg.vtbl.GetOptions, uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&opts)))
	syscall.SyscallN(dlg.vtbl.SetOptions, uintptr(unsafe.Pointer(dlg)), uintptr(opts|fosPickFolders|fosForceFileSystem))
	syscall.SyscallN(dlg.vtbl.SetTitle, uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(utf16Ptr("Choose Folder to Share with Silo"))))
	syscall.SyscallN(dlg.vtbl.SetOkButtonLabel, uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(utf16Ptr("Share Folder"))))

	if initialDir != "" {
		if st, err := os.Stat(initialDir); err == nil && st.IsDir() && procSHCreateItemFromParsingName.Find() == nil {
			// IID_IShellItem = {43826D1E-E718-42EE-BC55-A1E261C37BFE}
			iidShellItem := winGUID{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
			var initItem *iShellItem
			shr, _, _ := procSHCreateItemFromParsingName.Call(
				uintptr(unsafe.Pointer(utf16Ptr(filepath.Clean(initialDir)))),
				0,
				uintptr(unsafe.Pointer(&iidShellItem)),
				uintptr(unsafe.Pointer(&initItem)),
			)
			if int32(shr) >= 0 && initItem != nil {
				syscall.SyscallN(dlg.vtbl.SetFolder, uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(initItem)))
				syscall.SyscallN(initItem.vtbl.Release, uintptr(unsafe.Pointer(initItem)))
			}
		}
	}

	showHR, _, _ := syscall.SyscallN(dlg.vtbl.Show, uintptr(unsafe.Pointer(dlg)), hwnd)
	if int32(showHR) < 0 {
		return "", true, nil
	}
	var item *iShellItem
	resHR, _, _ := syscall.SyscallN(dlg.vtbl.GetResult, uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&item)))
	if int32(resHR) < 0 || item == nil {
		return "", true, nil
	}
	defer syscall.SyscallN(item.vtbl.Release, uintptr(unsafe.Pointer(item)))

	var pszPath *uint16
	dnHR, _, _ := syscall.SyscallN(item.vtbl.GetDisplayName, uintptr(unsafe.Pointer(item)), sigdnFileSysPath, uintptr(unsafe.Pointer(&pszPath)))
	if int32(dnHR) < 0 || pszPath == nil {
		return "", true, nil
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pszPath)))

	u16Slice := unsafe.Slice(pszPath, 32768)
	return filepath.Clean(syscall.UTF16ToString(u16Slice)), false, nil
}

func siloWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmGetMinMaxInfo:
		if lParam != 0 {
			var mmi minMaxInfo
			sz := unsafe.Sizeof(mmi)
			procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&mmi)), lParam, sz)
			mmi.PtMinTrackSize.X = 1024
			mmi.PtMinTrackSize.Y = 760
			procRtlMoveMemory.Call(lParam, uintptr(unsafe.Pointer(&mmi)), sz)
		}
		return 0
	case wmSize:
		resizeWebView2ToClient(hwnd)
		return 0
	case wmClose:
		// Hide window to Windows System Tray instead of quitting
		procShowWindow.Call(hwnd, swHide)
		return 0
	case wmFocusWindow:
		procShowWindow.Call(hwnd, swRestore)
		procShowWindow.Call(hwnd, swShow)
		procSetForegroundWindow.Call(hwnd)
		return 0
	case wmPickFolderReq:
		select {
		case req := <-winPickQueue:
			p, c, err := showWinFolderDialogOnUIThread(hwnd, req.initialDir)
			req.respCh <- winFolderPickResp{path: p, cancelled: c, err: err}
		default:
		}
		return 0
	case wmTrayCallback:
		ev := uint32(lParam & 0xFFFF)
		if ev == wmLButtonUp || ev == wmLButtonDblClk {
			procShowWindow.Call(hwnd, swRestore)
			procShowWindow.Call(hwnd, swShow)
			procSetForegroundWindow.Call(hwnd)
		} else if ev == wmRButtonUp {
			showWinTrayContextMenu(hwnd)
		}
		return 0
	case wmCommand:
		cmdID := int(wParam & 0xFFFF)
		switch cmdID {
		case idTrayOpen:
			procShowWindow.Call(hwnd, swRestore)
			procShowWindow.Call(hwnd, swShow)
			procSetForegroundWindow.Call(hwnd)
		case idTrayFolder:
			if winCb != nil {
				go winCb.TrayPickAndApplyFolder()
			}
		case idTrayPower:
			if winCb != nil {
				go winCb.TrayTogglePower()
			}
		case idTrayMount:
			if winCb != nil {
				go winCb.TrayMountWebDAV()
			}
		case idTrayBrowser:
			if winCb != nil {
				go winCb.TrayOpenBrowser()
			}
		case idTrayQuit:
			procPostMessageW.Call(hwnd, wmQuitApp, 0, 0)
		}
		return 0
	case wmQuitApp:
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&winNotifyData)))
		var browserPID uint32
		if winWebView != nil {
			syscall.SyscallN(winWebView.vtbl.GetBrowserProcessID, uintptr(unsafe.Pointer(winWebView)), uintptr(unsafe.Pointer(&browserPID)))
			winWebView = nil
		}
		if winController != nil {
			syscall.SyscallN(winController.vtbl.Close, uintptr(unsafe.Pointer(winController)))
			winController = nil
		}
		waitForWebView2BrowserExit(browserPID)
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		winHwnd.Store(0)
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&winNotifyData)))
		if winOnExit != nil {
			fn := winOnExit
			winOnExit = nil
			fn()
		}
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func HasEmbeddedWebView() bool {
	return true
}

func PickerAvailable(_ Callbacks) bool {
	return true
}

func Run(ctx context.Context, launchURL string, cb Callbacks, onExit func()) error {
	_ = procSetProcessDpiAwarenessContext.Find()
	if procSetProcessDpiAwarenessContext.Find() == nil {
		procSetProcessDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
	procCoInitializeEx.Call(0, coinitApartmentThreaded)

	winCb = cb
	winOnExit = onExit
	winLaunchURL = launchURL
	winAppIcon = createSiloWinIcon()
	winAppIconSm = createWinIconFromPNG(Icon16PNG, false)
	if winAppIconSm == 0 {
		winAppIconSm = winAppIcon
	}
	winTrayIcon = createSiloWinTrayIcon()
	if winTrayIcon == 0 {
		winTrayIcon = winAppIcon
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	clsName := utf16Ptr("SiloNativeDesktopWindowClass")

	wc := wndClassExW{
		Size:       uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:    syscall.NewCallback(siloWndProc),
		Instance:   hInst,
		Icon:       winAppIcon,
		IconSm:     winAppIconSm,
		Cursor:     cursor,
		Background: 6,
		ClassName:  clsName,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winStyle := uintptr(wsOverlappedWindow | wsVisible)
	showCmd := uintptr(swShow)
	if os.Getenv("SILO_DESKTOP_BACKGROUND") == "1" {
		showCmd = uintptr(swShowNoActivate)
	}

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(utf16Ptr("Silo"))),
		winStyle,
		cwUseDefault, cwUseDefault, 1280, 960,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %v", err)
	}
	winHwnd.Store(hwnd)

	// Register System Tray icon (white template variant)
	winNotifyData = notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		Hwnd:             hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: wmTrayCallback,
		HIcon:            winTrayIcon,
	}
	u16Tip, _ := syscall.UTF16FromString("Silo")
	copy(winNotifyData.SzTip[:], u16Tip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&winNotifyData)))
	refreshWinTrayTooltip(hwnd)

	procShowWindow.Call(hwnd, showCmd)
	procUpdateWindow.Call(hwnd)

	go func() {
		<-ctx.Done()
		RequestQuit()
	}()

	if err := initWebView2InWindow(hwnd, launchURL); err != nil {
		if os.Getenv("SILO_DESKTOP_NO_MODAL_ERR") != "1" && os.Getenv("SILO_DESKTOP_BACKGROUND") != "1" && os.Getenv("CI") == "" {
			msg := "Microsoft Edge WebView2 Runtime is required to display the Silo desktop window.\n\nInstall WebView2 Runtime from:\nhttps://go.microsoft.com/fwlink/p/?LinkId=2124703"
			procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(msg))), uintptr(unsafe.Pointer(utf16Ptr("Silo — WebView2 Required"))), 0x00000030)
		}
	}

	var m winMSG
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func waitForWebView2BrowserExit(pid uint32) {
	if pid == 0 {
		return
	}
	const processSynchronize = 0x00100000
	h, _, _ := procOpenProcess.Call(processSynchronize, 0, uintptr(pid))
	if h != 0 {
		procWaitForSingleObject.Call(h, 2500)
		procCloseHandle.Call(h)
	}
	time.Sleep(150 * time.Millisecond)
}

func RequestQuit() {
	if h := winHwnd.Load(); h != 0 {
		procPostMessageW.Call(h, wmQuitApp, 0, 0)
	}
}

func FocusWindow() {
	if h := winHwnd.Load(); h != 0 {
		procPostMessageW.Call(h, wmFocusWindow, 0, 0)
	}
}

func UpdateTrayState(running bool, port int, folder string) {
	winMu.Lock()
	winTrayRunning = running
	winTrayPort = port
	winTrayFolder = folder
	winMu.Unlock()
	if h := winHwnd.Load(); h != 0 {
		refreshWinTrayTooltip(h)
	}
}

func PickFolderModal(cb Callbacks, initialDir string) (string, bool, bool, error) {
	h := winHwnd.Load()
	if h == 0 {
		if cb != nil {
			return cb.FallbackPickFolder(initialDir)
		}
		return "", false, false, nil
	}
	respCh := make(chan winFolderPickResp, 1)
	winPickQueue <- winFolderPickReq{initialDir: initialDir, respCh: respCh}
	procPostMessageW.Call(h, wmPickFolderReq, 0, 0)
	res := <-respCh
	return res.path, res.cancelled, true, res.err
}
