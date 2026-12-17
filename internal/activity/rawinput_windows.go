//go:build windows

package activity

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	rawInputClass      = "PomodoroInput"
	messageOnlyParent  = ^uintptr(2)
	wmInput            = 0x00FF
	ridInput           = 0x10000003
	ridevInputSink     = 0x00000100
	usagePageDesktop   = 0x01
	usageMouse         = 0x02
	usageKeyboard      = 0x06
	rawMouse           = 0
	rawKeyboard        = 1
	mouseAbsolute      = 0x01
	mouseVirtualDesk   = 0x02
	absoluteRange      = 65535
	buttonMask         = 0x03FF
	wheelVertical      = 0x0400
	wheelHorizontal    = 0x0800
	keyReleased        = 0x01
	smScreenWidth      = 0
	smScreenHeight     = 1
	smVirtualWidth     = 78
	smVirtualHeight    = 79
	rawInputBufferSize = 512
)

var (
	procGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW        = user32.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32.NewProc("CreateWindowExW")
	procDefWindowProcW          = user32.NewProc("DefWindowProcW")
	procGetMessageW             = user32.NewProc("GetMessageW")
	procGetMessageTime          = user32.NewProc("GetMessageTime")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
	procRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData         = user32.NewProc("GetRawInputData")
	procGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	rawInputWindowProc          = syscall.NewCallback(rawInputProc)
	rawInputClassName, _        = syscall.UTF16PtrFromString(rawInputClass)
	listening                   *rawListener
)

type rawWindowClass struct {
	Size       uint32
	Style      uint32
	Proc       uintptr
	ClassExtra int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	Menu       *uint16
	Name       *uint16
	SmallIcon  uintptr
}

type rawMessage struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}

type rawDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

type rawHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

type rawMouseInput struct {
	Header      rawHeader
	Flags       uint16
	_           uint16
	ButtonFlags uint16
	ButtonData  uint16
	RawButtons  uint32
	X, Y        int32
	Extra       uint32
}

type rawKeyboardInput struct {
	Header   rawHeader
	MakeCode uint16
	Flags    uint16
	Reserved uint16
	Key      uint16
	Message  uint32
	Extra    uint32
}

type rawListener struct {
	hands  *Hands
	places map[uintptr][2]int32
	held   map[uint16]bool
	buffer []uint64
}

func listenRawInput(hands *Hands) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	listening = &rawListener{hands: hands, places: map[uintptr][2]int32{}, held: map[uint16]bool{}, buffer: make([]uint64, rawInputBufferSize/8)}
	instance, _, _ := procGetModuleHandleW.Call(0)
	class := rawWindowClass{Proc: rawInputWindowProc, Instance: instance, Name: rawInputClassName}
	class.Size = uint32(unsafe.Sizeof(class))
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&class)))
	name := uintptr(unsafe.Pointer(rawInputClassName))
	hwnd, _, _ := procCreateWindowExW.Call(0, name, name, 0, 0, 0, 0, 0, messageOnlyParent, 0, instance, 0)
	if hwnd == 0 {
		return
	}
	devices := []rawDevice{
		{UsagePage: usagePageDesktop, Usage: usageMouse, Flags: ridevInputSink, Target: hwnd},
		{UsagePage: usagePageDesktop, Usage: usageKeyboard, Flags: ridevInputSink, Target: hwnd},
	}
	if ok, _, _ := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&devices[0])), uintptr(len(devices)), unsafe.Sizeof(devices[0])); ok == 0 {
		return
	}
	var m rawMessage
	for {
		got, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(got) <= 0 {
			return
		}
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func rawInputProc(hwnd, message, wParam, lParam uintptr) uintptr {
	if uint32(message) == wmInput {
		listening.take(lParam)
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return r
}

func (l *rawListener) take(handle uintptr) {
	size := uint32(len(l.buffer) * 8)
	start := unsafe.Pointer(&l.buffer[0])
	n, _, _ := procGetRawInputData.Call(handle, ridInput, uintptr(start), uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(rawHeader{}))
	if int32(n) <= 0 {
		return
	}
	now := messageMoment()
	switch (*rawHeader)(start).Type {
	case rawMouse:
		if uintptr(n) >= unsafe.Sizeof(rawMouseInput{}) {
			l.mouse(now, *(*rawMouseInput)(start))
		}
	case rawKeyboard:
		if uintptr(n) >= unsafe.Sizeof(rawKeyboardInput{}) {
			l.keyboard(now, *(*rawKeyboardInput)(start))
		}
	}
}

func messageMoment() time.Time {
	sent, _, _ := procGetMessageTime.Call()
	tick, _, _ := procGetTickCount.Call()
	return time.Now().Add(-time.Duration(uint32(tick)-uint32(sent)) * time.Millisecond)
}

func (l *rawListener) mouse(now time.Time, in rawMouseInput) {
	device := in.Header.Device
	if x, y := l.travel(in); x != 0 || y != 0 {
		l.hands.Observe(Stroke{At: now, Device: device, Kind: StrokeMove, X: x, Y: y})
	}
	if pressed := in.ButtonFlags & buttonMask; pressed != 0 {
		l.hands.Observe(Stroke{At: now, Device: device, Kind: StrokeButton, Key: pressed})
	}
	if in.ButtonFlags&(wheelVertical|wheelHorizontal) != 0 {
		l.hands.Observe(Stroke{At: now, Device: device, Kind: StrokeWheel, Y: int32(int16(in.ButtonData))})
	}
}

func (l *rawListener) travel(in rawMouseInput) (int32, int32) {
	if in.Flags&mouseAbsolute == 0 {
		return in.X, in.Y
	}
	width, height := uintptr(smScreenWidth), uintptr(smScreenHeight)
	if in.Flags&mouseVirtualDesk != 0 {
		width, height = smVirtualWidth, smVirtualHeight
	}
	at := [2]int32{absolutePixels(in.X, width), absolutePixels(in.Y, height)}
	before, known := l.places[in.Header.Device]
	l.places[in.Header.Device] = at
	if !known {
		return 0, 0
	}
	return at[0] - before[0], at[1] - before[1]
}

func absolutePixels(value int32, metric uintptr) int32 {
	size, _, _ := procGetSystemMetrics.Call(metric)
	return int32(int64(value) * int64(int32(size)) / absoluteRange)
}

func (l *rawListener) keyboard(now time.Time, in rawKeyboardInput) {
	down := in.Flags&keyReleased == 0
	if down && l.held[in.Key] {
		return
	}
	if down {
		l.held[in.Key] = true
	} else {
		delete(l.held, in.Key)
	}
	l.hands.Observe(Stroke{At: now, Device: in.Header.Device, Kind: StrokeKey, Key: in.Key})
}
