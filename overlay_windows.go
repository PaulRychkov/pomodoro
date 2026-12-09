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
	swShowNoActivate        = 4
	swShowMinNoActive       = 7
	monitorDefaultToNearest = 2
	swpNoSize               = 0x0001
	swpNoMove               = 0x0002
	swpNoActivate           = 0x0010
	swpShowWindow           = 0x0040
	gwlExStyle              = -20
	wsExNoActivate          = 0x08000000
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procIsIconic                 = user32.NewProc("IsIconic")
	procShowWindow               = user32.NewProc("ShowWindow")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")

	hwndTopmost   = ^uintptr(0)
	hwndNoTopmost = ^uintptr(1)

	ownWindowOnce sync.Once
	ownWindowHwnd uintptr
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

func ownWindow() uintptr {
	ownWindowOnce.Do(func() {
		pid := uint32(os.Getpid())
		className := make([]uint16, 64)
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
			ownWindowHwnd = hwnd
			return 0
		})
		_, _, _ = procEnumWindows.Call(callback, 0)
	})
	return ownWindowHwnd
}

func showWithoutActivation() {
	hwnd := ownWindow()
	if hwnd == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swShowNoActivate)
	}
}

func placeAtTopCenter(hiddenFraction float64) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	var window winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&window))); ok == 0 {
		return false
	}
	monitor, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	info := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	width := window.Right - window.Left
	height := window.Bottom - window.Top
	screen := info.RcMonitor
	x := int(screen.Left + (screen.Right-screen.Left-width)/2)
	y := int(screen.Top) - int(math.Round(float64(height)*hiddenFraction))
	ok, _, _ := procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoActivate|swpShowWindow)
	return ok != 0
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

func cursorOverOwnWindow() (inside, known bool) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false, false
	}
	var window winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&window))); ok == 0 {
		return false, false
	}
	var p struct{ X, Y int32 }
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
	var window winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&window))); ok == 0 {
		return false
	}
	scale := windowScale(hwnd)
	w := int(math.Round(float64(width) * scale))
	h := int(math.Round(float64(height) * scale))
	x := int(window.Left+window.Right)/2 - w/2
	ok, _, _ := procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(int(window.Top)), uintptr(w), uintptr(h), swpNoActivate|swpShowWindow)
	return ok != 0
}
func dropTopmost() {
	hwnd := ownWindow()
	if hwnd == 0 {
		return
	}
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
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
	var r winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return windowPlacement{}
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	return windowPlacement{rect: r, minimised: iconic != 0, valid: true}
}

func restorePlacement(p windowPlacement) bool {
	hwnd := ownWindow()
	if hwnd == 0 || !p.valid {
		return false
	}
	after := hwndNoTopmost
	if fg, _, _ := procGetForegroundWindow.Call(); fg != 0 && fg != hwnd {
		after = fg
	}
	r := p.rect
	ok, _, _ := procSetWindowPos.Call(hwnd, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	if ok != 0 {
		ok, _, _ = procSetWindowPos.Call(hwnd, after, uintptr(int(r.Left)), uintptr(int(r.Top)),
			uintptr(int(r.Right-r.Left)), uintptr(int(r.Bottom-r.Top)), swpNoActivate)
	}
	if p.minimised {
		_, _, _ = procShowWindow.Call(hwnd, swShowMinNoActive)
	}
	return ok != 0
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
