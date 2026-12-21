//go:build windows

package widget

import (
	"syscall"
	"unsafe"
)

const (
	wsPopup             = 0x80000000
	wsExTopmost         = 0x00000008
	wsExToolWindow      = 0x00000080
	wsExLayered         = 0x00080000
	wsExNoActivate      = 0x08000000
	csDoubleClicks      = 0x0008
	gwlExStyle          = -20
	gwHwndPrev          = 3
	swHide              = 0
	swShowNoActivate    = 4
	swpNoSize           = 0x0001
	swpNoMove           = 0x0002
	swpNoZOrder         = 0x0004
	swpNoActivate       = 0x0010
	swpNoOwnerZOrder    = 0x0200
	ulwAlpha            = 2
	acSrcAlpha          = 1
	mouseActivateNone   = 3
	trackLeave          = 0x00000002
	monitorNone         = 0
	monitorNearest      = 2
	abortIfHung         = 0x0002
	errorOnExit         = 0x0020
	cursorArrow         = 32512
	cursorMove          = 32646
	cursorHand          = 32649
	wmNull              = 0x0000
	wmDestroy           = 0x0002
	wmClose             = 0x0010
	wmSettingChange     = 0x001A
	wmSetCursor         = 0x0020
	wmMouseActivate     = 0x0021
	wmDisplayChange     = 0x007E
	wmTimer             = 0x0113
	wmMouseMove         = 0x0200
	wmLeftDown          = 0x0201
	wmLeftUp            = 0x0202
	wmLeftDouble        = 0x0203
	wmCaptureChanged    = 0x0215
	wmMouseLeave        = 0x02A3
	wmDpiChanged        = 0x02E0
	wmRefresh           = 0x8000 + 1
	wmFrame             = 0x8000 + 2
	maxWindowsAbove     = 256
	defaultDpi          = 96
	perMonitorAwareV2   = ^uintptr(3)
	widgetClass         = "PomodoroWidget"
	effectiveDpi        = 0
	dibRgbColors        = 0
	systemFontsFallback = `C:\Windows\Fonts`
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")

	procGetModuleHandle       = kernel32.NewProc("GetModuleHandleW")
	procRegisterClass         = user32.NewProc("RegisterClassExW")
	procUnregisterClass       = user32.NewProc("UnregisterClassW")
	procCreateWindow          = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procDefWindowProc         = user32.NewProc("DefWindowProcW")
	procGetMessage            = user32.NewProc("GetMessageW")
	procDispatchMessage       = user32.NewProc("DispatchMessageW")
	procPostMessage           = user32.NewProc("PostMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procSendMessageTimeout    = user32.NewProc("SendMessageTimeoutW")
	procShowWindow            = user32.NewProc("ShowWindow")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procGetWindow             = user32.NewProc("GetWindow")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procGetWindowLong         = user32.NewProc("GetWindowLongPtrW")
	procUpdateLayered         = user32.NewProc("UpdateLayeredWindow")
	procGetCursorPos          = user32.NewProc("GetCursorPos")
	procSetCapture            = user32.NewProc("SetCapture")
	procReleaseCapture        = user32.NewProc("ReleaseCapture")
	procTrackMouseEvent       = user32.NewProc("TrackMouseEvent")
	procSetTimer              = user32.NewProc("SetTimer")
	procKillTimer             = user32.NewProc("KillTimer")
	procLoadCursor            = user32.NewProc("LoadCursorW")
	procSetCursor             = user32.NewProc("SetCursor")
	procMonitorFromPoint      = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfo        = user32.NewProc("GetMonitorInfoW")
	procSetThreadDpiAwareness = user32.NewProc("SetThreadDpiAwarenessContext")
	procGetDpiForMonitor      = shcore.NewProc("GetDpiForMonitor")
	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	hwndTopmost               = ^uintptr(0)
)

type windowClass struct {
	Size, Style            uint32
	Proc                   uintptr
	ClassExtra, WndExtra   int32
	Instance, Icon, Cursor uintptr
	Background             uintptr
	Menu, Name             *uint16
	SmallIcon              uintptr
}

type threadMessage struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	At      Point
}

type trackEvent struct {
	Size, Flags uint32
	Hwnd        uintptr
	HoverTime   uint32
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work Box
	Flags         uint32
}

type bitmapInfo struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	Used, Important              uint32
	Colors                       [1]uint32
}

type blendFunction struct {
	Op, Flags, Alpha, Format byte
}

type extent struct {
	CX, CY int32
}

func packed(p Point) uintptr {
	return uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32
}

func cursorAt() (Point, bool) {
	var p Point
	ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

func screenAt(p Point, fallback uintptr) (Box, float64, bool) {
	monitor, _, _ := procMonitorFromPoint.Call(packed(p), fallback)
	if monitor == 0 {
		return Box{}, 0, false
	}
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return Box{}, 0, false
	}
	var dpiX, dpiY uint32
	if procGetDpiForMonitor.Find() == nil {
		_, _, _ = procGetDpiForMonitor.Call(monitor, effectiveDpi, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
	}
	if dpiX == 0 {
		dpiX = defaultDpi
	}
	return info.Monitor, float64(dpiX) / defaultDpi, true
}

func windowBox(hwnd uintptr) (Box, bool) {
	var b Box
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&b)))
	return b, ok != 0
}

func topmost(hwnd uintptr) bool {
	index := int32(gwlExStyle)
	style, _, _ := procGetWindowLong.Call(hwnd, uintptr(index))
	return style&wsExTopmost != 0
}

func visible(hwnd uintptr) bool {
	v, _, _ := procIsWindowVisible.Call(hwnd)
	return v != 0
}

func coveredByTopmost(hwnd uintptr, body Box, screen Box) bool {
	probe := Point{X: (body.Left + body.Right) / 2, Y: max((body.Top+body.Bottom)/2, screen.Top+2)}
	above := hwnd
	for range maxWindowsAbove {
		next, _, _ := procGetWindow.Call(above, gwHwndPrev)
		if next == 0 {
			return false
		}
		above = next
		if !visible(next) {
			continue
		}
		if !topmost(next) {
			return false
		}
		if b, ok := windowBox(next); ok && b.Width() >= body.Width() && b.contains(probe) {
			return true
		}
	}
	return false
}
