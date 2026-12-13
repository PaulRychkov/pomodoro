//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	gdi32                = windows.NewLazySystemDLL("gdi32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procShowWindow       = user32.NewProc("ShowWindow")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procBeginPaint       = user32.NewProc("BeginPaint")
	procEndPaint         = user32.NewProc("EndPaint")
	procFillRect         = user32.NewProc("FillRect")
	procInvalidateRect   = user32.NewProc("InvalidateRect")
	procSetTimer         = user32.NewProc("SetTimer")
	procDrawTextW        = user32.NewProc("DrawTextW")
	procGetClientRect    = user32.NewProc("GetClientRect")
	procSetWindowTextW   = user32.NewProc("SetWindowTextW")
	procLoadCursorW      = user32.NewProc("LoadCursorW")
	procSetProcessDpiCtx = user32.NewProc("SetProcessDpiAwarenessContext")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsPopup            = 0x80000000
	wsVisible          = 0x10000000
	wsExTopmost        = 0x00000008
	wmDestroy          = 0x0002
	wmPaint            = 0x000F
	wmChar             = 0x0102
	wmTimer            = 0x0113
	wmLButtonDown      = 0x0201
	wmCopyData         = 0x004A
	trayData           = 1
	trayAdd            = 0
	trayDelete         = 2
	swShow             = 5
	dtWordBreak        = 0x0010
	transparentBk      = 1
	idcArrow           = 32512
	dpiPerMonitorV2    = ^uintptr(3)
	animateTimer       = 1
	retitleTimer       = 2
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     struct{ Left, Top, Right, Bottom int32 }
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type winRect struct{ Left, Top, Right, Bottom int32 }

type copyData struct {
	Kind uintptr
	Size uint32
	Data unsafe.Pointer
}

type trayIcon struct {
	Signature uint32
	Action    uint32
	Size      uint32
	Hwnd      uint32
	ID        uint32
	Flags     uint32
	Callback  uint32
	Icon      uint32
	Tip       [128]uint16
}

type state struct {
	colors  []uint32
	current int
	typed   []rune
	clicks  int
	retitle string
}

var app state

func parseColor(hex string) uint32 {
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0xF8FAFC
	}
	r, g, b := (v>>16)&0xFF, (v>>8)&0xFF, v&0xFF
	return uint32(r | g<<8 | b<<16)
}

func wndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		brush, _, _ := procCreateSolidBrush.Call(uintptr(app.colors[app.current]))
		var rc winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brush)
		_, _, _ = procDeleteObject.Call(brush)
		_, _, _ = procSetBkMode.Call(hdc, transparentBk)
		text := fmt.Sprintf("typed %d, clicks %d\r\n%s", len(app.typed), app.clicks, string(app.typed))
		ptr, _ := windows.UTF16FromString(text)
		_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&ptr[0])), uintptr(len(ptr)-1), uintptr(unsafe.Pointer(&rc)), dtWordBreak)
		_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmCopyData:
		return noteTrayIcon(hwnd, lParam)
	case wmChar:
		app.typed = append(app.typed, rune(wParam))
		if len(app.typed) > 400 {
			app.typed = app.typed[len(app.typed)-400:]
		}
		_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmLButtonDown:
		app.clicks++
		_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
	case wmTimer:
		switch wParam {
		case animateTimer:
			app.current = (app.current + 1) % len(app.colors)
			_, _, _ = procInvalidateRect.Call(hwnd, 0, 0)
		case retitleTimer:
			ptr, _ := windows.UTF16PtrFromString(app.retitle)
			_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
		}
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

func noteTrayIcon(hwnd, lParam uintptr) uintptr {
	cd := *(**copyData)(unsafe.Pointer(&lParam))
	if cd == nil || cd.Kind != trayData || uintptr(cd.Size) < unsafe.Sizeof(trayIcon{}) {
		return 0
	}
	icon := (*trayIcon)(cd.Data)
	text := ""
	switch icon.Action {
	case trayAdd:
		text = fmt.Sprintf("tray id=%d callback=%d icon=%v tip=%s", icon.ID, icon.Callback, icon.Icon != 0, windows.UTF16ToString(icon.Tip[:]))
	case trayDelete:
		text = "tray empty"
	default:
		return 1
	}
	ptr, _ := windows.UTF16PtrFromString(text)
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
	return 1
}

func main() {
	title := flag.String("title", "fake window", "window title")
	class := flag.String("class", "PomoFakeWindow", "window class name")
	x := flag.Int("x", 100, "left")
	y := flag.Int("y", 100, "top")
	w := flag.Int("w", 800, "width")
	h := flag.Int("h", 600, "height")
	topmost := flag.Bool("topmost", false, "topmost window")
	popup := flag.Bool("popup", false, "borderless popup")
	bg := flag.String("bg", "F8FAFC", "background colour RRGGBB")
	animate := flag.Int("animate", 0, "change the background every N ms")
	retitleAfter := flag.Int("retitle-after", 0, "set -retitle as the title after N ms")
	retitle := flag.String("retitle", "", "title to set later")
	activate := flag.Bool("activate", true, "ask to become the foreground window")
	flag.Parse()

	runtime.LockOSThread()
	if procSetProcessDpiCtx.Find() == nil {
		_, _, _ = procSetProcessDpiCtx.Call(dpiPerMonitorV2)
	}
	app.colors = []uint32{parseColor(*bg)}
	if *animate > 0 {
		app.colors = append(app.colors, parseColor("1E293B"), parseColor("5DC9E2"))
	}
	app.retitle = *retitle

	instance, _, _ := procGetModuleHandleW.Call(0)
	classPtr, _ := windows.UTF16PtrFromString(*class)
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	wc := wndClassEx{
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  windows.Handle(instance),
		Cursor:    windows.Handle(cursor),
		ClassName: classPtr,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		fmt.Fprintln(os.Stderr, "RegisterClassEx:", err)
		os.Exit(1)
	}
	style := uintptr(wsOverlappedWindow | wsVisible)
	if *popup {
		style = wsPopup | wsVisible
	}
	exStyle := uintptr(0)
	if *topmost {
		exStyle |= wsExTopmost
	}
	titlePtr, _ := windows.UTF16PtrFromString(*title)
	hwnd, _, err := procCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(classPtr)), uintptr(unsafe.Pointer(titlePtr)), style,
		uintptr(*x), uintptr(*y), uintptr(*w), uintptr(*h), 0, 0, instance, 0)
	if hwnd == 0 {
		fmt.Fprintln(os.Stderr, "CreateWindowEx:", err)
		os.Exit(1)
	}
	_, _, _ = procShowWindow.Call(hwnd, swShow)
	if *activate {
		_, _, _ = procSetForeground.Call(hwnd)
	}
	if *animate > 0 {
		_, _, _ = procSetTimer.Call(hwnd, animateTimer, uintptr(*animate), 0)
	}
	if *retitleAfter > 0 && *retitle != "" {
		_, _, _ = procSetTimer.Call(hwnd, retitleTimer, uintptr(*retitleAfter), 0)
	}
	fmt.Printf("hwnd 0x%X pid %d at %s\n", hwnd, os.Getpid(), time.Now().Format(time.RFC3339Nano))
	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
