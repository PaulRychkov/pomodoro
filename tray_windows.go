//go:build windows

package main

import (
	"errors"
	"os"
	goruntime "runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"go.uber.org/zap"
)

const (
	trayClass          = "PomodoroTray"
	trayTip            = "Pomodoro"
	trayIconID         = 1
	trayMessage        = 0x8000 + 1
	trayRetryTimer     = 1
	trayRetryMs        = 5000
	nimAdd             = 0
	nimDelete          = 2
	nifMessage         = 1
	nifIcon            = 2
	nifTip             = 4
	wmDestroy          = 0x0002
	wmClose            = 0x0010
	wmContextMenu      = 0x007B
	wmCommand          = 0x0111
	wmTimer            = 0x0113
	wmLButtonUp        = 0x0202
	wmRButtonUp        = 0x0205
	wsExToolWindow     = 0x00000080
	mfString           = 0x0000
	mfChecked          = 0x0008
	mfSeparator        = 0x0800
	tpmRightButton     = 0x0002
	tpmBottomAlign     = 0x0020
	taskbarCreatedName = "TaskbarCreated"
)

var (
	shell32                    = syscall.NewLazyDLL("shell32.dll")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	procExtractIconExW         = shell32.NewProc("ExtractIconExW")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procSetTimer               = user32.NewProc("SetTimer")
	procKillTimer              = user32.NewProc("KillTimer")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32.NewProc("DestroyMenu")

	trayWindow atomic.Uintptr
)

type wndClassEx struct {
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

type windowMessage struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type notifyIconData struct {
	Size            uint32
	Hwnd            uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        [16]byte
	BalloonIcon     uintptr
}

type tray struct {
	app     *App
	icon    uintptr
	created uint32
	added   bool
	warned  bool
}

func (a *App) runTray() {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	t := &tray{app: a, icon: ownIcon()}
	hwnd, err := t.create()
	if err != nil {
		a.log.Warn("значок в области уведомлений", zap.Error(err))
		return
	}
	trayWindow.Store(hwnd)
	t.add(hwnd)
	watchMainFront(a.mainCameForward)
	var m windowMessage
	for {
		got, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(got) <= 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (a *App) stopTray() {
	if hwnd := trayWindow.Swap(0); hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

func (t *tray) create() (uintptr, error) {
	class, err := syscall.UTF16PtrFromString(trayClass)
	if err != nil {
		return 0, err
	}
	message, err := syscall.UTF16PtrFromString(taskbarCreatedName)
	if err != nil {
		return 0, err
	}
	id, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(message)))
	t.created = uint32(id)
	instance, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{WndProc: syscall.NewCallback(t.proc), Instance: instance, ClassName: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return 0, errors.Join(errors.New("register the tray class"), callErr)
	}
	hwnd, _, callErr := procCreateWindowExW.Call(wsExToolWindow, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)),
		0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return 0, errors.Join(errors.New("create the tray window"), callErr)
	}
	return hwnd, nil
}

func (t *tray) proc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case trayMessage:
		switch uint32(lParam & 0xFFFF) {
		case wmLButtonUp:
			go t.app.trayCommand(trayOpen)
		case wmRButtonUp, wmContextMenu:
			t.menu(hwnd)
		}
		return 0
	case wmCommand:
		go t.app.trayCommand(int(wParam & 0xFFFF))
		return 0
	case wmTimer:
		t.add(hwnd)
		return 0
	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		t.remove(hwnd)
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	case t.created:
		t.added = false
		t.add(hwnd)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (t *tray) data(hwnd uintptr) notifyIconData {
	d := notifyIconData{Hwnd: hwnd, ID: trayIconID, Flags: nifMessage | nifTip, CallbackMessage: trayMessage, Icon: t.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	if t.icon != 0 {
		d.Flags |= nifIcon
	}
	if tip, err := syscall.UTF16FromString(trayTip); err == nil {
		copy(d.Tip[:], tip)
	}
	return d
}

func (t *tray) add(hwnd uintptr) {
	if !t.added {
		d := t.data(hwnd)
		ok, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
		t.added = ok != 0
	}
	if t.added {
		_, _, _ = procKillTimer.Call(hwnd, trayRetryTimer)
		t.app.log.Info("значок в области уведомлений показан")
		return
	}
	if !t.warned {
		t.warned = true
		t.app.log.Info("панели задач ещё нет, значок появится вместе с ней")
	}
	_, _, _ = procSetTimer.Call(hwnd, trayRetryTimer, trayRetryMs, 0)
}

func (t *tray) remove(hwnd uintptr) {
	if t.added {
		d := t.data(hwnd)
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	}
}

func (t *tray) menu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	for _, item := range t.app.trayItems() {
		if item.id == 0 {
			_, _, _ = procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			continue
		}
		text, err := syscall.UTF16PtrFromString(item.text)
		if err != nil {
			continue
		}
		flags := uintptr(mfString)
		if item.checked {
			flags |= mfChecked
		}
		_, _, _ = procAppendMenuW.Call(menu, flags, uintptr(item.id), uintptr(unsafe.Pointer(text)))
	}
	var p winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	_, _, _ = procTrackPopupMenu.Call(menu, tpmRightButton|tpmBottomAlign, uintptr(int(p.X)), uintptr(int(p.Y)), 0, hwnd, 0)
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func ownIcon() uintptr {
	exe, err := os.Executable()
	if err != nil {
		return 0
	}
	path, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return 0
	}
	var small uintptr
	_, _, _ = procExtractIconExW.Call(uintptr(unsafe.Pointer(path)), 0, 0, uintptr(unsafe.Pointer(&small)), 1)
	return small
}
