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
	monitorDefaultToNearest = 2
	swpNoSize               = 0x0001
	swpNoActivate           = 0x0010
	swpShowWindow           = 0x0040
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

	hwndTopmost = ^uintptr(0)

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
