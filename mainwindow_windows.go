//go:build windows

package main

import (
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/PaulRychkov/pomodoro/internal/widget"
)

const (
	wailsWindowClass        = "wailsWindow"
	swShowMinimized         = 2
	swMinimize              = 6
	eventForeground         = 0x0003
	eventMinimizeEnd        = 0x0017
	outOfContext            = 0
	swShowNoActivate        = 4
	swShowMinNoActive       = 7
	monitorDefaultToNearest = 2
	monitorDefaultToNull    = 0
	mainGrabCSS             = 16
	foregroundPoll          = 50 * time.Millisecond
	swpNoSize               = 0x0001
	swpNoMove               = 0x0002
	swpNoActivate           = 0x0010
	swpShowWindow           = 0x0040
	swpAsyncWindowPos       = 0x4000
	wmNull                  = 0x0000
	wmSetFocus              = 0x0007
	smtoAbortIfHung         = 0x0002
	smtoErrorOnExit         = 0x0020
	swpNoOwnerZOrder        = 0x0200
	swpNoZOrder             = 0x0004
	vkLButton               = 0x01
	keyDownBit              = 0x8000
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procIsIconic                 = user32.NewProc("IsIconic")
	procShowWindowAsync          = user32.NewProc("ShowWindowAsync")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetWindowPlacement       = user32.NewProc("GetWindowPlacement")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procSendMessageTimeoutW      = user32.NewProc("SendMessageTimeoutW")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procIsWindow                 = user32.NewProc("IsWindow")
	procSetWinEventHook          = user32.NewProc("SetWinEventHook")
	procGetGUIThreadInfo         = user32.NewProc("GetGUIThreadInfo")

	hwndNoTopmost = ^uintptr(1)

	ownWindowMu   sync.Mutex
	ownWindowHwnd uintptr
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type guiThreadInfo struct {
	CbSize    uint32
	Flags     uint32
	Active    uintptr
	Focus     uintptr
	Capture   uintptr
	MenuOwner uintptr
	MoveSize  uintptr
	Caret     uintptr
	RcCaret   winRect
}

type windowPlacementInfo struct {
	Length           uint32
	Flags            uint32
	ShowCmd          uint32
	PtMinPosition    winPoint
	PtMaxPosition    winPoint
	RcNormalPosition winRect
}

func ownWindow() uintptr {
	ownWindowMu.Lock()
	defer ownWindowMu.Unlock()
	if ownWindowHwnd != 0 {
		return ownWindowHwnd
	}
	pid := uint32(os.Getpid())
	className := make([]uint16, 64)
	var found uintptr
	callback := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var owner uint32
		_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		if owner != pid {
			return 1
		}
		n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&className[0])), uintptr(len(className)))
		if syscall.UTF16ToString(className[:n]) != wailsWindowClass {
			return 1
		}
		found = hwnd
		return 0
	})
	_, _, _ = procEnumWindows.Call(callback, 0)
	ownWindowHwnd = found
	return found
}

func isIconic(hwnd uintptr) bool {
	iconic, _, _ := procIsIconic.Call(hwnd)
	return iconic != 0
}

func showWindowAsync(hwnd uintptr, cmd uintptr) {
	_, _, _ = procShowWindowAsync.Call(hwnd, cmd)
}

func setWindowPosAsync(hwnd, after uintptr, r winRect, flags uintptr) bool {
	ok, _, _ := procSetWindowPos.Call(hwnd, after, uintptr(int(r.Left)), uintptr(int(r.Top)),
		uintptr(int(r.Right-r.Left)), uintptr(int(r.Bottom-r.Top)), flags|swpNoActivate|swpAsyncWindowPos)
	return ok != 0
}

func tuckMain() {
	hwnd := ownWindow()
	if hwnd == 0 || (isIconic(hwnd) && windowShown()) {
		return
	}
	cmd := uintptr(swShowMinNoActive)
	if foregroundWindow() == hwnd {
		cmd = swMinimize
	}
	showWindowAsync(hwnd, cmd)
}

func mainInFront() bool {
	hwnd := ownWindow()
	return hwnd != 0 && windowShown() && !isIconic(hwnd) && foregroundWindow() == hwnd
}

func giveKeysToPage() {
	hwnd := ownWindow()
	if hwnd == 0 || foregroundWindow() != hwnd {
		return
	}
	info := guiThreadInfo{CbSize: uint32(unsafe.Sizeof(guiThreadInfo{}))}
	ok, _, _ := procGetGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	if ok != 0 && info.Focus != 0 && info.Focus != hwnd {
		return
	}
	_, _, _ = procPostMessageW.Call(hwnd, wmSetFocus, 0, 0)
}

func mainWindowSpot() widget.Point {
	r, _ := windowRect(ownWindow())
	return widget.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
}

func watchMainFront(came func()) {
	callback := syscall.NewCallback(func(_, _, hwnd, object, _, _, _ uintptr) uintptr {
		if object == 0 && hwnd == ownWindow() {
			go came()
		}
		return 0
	})
	for _, event := range []uintptr{eventForeground, eventMinimizeEnd} {
		_, _, _ = procSetWinEventHook.Call(event, event, 0, callback, uintptr(os.Getpid()), 0, outOfContext)
	}
}

func windowRect(hwnd uintptr) (winRect, bool) {
	var r winRect
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r, ok != 0
}

func monitorOf(hwnd uintptr) (monitorInfo, bool) {
	monitor, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	info := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info)))
	return info, ok != 0
}

func windowScale(hwnd uintptr) float64 {
	if procGetDpiForWindow.Find() != nil {
		return 1
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 1
	}
	return float64(dpi) / 96
}

type windowPlacement struct {
	rect      winRect
	minimised bool
	valid     bool
}

func savePlacement() windowPlacement {
	hwnd := ownWindow()
	if hwnd == 0 {
		return windowPlacement{}
	}
	pl := windowPlacementInfo{Length: uint32(unsafe.Sizeof(windowPlacementInfo{}))}
	if ok, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&pl))); ok == 0 {
		return windowPlacement{}
	}
	minimised := pl.ShowCmd == swShowMinimized || isIconic(hwnd)
	if !minimised {
		if r, ok := windowRect(hwnd); ok {
			return windowPlacement{rect: r, valid: true}
		}
	}
	r := pl.RcNormalPosition
	if info, ok := monitorOf(hwnd); ok {
		dx, dy := info.RcWork.Left-info.RcMonitor.Left, info.RcWork.Top-info.RcMonitor.Top
		r = winRect{Left: r.Left + dx, Top: r.Top + dy, Right: r.Right + dx, Bottom: r.Bottom + dy}
	}
	return windowPlacement{rect: r, minimised: minimised, valid: true}
}

func restoreMainWindow(p windowPlacement, center, belowForeground bool) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	info, ok := monitorOf(hwnd)
	if !ok {
		return false
	}
	scale := windowScale(hwnd)
	var w, h int32
	if p.valid {
		w, h = p.rect.Right-p.rect.Left, p.rect.Bottom-p.rect.Top
	}
	w, h = saneMainSize(w, h, scale)
	work := info.RcWork
	x, y := work.Left+(work.Right-work.Left-w)/2, work.Top+(work.Bottom-work.Top-h)/2
	if !center && p.valid && sameSize(p.rect, w, h) && pointOnScreen((p.rect.Left+p.rect.Right)/2, p.rect.Top+scaled(mainGrabCSS, scale)) {
		x, y = p.rect.Left, p.rect.Top
	}
	if isIconic(hwnd) && !p.minimised {
		showWindowAsync(hwnd, swShowNoActivate)
	}
	after := hwndNoTopmost
	if belowForeground {
		if fg, _, _ := procGetForegroundWindow.Call(); fg != 0 && fg != hwnd {
			_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpAsyncWindowPos)
			after = fg
		}
	}
	placed := setWindowPosAsync(hwnd, after, winRect{Left: x, Top: y, Right: x + w, Bottom: y + h}, swpShowWindow)
	if p.minimised {
		showWindowAsync(hwnd, swShowMinNoActive)
	}
	return placed
}

func sameSize(r winRect, w, h int32) bool {
	return r.Right-r.Left == w && r.Bottom-r.Top == h
}

func uiResponds(timeoutMs uint32) (responsive, known bool) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false, false
	}
	var result uintptr
	ok, _, _ := procSendMessageTimeoutW.Call(hwnd, wmNull, 0, 0, smtoAbortIfHung|smtoErrorOnExit, uintptr(timeoutMs), uintptr(unsafe.Pointer(&result)))
	return ok != 0, true
}

func leftButtonDown() bool {
	state, _, _ := procGetAsyncKeyState.Call(vkLButton)
	return state&keyDownBit != 0
}

func pointOnScreen(x, y int32) bool {
	m, _, _ := procMonitorFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, monitorDefaultToNull)
	return m != 0
}

func placementFromRect(r screenRect) windowPlacement {
	return windowPlacement{rect: winRect{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}, valid: r.Right > r.Left && r.Bottom > r.Top}
}

func placementRect(p windowPlacement) (screenRect, bool) {
	if !p.valid || p.rect.Right <= p.rect.Left || p.rect.Bottom <= p.rect.Top {
		return screenRect{}, false
	}
	return screenRect{Left: p.rect.Left, Top: p.rect.Top, Right: p.rect.Right, Bottom: p.rect.Bottom}, true
}

func visibleMainPlacement() (windowPlacement, bool) {
	hwnd := ownWindow()
	if hwnd == 0 || isIconic(hwnd) {
		return windowPlacement{}, false
	}
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return windowPlacement{}, false
	}
	r, ok := windowRect(hwnd)
	if !ok {
		return windowPlacement{}, false
	}
	if w, h := saneMainSize(r.Right-r.Left, r.Bottom-r.Top, windowScale(hwnd)); !sameSize(r, w, h) {
		return windowPlacement{}, false
	}
	return windowPlacement{rect: r, valid: true}, true
}

func placeMainAtStart(p windowPlacement) bool {
	hwnd := ownWindow()
	if hwnd == 0 || !p.valid {
		return false
	}
	scale := windowScale(hwnd)
	w, h := saneMainSize(p.rect.Right-p.rect.Left, p.rect.Bottom-p.rect.Top, scale)
	if !sameSize(p.rect, w, h) || !pointOnScreen((p.rect.Left+p.rect.Right)/2, p.rect.Top+scaled(mainGrabCSS, scale)) {
		return false
	}
	ok, _, _ := procSetWindowPos.Call(hwnd, 0, uintptr(int(p.rect.Left)), uintptr(int(p.rect.Top)), uintptr(int(w)), uintptr(int(h)),
		swpNoZOrder|swpNoOwnerZOrder|swpNoActivate)
	return ok != 0
}

func foregroundWindow() uintptr {
	fg, _, _ := procGetForegroundWindow.Call()
	return fg
}

func keepForeground(prev uintptr, d time.Duration) bool {
	own := ownWindow()
	if prev == 0 || own == 0 || prev == own {
		return false
	}
	returned := false
	for deadline := time.Now().Add(d); time.Now().Before(deadline); time.Sleep(foregroundPoll) {
		if leftButtonDown() {
			return returned
		}
		if alive, _, _ := procIsWindow.Call(prev); alive == 0 {
			return returned
		}
		if foregroundWindow() == own {
			_, _, _ = procSetForegroundWindow.Call(prev)
			returned = true
		}
	}
	return returned
}
