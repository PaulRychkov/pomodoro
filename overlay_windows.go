//go:build windows

package main

import (
	"math"
	"os"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wailsWindowClass        = "wailsWindow"
	swShowMinimized         = 2
	swShowNoActivate        = 4
	swShowMinNoActive       = 7
	monitorDefaultToNearest = 2
	swpNoSize               = 0x0001
	swpNoMove               = 0x0002
	swpNoActivate           = 0x0010
	swpShowWindow           = 0x0040
	swpAsyncWindowPos       = 0x4000
	gwlExStyle              = -20
	wsExNoActivate          = 0x08000000
	wmNull                  = 0x0000
	smtoAbortIfHung         = 0x0002
	smtoErrorOnExit         = 0x0020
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
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procSendMessageTimeoutW      = user32.NewProc("SendMessageTimeoutW")

	hwndTopmost   = ^uintptr(0)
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

func showWithoutActivation() {
	hwnd := ownWindow()
	if hwnd != 0 && isIconic(hwnd) {
		showWindowAsync(hwnd, swShowNoActivate)
	}
}

func placeAtTopCenter(width, height int, hiddenFraction float64) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	info, ok := monitorOf(hwnd)
	if !ok {
		return false
	}
	scale := windowScale(hwnd)
	w, h := scaled(width, scale), scaled(height, scale)
	screen := info.RcMonitor
	x := screen.Left + (screen.Right-screen.Left-w)/2
	y := screen.Top - int32(math.Round(float64(h)*hiddenFraction))
	return setWindowPosAsync(hwnd, hwndTopmost, winRect{Left: x, Top: y, Right: x + w, Bottom: y + h}, swpShowWindow)
}

func cursorOverOwnWindow() (inside, known bool) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false, false
	}
	window, ok := windowRect(hwnd)
	if !ok {
		return false, false
	}
	var p winPoint
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return false, false
	}
	return p.X >= window.Left && p.X < window.Right && p.Y >= window.Top && p.Y < window.Bottom, true
}

func resizeKeepingTopCenter(width, height int) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	window, ok := windowRect(hwnd)
	if !ok {
		return false
	}
	scale := windowScale(hwnd)
	w, h := scaled(width, scale), scaled(height, scale)
	x := (window.Left+window.Right)/2 - w/2
	return setWindowPosAsync(hwnd, hwndTopmost, winRect{Left: x, Top: window.Top, Right: x + w, Bottom: window.Top + h}, swpShowWindow)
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
	if !center && p.valid && sameSize(p.rect, w, h) {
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

func setNoActivate(on bool) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return
	}
	index := int32(gwlExStyle)
	idx := uintptr(index)
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, idx)
	next := style &^ wsExNoActivate
	if on {
		next = style | wsExNoActivate
	}
	if next != style {
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, idx, next)
	}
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
