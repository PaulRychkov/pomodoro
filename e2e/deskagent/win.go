//go:build windows

package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                         = windows.NewLazySystemDLL("user32.dll")
	gdi32                          = windows.NewLazySystemDLL("gdi32.dll")
	kernel32                       = windows.NewLazySystemDLL("kernel32.dll")
	shcore                         = windows.NewLazySystemDLL("shcore.dll")
	procOpenInputDesktop           = user32.NewProc("OpenInputDesktop")
	procSetThreadDesktop           = user32.NewProc("SetThreadDesktop")
	procCloseDesktop               = user32.NewProc("CloseDesktop")
	procGetUserObjectInformationW  = user32.NewProc("GetUserObjectInformationW")
	procSetCursorPos               = user32.NewProc("SetCursorPos")
	procGetCursorPos               = user32.NewProc("GetCursorPos")
	procSendInput                  = user32.NewProc("SendInput")
	procGetDC                      = user32.NewProc("GetDC")
	procReleaseDC                  = user32.NewProc("ReleaseDC")
	procWindowFromPoint            = user32.NewProc("WindowFromPoint")
	procGetAncestor                = user32.NewProc("GetAncestor")
	procGetWindowThreadProcessID   = user32.NewProc("GetWindowThreadProcessId")
	procEnumDesktopWindows         = user32.NewProc("EnumDesktopWindows")
	procGetWindowRect              = user32.NewProc("GetWindowRect")
	procIsWindowVisible            = user32.NewProc("IsWindowVisible")
	procIsIconic                   = user32.NewProc("IsIconic")
	procGetClassNameW              = user32.NewProc("GetClassNameW")
	procInternalGetWindowText      = user32.NewProc("InternalGetWindowText")
	procGetWindowLongPtrW          = user32.NewProc("GetWindowLongPtrW")
	procGetSystemMetrics           = user32.NewProc("GetSystemMetrics")
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procSetProcessDpiAwarenessCtx  = user32.NewProc("SetProcessDpiAwarenessContext")
	procEnumDisplayMonitors        = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")
	procGetDpiForMonitor           = shcore.NewProc("GetDpiForMonitor")
	procCreateCompatibleDC         = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection           = gdi32.NewProc("CreateDIBSection")
	procSelectObject               = gdi32.NewProc("SelectObject")
	procBitBlt                     = gdi32.NewProc("BitBlt")
	procDeleteObject               = gdi32.NewProc("DeleteObject")
	procDeleteDC                   = gdi32.NewProc("DeleteDC")
	procSetThreadExecutionState    = kernel32.NewProc("SetThreadExecutionState")
	procWTSGetActiveConsoleSession = kernel32.NewProc("WTSGetActiveConsoleSessionId")
)

const (
	desktopAll          = 0x01FF
	uoiName             = 2
	gaRoot              = 2
	gwlExStyle          = -20
	wsExTopmost         = 0x8
	wsExLayered         = 0x80000
	wsExNoActivate      = 0x08000000
	smXVirtual          = 76
	smYVirtual          = 77
	smCXVirtual         = 78
	smCYVirtual         = 79
	inputMouse          = 0
	inputKeyboard       = 1
	mouseMove           = 0x0001
	mouseLeftDown       = 0x0002
	mouseLeftUp         = 0x0004
	mouseRightDown      = 0x0008
	mouseRightUp        = 0x0010
	mouseWheel          = 0x0800
	mouseVirtualDesk    = 0x4000
	mouseAbsolute       = 0x8000
	keyUp               = 0x0002
	srcCopy             = 0x00CC0020
	captureBlt          = 0x40000000
	esContinuous        = 0x80000000
	esSystemRequired    = 0x00000001
	esDisplayRequired   = 0x00000002
	dpiAwarePerMonitor2 = ^uintptr(3)
)

type rect struct {
	Left, Top, Right, Bottom int32
}

type point struct {
	X, Y int32
}

type mouseInput struct {
	Type      uint32
	_         uint32
	Dx        int32
	Dy        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_         uint32
	ExtraInfo uintptr
}

type keyInput struct {
	Type      uint32
	_         uint32
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	_         uint32
	ExtraInfo uintptr
	_         [8]byte
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type monitorInfo struct {
	CbSize  uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

type Window struct {
	Hwnd     string `json:"hwnd"`
	Pid      uint32 `json:"pid"`
	Class    string `json:"class"`
	Title    string `json:"title"`
	X        int32  `json:"x"`
	Y        int32  `json:"y"`
	W        int32  `json:"w"`
	H        int32  `json:"h"`
	Visible  bool   `json:"visible"`
	Iconic   bool   `json:"iconic"`
	Topmost  bool   `json:"topmost"`
	Layered  bool   `json:"layered"`
	NoActive bool   `json:"noactivate"`
	Z        int    `json:"z"`
	hwnd     uintptr
}

type Monitor struct {
	X       int32   `json:"x"`
	Y       int32   `json:"y"`
	W       int32   `json:"w"`
	H       int32   `json:"h"`
	WorkX   int32   `json:"work_x"`
	WorkY   int32   `json:"work_y"`
	WorkW   int32   `json:"work_w"`
	WorkH   int32   `json:"work_h"`
	Primary bool    `json:"primary"`
	Scale   float64 `json:"scale"`
}

func setDpiAware() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		_, _, _ = procSetProcessDpiAwarenessCtx.Call(dpiAwarePerMonitor2)
	}
}

func keepAwake(on bool) {
	flags := uintptr(esContinuous)
	if on {
		flags |= esSystemRequired | esDisplayRequired
	}
	_, _, _ = procSetThreadExecutionState.Call(flags)
}

func consoleSession() uint32 {
	r, _, _ := procWTSGetActiveConsoleSession.Call()
	return uint32(r)
}

func objectName(h uintptr) string {
	buf := make([]uint16, 256)
	var needed uint32
	ok, _, _ := procGetUserObjectInformationW.Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&needed)))
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

type inputDesk struct {
	handle uintptr
	name   string
}

func attachInputDesktop(cur *inputDesk) error {
	h, _, err := procOpenInputDesktop.Call(0, 0, desktopAll)
	if h == 0 {
		return fmt.Errorf("OpenInputDesktop: %w", err)
	}
	name := objectName(h)
	if cur.handle != 0 && cur.name == name {
		_, _, _ = procCloseDesktop.Call(h)
		return nil
	}
	if ok, _, err := procSetThreadDesktop.Call(h); ok == 0 {
		_, _, _ = procCloseDesktop.Call(h)
		return fmt.Errorf("SetThreadDesktop(%s): %w", name, err)
	}
	if cur.handle != 0 {
		_, _, _ = procCloseDesktop.Call(cur.handle)
	}
	cur.handle, cur.name = h, name
	return nil
}

func metric(i int) int32 {
	r, _, _ := procGetSystemMetrics.Call(uintptr(i))
	return int32(r)
}

func virtualScreen() rect {
	x, y := metric(smXVirtual), metric(smYVirtual)
	return rect{Left: x, Top: y, Right: x + metric(smCXVirtual), Bottom: y + metric(smCYVirtual)}
}

var (
	monitorMu   sync.Mutex
	monitorList []uintptr
	monitorCB   = syscall.NewCallback(func(h, _ uintptr, _ uintptr, _ uintptr) uintptr {
		monitorList = append(monitorList, h)
		return 1
	})
	windowMu   sync.Mutex
	windowList []uintptr
	windowCB   = syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		windowList = append(windowList, h)
		return 1
	})
)

func monitorHandles() []uintptr {
	monitorMu.Lock()
	defer monitorMu.Unlock()
	monitorList = nil
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, monitorCB, 0)
	return append([]uintptr(nil), monitorList...)
}

func windowHandles(desk uintptr) []uintptr {
	windowMu.Lock()
	defer windowMu.Unlock()
	windowList = nil
	_, _, _ = procEnumDesktopWindows.Call(desk, windowCB, 0)
	return append([]uintptr(nil), windowList...)
}

func monitors() []Monitor {
	var out []Monitor
	for _, h := range monitorHandles() {
		info := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ok, _, _ := procGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&info))); ok == 0 {
			continue
		}
		scale := 1.0
		if procGetDpiForMonitor.Find() == nil {
			var dx, dy uint32
			if r, _, _ := procGetDpiForMonitor.Call(h, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx > 0 {
				scale = float64(dx) / 96
			}
		}
		out = append(out, Monitor{
			X: info.Monitor.Left, Y: info.Monitor.Top, W: info.Monitor.Right - info.Monitor.Left, H: info.Monitor.Bottom - info.Monitor.Top,
			WorkX: info.Work.Left, WorkY: info.Work.Top, WorkW: info.Work.Right - info.Work.Left, WorkH: info.Work.Bottom - info.Work.Top,
			Primary: info.Flags&1 != 0, Scale: scale,
		})
	}
	return out
}

func cursor() (point, error) {
	var p point
	if ok, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return p, fmt.Errorf("GetCursorPos: %w", err)
	}
	return p, nil
}

func sendMouse(x, y int32, flags uint32, data uint32) error {
	vs := virtualScreen()
	w, h := vs.Right-vs.Left, vs.Bottom-vs.Top
	if w <= 1 || h <= 1 {
		return errors.New("empty virtual screen")
	}
	in := mouseInput{
		Type:      inputMouse,
		Dx:        int32((int64(x-vs.Left)*65535 + int64(w-1)/2) / int64(w-1)),
		Dy:        int32((int64(y-vs.Top)*65535 + int64(h-1)/2) / int64(h-1)),
		MouseData: data,
		Flags:     flags | mouseMove | mouseAbsolute | mouseVirtualDesk,
	}
	n, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n != 1 {
		return fmt.Errorf("SendInput mouse: %w", err)
	}
	return nil
}

func setCursor(x, y int32) error {
	if ok, _, err := procSetCursorPos.Call(uintptr(x), uintptr(y)); ok == 0 {
		return fmt.Errorf("SetCursorPos: %w", err)
	}
	return nil
}

func sendKey(vk uint16, up bool) error {
	in := keyInput{Type: inputKeyboard, Vk: vk}
	if up {
		in.Flags = keyUp
	}
	n, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n != 1 {
		return fmt.Errorf("SendInput key: %w", err)
	}
	return nil
}

func rootWindowAt(x, y int32) uintptr {
	pt := uintptr(uint32(x)) | uintptr(uint32(y))<<32
	h, _, _ := procWindowFromPoint.Call(pt)
	if h == 0 {
		return 0
	}
	root, _, _ := procGetAncestor.Call(h, gaRoot)
	if root == 0 {
		return h
	}
	return root
}

func windowPid(h uintptr) uint32 {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func foreground() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}

func describe(h uintptr) Window {
	var r rect
	_, _, _ = procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	cls := make([]uint16, 128)
	n, _, _ := procGetClassNameW.Call(h, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
	title := make([]uint16, 256)
	tn, _, _ := procInternalGetWindowText.Call(h, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	idx := int32(gwlExStyle)
	ex, _, _ := procGetWindowLongPtrW.Call(h, uintptr(idx))
	vis, _, _ := procIsWindowVisible.Call(h)
	icon, _, _ := procIsIconic.Call(h)
	return Window{
		Hwnd:     fmt.Sprintf("0x%X", h),
		Pid:      windowPid(h),
		Class:    windows.UTF16ToString(cls[:n]),
		Title:    windows.UTF16ToString(title[:tn]),
		X:        r.Left,
		Y:        r.Top,
		W:        r.Right - r.Left,
		H:        r.Bottom - r.Top,
		Visible:  vis != 0,
		Iconic:   icon != 0,
		Topmost:  ex&wsExTopmost != 0,
		Layered:  ex&wsExLayered != 0,
		NoActive: ex&wsExNoActivate != 0,
		hwnd:     h,
	}
}

func desktopWindows(desk uintptr, pids map[uint32]bool) []Window {
	var out []Window
	for z, h := range windowHandles(desk) {
		if pids == nil || pids[windowPid(h)] {
			w := describe(h)
			w.Z = z
			out = append(out, w)
		}
	}
	return out
}

type grabber struct {
	screenDC uintptr
	memDC    uintptr
	bitmap   uintptr
	old      uintptr
	bits     unsafe.Pointer
	w, h     int
}

func newGrabber(w, h int) (*grabber, error) {
	sdc, _, _ := procGetDC.Call(0)
	if sdc == 0 {
		return nil, errors.New("GetDC failed")
	}
	mdc, _, _ := procCreateCompatibleDC.Call(sdc)
	if mdc == 0 {
		_, _, _ = procReleaseDC.Call(0, sdc)
		return nil, errors.New("CreateCompatibleDC failed")
	}
	hdr := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	hdr.Size = uint32(unsafe.Sizeof(hdr))
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(sdc, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		_, _, _ = procDeleteDC.Call(mdc)
		_, _, _ = procReleaseDC.Call(0, sdc)
		return nil, errors.New("CreateDIBSection failed")
	}
	old, _, _ := procSelectObject.Call(mdc, bmp)
	return &grabber{screenDC: sdc, memDC: mdc, bitmap: bmp, old: old, bits: bits, w: w, h: h}, nil
}

func (g *grabber) grab(x, y int32) error {
	ok, _, err := procBitBlt.Call(g.memDC, 0, 0, uintptr(g.w), uintptr(g.h), g.screenDC, uintptr(x), uintptr(y), srcCopy|captureBlt)
	if ok == 0 {
		return fmt.Errorf("BitBlt: %w", err)
	}
	return nil
}

func (g *grabber) pixels() []byte {
	return unsafe.Slice((*byte)(g.bits), g.w*g.h*4)
}

func (g *grabber) image() *image.RGBA {
	src := g.pixels()
	img := image.NewRGBA(image.Rect(0, 0, g.w, g.h))
	for i := 0; i+3 < len(src); i += 4 {
		img.Pix[i] = src[i+2]
		img.Pix[i+1] = src[i+1]
		img.Pix[i+2] = src[i]
		img.Pix[i+3] = 255
	}
	return img
}

func (g *grabber) close() {
	_, _, _ = procSelectObject.Call(g.memDC, g.old)
	_, _, _ = procDeleteObject.Call(g.bitmap)
	_, _, _ = procDeleteDC.Call(g.memDC)
	_, _, _ = procReleaseDC.Call(0, g.screenDC)
}

func relaunchIntoSession(session uint32, desktop string, args []string) (uint32, error) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &self); err != nil {
		return 0, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer self.Close()
	var dup windows.Token
	if err := windows.DuplicateTokenEx(self, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &dup); err != nil {
		return 0, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer dup.Close()
	sid := session
	if err := windows.SetTokenInformation(dup, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), uint32(unsafe.Sizeof(sid))); err != nil {
		return 0, fmt.Errorf("SetTokenInformation(session %d): %w", session, err)
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	cmd := windows.ComposeCommandLine(append([]string{exe}, args...))
	si := windows.StartupInfo{Desktop: windows.StringToUTF16Ptr(desktop)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	cmdPtr, err := windows.UTF16PtrFromString(cmd)
	if err != nil {
		return 0, err
	}
	if err := windows.CreateProcessAsUser(dup, nil, cmdPtr, nil, nil, false, windows.CREATE_NO_WINDOW|windows.CREATE_UNICODE_ENVIRONMENT, nil, nil, &si, &pi); err != nil {
		return 0, fmt.Errorf("CreateProcessAsUser: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)
	return pi.ProcessId, nil
}

var (
	procOpenWindowStationW = user32.NewProc("OpenWindowStationW")
	procCloseWindowStation = user32.NewProc("CloseWindowStation")
	procOpenDesktopW       = user32.NewProc("OpenDesktopW")
)

const (
	readControl  = 0x00020000
	writeDac     = 0x00040000
	writeOwner   = 0x00080000
	winstaAll    = 0x037F
	directoryAll = 0x000F000F
)

type grant struct {
	handle    windows.Handle
	objType   windows.SE_OBJECT_TYPE
	close     func()
	orig      *windows.ACL
	origLabel *windows.ACL
	relabeled bool
}

func openObject(kind, name string) (windows.Handle, func(), error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, nil, err
	}
	if kind == "directory" {
		us, err := windows.NewNTUnicodeString(name)
		if err != nil {
			return 0, nil, err
		}
		oa := windows.OBJECT_ATTRIBUTES{ObjectName: us}
		oa.Length = uint32(unsafe.Sizeof(oa))
		var h windows.Handle
		if st, _, _ := procNtOpenDirectoryObject.Call(uintptr(unsafe.Pointer(&h)), readControl|writeDac, uintptr(unsafe.Pointer(&oa))); st != 0 {
			return 0, nil, fmt.Errorf("NtOpenDirectoryObject(%s): %w", name, windows.NTStatus(st))
		}
		return h, func() { _ = windows.CloseHandle(h) }, nil
	}
	if kind == "winsta" {
		h, _, e := procOpenWindowStationW.Call(uintptr(unsafe.Pointer(p)), 0, readControl|writeDac|writeOwner)
		if h == 0 {
			return 0, nil, fmt.Errorf("OpenWindowStation(%s): %w", name, e)
		}
		return windows.Handle(h), func() { _, _, _ = procCloseWindowStation.Call(h) }, nil
	}
	h, _, e := procOpenDesktopW.Call(uintptr(unsafe.Pointer(p)), 0, 0, readControl|writeDac|writeOwner)
	if h == 0 {
		return 0, nil, fmt.Errorf("OpenDesktop(%s): %w", name, e)
	}
	return windows.Handle(h), func() { _, _, _ = procCloseDesktop.Call(h) }, nil
}

func grantAccess(kind, name string, sid *windows.SID, mask windows.ACCESS_MASK) (*grant, error) {
	h, closeFn, err := openObject(kind, name)
	if err != nil {
		return nil, err
	}
	objType := windows.SE_OBJECT_TYPE(windows.SE_WINDOW_OBJECT)
	if kind == "directory" {
		objType = windows.SE_KERNEL_OBJECT
	}
	sd, err := windows.GetSecurityInfo(h, objType, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		closeFn()
		return nil, fmt.Errorf("GetSecurityInfo(%s): %w", name, err)
	}
	orig, _, err := sd.DACL()
	if err != nil {
		closeFn()
		return nil, fmt.Errorf("DACL(%s): %w", name, err)
	}
	entry := windows.EXPLICIT_ACCESS{
		AccessPermissions: mask,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}
	next, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{entry}, orig)
	if err != nil {
		closeFn()
		return nil, fmt.Errorf("ACLFromEntries(%s): %w", name, err)
	}
	if err := windows.SetSecurityInfo(h, objType, windows.DACL_SECURITY_INFORMATION, nil, nil, next, nil); err != nil {
		closeFn()
		return nil, fmt.Errorf("SetSecurityInfo(%s): %w", name, err)
	}
	g := &grant{handle: h, objType: objType, close: closeFn, orig: orig}
	if kind == "directory" {
		return g, nil
	}
	if labelSD, err := windows.GetSecurityInfo(h, windows.SE_WINDOW_OBJECT, windows.LABEL_SECURITY_INFORMATION); err == nil {
		if label, _, err := labelSD.SACL(); err == nil {
			g.origLabel = label
		}
	}
	low, err := labelACL("S:(ML;;NW;;;LW)")
	if err != nil {
		return g, err
	}
	if err := windows.SetSecurityInfo(h, windows.SE_WINDOW_OBJECT, windows.LABEL_SECURITY_INFORMATION, nil, nil, nil, low); err != nil {
		return g, fmt.Errorf("set low label on %s: %w", name, err)
	}
	g.relabeled = true
	return g, nil
}

func labelACL(sddl string) (*windows.ACL, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	acl, _, err := sd.SACL()
	return acl, err
}

func (g *grant) revoke() error {
	defer g.close()
	if g.relabeled {
		label := g.origLabel
		if label == nil {
			label, _ = labelACL("S:(ML;;NW;;;ME)")
		}
		_ = windows.SetSecurityInfo(g.handle, windows.SE_WINDOW_OBJECT, windows.LABEL_SECURITY_INFORMATION, nil, nil, nil, label)
	}
	return windows.SetSecurityInfo(g.handle, g.objType, windows.DACL_SECURITY_INFORMATION, nil, nil, g.orig, nil)
}

func userTokenFromPid(pid uint32, session uint32, limited bool) (windows.Token, *windows.SID, error) {
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, pid)
	if err != nil {
		return 0, nil, fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer windows.CloseHandle(proc)
	var tok windows.Token
	if err := windows.OpenProcessToken(proc, windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &tok); err != nil {
		return 0, nil, fmt.Errorf("OpenProcessToken(%d): %w", pid, err)
	}
	defer tok.Close()
	var dup windows.Token
	if err := windows.DuplicateTokenEx(tok, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &dup); err != nil {
		return 0, nil, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	if limited {
		lim, err := limitedToken(dup)
		dup.Close()
		if err != nil {
			return 0, nil, err
		}
		dup = lim
	}
	sid := session
	if err := windows.SetTokenInformation(dup, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), uint32(unsafe.Sizeof(sid))); err != nil {
		dup.Close()
		return 0, nil, fmt.Errorf("SetTokenInformation(session %d): %w", session, err)
	}
	user, err := dup.GetTokenUser()
	if err != nil {
		dup.Close()
		return 0, nil, fmt.Errorf("GetTokenUser: %w", err)
	}
	owned, err := user.User.Sid.Copy()
	if err != nil {
		dup.Close()
		return 0, nil, err
	}
	return dup, owned, nil
}

func limitedToken(t windows.Token) (windows.Token, error) {
	if linked, err := t.GetLinkedToken(); err == nil {
		var primary windows.Token
		err := windows.DuplicateTokenEx(linked, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary)
		linked.Close()
		if err == nil {
			return primary, nil
		}
	}
	const disableMaxPrivilege, luaToken = 0x1, 0x4
	var out windows.Token
	r, _, e := procCreateRestrictedToken.Call(uintptr(t), disableMaxPrivilege|luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return 0, fmt.Errorf("CreateRestrictedToken: %w", e)
	}
	medium, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		out.Close()
		return 0, err
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: medium, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(out, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		out.Close()
		return 0, fmt.Errorf("SetTokenInformation(integrity): %w", err)
	}
	return out, nil
}

func createDesktop(name string) (uintptr, error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	const genericAll = 0x10000000
	h, _, e := procCreateDesktopW.Call(uintptr(unsafe.Pointer(ptr)), 0, 0, 0, genericAll, 0)
	if h == 0 {
		return 0, fmt.Errorf("CreateDesktopW: %w", e)
	}
	return h, nil
}

func closeDesktop(h uintptr) {
	if h != 0 {
		procCloseDesktop.Call(h)
	}
}

func openDesktopByName(name string, access uint32) (uintptr, error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, _, e := procOpenDesktopW.Call(uintptr(unsafe.Pointer(ptr)), 0, 0, uintptr(access))
	if h == 0 {
		return 0, fmt.Errorf("OpenDesktopW(%s): %w", name, e)
	}
	return h, nil
}

func switchToOwnDesktop() (func() error, error) {
	const switchAccess = 0x0100
	own, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	if r, _, e := procSwitchDesktop.Call(own); r == 0 {
		return nil, fmt.Errorf("SwitchDesktop: %w", e)
	}
	return func() error {
		back, err := openDesktopByName("Winlogon", switchAccess)
		if err != nil {
			return err
		}
		defer closeDesktop(back)
		if r, _, e := procSwitchDesktop.Call(back); r == 0 {
			return fmt.Errorf("SwitchDesktop(Winlogon): %w", e)
		}
		return nil
	}, nil
}

func ownDesktopName() string {
	h, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	return objectName(h)
}

var (
	procGetThreadDesktop      = user32.NewProc("GetThreadDesktop")
	procCreateDesktopW        = user32.NewProc("CreateDesktopW")
	procSwitchDesktop         = user32.NewProc("SwitchDesktop")
	procCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
)

var (
	secur32                     = windows.NewLazySystemDLL("secur32.dll")
	procLsaRegisterLogonProcess = secur32.NewProc("LsaRegisterLogonProcess")
	procLsaLookupAuthPackage    = secur32.NewProc("LsaLookupAuthenticationPackage")
	procLsaLogonUser            = secur32.NewProc("LsaLogonUser")
	procLsaDeregisterLogonProc  = secur32.NewProc("LsaDeregisterLogonProcess")
	procLsaFreeReturnBuffer     = secur32.NewProc("LsaFreeReturnBuffer")
	procAllocateLocallyUniqueId = windows.NewLazySystemDLL("advapi32.dll").NewProc("AllocateLocallyUniqueId")
	procLsaNtStatusToWinError   = windows.NewLazySystemDLL("advapi32.dll").NewProc("LsaNtStatusToWinError")
	procNtOpenDirectoryObject   = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtOpenDirectoryObject")
)

type lsaString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        *byte
}

func newLsaString(s string) *lsaString {
	b := append([]byte(s), 0)
	return &lsaString{Length: uint16(len(s)), MaximumLength: uint16(len(b)), Buffer: &b[0]}
}

type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        uintptr
}

type s4uLogon struct {
	MessageType       uint32
	Flags             uint32
	UserPrincipalName unicodeString
	DomainName        unicodeString
}

type tokenSource struct {
	SourceName       [8]byte
	SourceIdentifier windows.LUID
}

type quotaLimits struct {
	PagedPoolLimit        uintptr
	NonPagedPoolLimit     uintptr
	MinimumWorkingSetSize uintptr
	MaximumWorkingSetSize uintptr
	PagefileLimit         uintptr
	TimeLimit             int64
}

func ntError(status uintptr) error {
	code, _, _ := procLsaNtStatusToWinError.Call(status)
	return windows.Errno(code)
}

func s4uToken(user, domain string, logonType uint32) (windows.Token, error) {
	var lsa windows.Handle
	var mode uint32
	if st, _, _ := procLsaRegisterLogonProcess.Call(uintptr(unsafe.Pointer(newLsaString("deskagent"))), uintptr(unsafe.Pointer(&lsa)), uintptr(unsafe.Pointer(&mode))); st != 0 {
		return 0, fmt.Errorf("LsaRegisterLogonProcess: %w", ntError(st))
	}
	defer procLsaDeregisterLogonProc.Call(uintptr(lsa))
	var pkg uint32
	if st, _, _ := procLsaLookupAuthPackage.Call(uintptr(lsa), uintptr(unsafe.Pointer(newLsaString("MICROSOFT_AUTHENTICATION_PACKAGE_V1_0"))), uintptr(unsafe.Pointer(&pkg))); st != 0 {
		return 0, fmt.Errorf("LsaLookupAuthenticationPackage: %w", ntError(st))
	}
	userW := windows.StringToUTF16(user)
	domainW := windows.StringToUTF16(domain)
	headerSize := int(unsafe.Sizeof(s4uLogon{}))
	userBytes := (len(userW) - 1) * 2
	domainBytes := (len(domainW) - 1) * 2
	buf := make([]byte, headerSize+userBytes+domainBytes+4)
	base := uintptr(unsafe.Pointer(&buf[0]))
	logon := (*s4uLogon)(unsafe.Pointer(&buf[0]))
	const msv1S4ULogon = 12
	logon.MessageType = msv1S4ULogon
	copy(buf[headerSize:], unsafe.Slice((*byte)(unsafe.Pointer(&userW[0])), userBytes))
	copy(buf[headerSize+userBytes:], unsafe.Slice((*byte)(unsafe.Pointer(&domainW[0])), domainBytes))
	logon.UserPrincipalName = unicodeString{Length: uint16(userBytes), MaximumLength: uint16(userBytes), Buffer: base + uintptr(headerSize)}
	logon.DomainName = unicodeString{Length: uint16(domainBytes), MaximumLength: uint16(domainBytes), Buffer: base + uintptr(headerSize+userBytes)}

	interactive, err := windows.CreateWellKnownSid(windows.WinInteractiveSid)
	if err != nil {
		return 0, err
	}
	local, err := windows.CreateWellKnownSid(windows.WinLocalSid)
	if err != nil {
		return 0, err
	}
	type tokenGroups2 struct {
		GroupCount uint32
		Groups     [2]windows.SIDAndAttributes
	}
	const groupFlags = windows.SE_GROUP_MANDATORY | windows.SE_GROUP_ENABLED | windows.SE_GROUP_ENABLED_BY_DEFAULT
	groups := tokenGroups2{GroupCount: 2, Groups: [2]windows.SIDAndAttributes{{Sid: interactive, Attributes: groupFlags}, {Sid: local, Attributes: groupFlags}}}

	var source tokenSource
	copy(source.SourceName[:], "User32  ")
	procAllocateLocallyUniqueId.Call(uintptr(unsafe.Pointer(&source.SourceIdentifier)))

	var profile uintptr
	var profileLen uint32
	var logonID windows.LUID
	var token windows.Token
	var quotas quotaLimits
	var sub uintptr
	st, _, _ := procLsaLogonUser.Call(
		uintptr(lsa),
		uintptr(unsafe.Pointer(newLsaString("deskagent"))),
		uintptr(logonType),
		uintptr(pkg),
		base,
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&groups)),
		uintptr(unsafe.Pointer(&source)),
		uintptr(unsafe.Pointer(&profile)),
		uintptr(unsafe.Pointer(&profileLen)),
		uintptr(unsafe.Pointer(&logonID)),
		uintptr(unsafe.Pointer(&token)),
		uintptr(unsafe.Pointer(&quotas)),
		uintptr(unsafe.Pointer(&sub)),
	)
	if profile != 0 {
		procLsaFreeReturnBuffer.Call(profile)
	}
	if st != 0 {
		return 0, fmt.Errorf("LsaLogonUser(type %d): %w (sub 0x%x)", logonType, ntError(st), sub)
	}
	return token, nil
}

func s4uSessionToken(user, domain string, session uint32, limited bool) (windows.Token, *windows.SID, error) {
	var tok windows.Token
	var err error
	for _, logonType := range []uint32{2, 4, 3} {
		tok, err = s4uToken(user, domain, logonType)
		if err == nil {
			break
		}
	}
	if err != nil {
		return 0, nil, err
	}
	var primary windows.Token
	err = windows.DuplicateTokenEx(tok, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary)
	tok.Close()
	if err != nil {
		return 0, nil, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	if limited {
		lim, err := limitedToken(primary)
		primary.Close()
		if err != nil {
			return 0, nil, err
		}
		primary = lim
	}
	sid := session
	if err := windows.SetTokenInformation(primary, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), uint32(unsafe.Sizeof(sid))); err != nil {
		primary.Close()
		return 0, nil, fmt.Errorf("SetTokenInformation(session %d): %w", session, err)
	}
	user2, err := primary.GetTokenUser()
	if err != nil {
		primary.Close()
		return 0, nil, err
	}
	owned, err := user2.User.Sid.Copy()
	if err != nil {
		primary.Close()
		return 0, nil, err
	}
	return primary, owned, nil
}
