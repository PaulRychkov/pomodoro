//go:build windows

package main

import (
	"math"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	wailsWindowClass        = "wailsWindow"
	swShowMinimized         = 2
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
	swpNoSendChanging       = 0x0400
	gwlExStyle              = -20
	wsExNoActivate          = 0x08000000
	wmNull                  = 0x0000
	smtoAbortIfHung         = 0x0002
	smtoErrorOnExit         = 0x0020
	rgnOr                   = 2
	gwHwndPrev              = 3
	wsExTopmost             = 0x00000008
	swpNoOwnerZOrder        = 0x0200
	maxWindowsAbove         = 256
	swpNoZOrder             = 0x0004
	vkLButton               = 0x01
	keyDownBit              = 0x8000
	dragThreshold           = 3
	dragPoll                = 8 * time.Millisecond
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
	procSetWindowRgn             = user32.NewProc("SetWindowRgn")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procIsWindow                 = user32.NewProc("IsWindow")
	gdi32                        = syscall.NewLazyDLL("gdi32.dll")
	procCreateRectRgn            = gdi32.NewProc("CreateRectRgn")
	procCombineRgn               = gdi32.NewProc("CombineRgn")
	procDeleteObject             = gdi32.NewProc("DeleteObject")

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

func placeRestPill(width, height int, spots ...placeSpot) bool {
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
	y := screen.Top
	for _, s := range spots {
		if s.At == nil {
			continue
		}
		if m, found := monitorAt(s.At.X, s.At.Y+scaled(s.Depth, scale)/2); found {
			x, y = keepInside(s.At.X-w/2, s.At.Y, w, h, screenRect(m.RcMonitor))
			break
		}
	}
	pillAnchor.place(x+w/2, y)
	return setWindowPosAsync(hwnd, hwndTopmost, winRect{Left: x, Top: y, Right: x + w, Bottom: y + h}, swpShowWindow|swpNoSendChanging)
}

func settleRestPill() (screenPoint, bool) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return screenPoint{}, false
	}
	window, ok := windowRect(hwnd)
	if !ok {
		return screenPoint{}, false
	}
	center, top, ok := pillAnchor.get()
	if !ok {
		return screenPoint{}, false
	}
	w, h := window.Right-window.Left, window.Bottom-window.Top
	screen, ok := monitorNear(center, top+h/2)
	if !ok {
		return screenPoint{}, false
	}
	x, y := keepInside(center-w/2, top, w, h, screenRect(screen.RcMonitor))
	pillAnchor.place(x+w/2, y)
	setWindowPosAsync(hwnd, 0, winRect{Left: x, Top: y, Right: x + w, Bottom: y + h}, swpNoSize|swpNoZOrder|swpNoOwnerZOrder)
	return screenPoint{X: x + w/2, Y: y}, true
}

func pixelRect(r cssRect, scale float64) winRect {
	return winRect{
		Left:   int32(math.Floor(r.X * scale)),
		Top:    int32(math.Floor(r.Y * scale)),
		Right:  int32(math.Ceil((r.X + r.W) * scale)),
		Bottom: int32(math.Ceil((r.Y + r.H) * scale)),
	}
}

func rectRegion(r winRect) uintptr {
	h, _, _ := procCreateRectRgn.Call(uintptr(int(r.Left)), uintptr(int(r.Top)), uintptr(int(r.Right)), uintptr(int(r.Bottom)))
	return h
}

func setOverlayRegion(l overlayLayout) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	scale := windowScale(hwnd)
	rgn := rectRegion(pixelRect(l.Circle, scale))
	if rgn == 0 {
		return false
	}
	if !l.Card.empty() {
		if card := rectRegion(pixelRect(l.Card, scale)); card != 0 {
			_, _, _ = procCombineRgn.Call(rgn, rgn, card, rgnOr)
			_, _, _ = procDeleteObject.Call(card)
		}
	}
	if ok, _, _ := procSetWindowRgn.Call(hwnd, rgn, 1); ok == 0 {
		_, _, _ = procDeleteObject.Call(rgn)
		return false
	}
	return true
}

func setPillRegion(r cssRect) bool {
	return setOverlayRegion(overlayLayout{Circle: r})
}

func clearWindowRegion() {
	if hwnd := ownWindow(); hwnd != 0 {
		_, _, _ = procSetWindowRgn.Call(hwnd, 0, 1)
	}
}

type overlayAnchor struct {
	mu     sync.Mutex
	set    bool
	center int32
	top    int32
}

var anchor, pillAnchor overlayAnchor

func (a *overlayAnchor) place(center, top int32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.set, a.center, a.top = true, center, top
}

func (a *overlayAnchor) get() (center, top int32, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.center, a.top, a.set
}

func placeOverlay(l overlayLayout, hiddenFraction float64, pref *screenPoint) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	info, ok := monitorOf(hwnd)
	if !ok {
		return false
	}
	scale := windowScale(hwnd)
	w, h := scaled(l.FrameW, scale), scaled(l.FrameH, scale)
	circle := scaled(int(l.Circle.H), scale)
	screen := info.RcMonitor
	x := screen.Left + (screen.Right-screen.Left-w)/2
	y := screen.Top - int32(math.Round(float64(circle)*hiddenFraction))
	if pref != nil && pointOnScreen(pref.X, pref.Y+circle/2) {
		x, y = pref.X-w/2, pref.Y
	}
	anchor.place(x+w/2, y)
	setOverlayRegion(l)
	return setWindowPosAsync(hwnd, hwndTopmost, winRect{Left: x, Top: y, Right: x + w, Bottom: y + h}, swpShowWindow)
}

func resizeOverlayKeepingCircle(l overlayLayout) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	center, top, ok := anchor.get()
	if !ok {
		window, known := windowRect(hwnd)
		if !known {
			return false
		}
		center, top = (window.Left+window.Right)/2, window.Top
	}
	scale := windowScale(hwnd)
	w, h := scaled(l.FrameW, scale), scaled(l.FrameH, scale)
	x := center - w/2
	setOverlayRegion(l)
	return setWindowPosAsync(hwnd, hwndTopmost, winRect{Left: x, Top: top, Right: x + w, Bottom: top + h}, swpShowWindow)
}

func cursorInOverlay(l overlayLayout) (inside, known bool) {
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
	scale := windowScale(hwnd)
	return l.hovered(float64(p.X-window.Left)/scale, float64(p.Y-window.Top)/scale), true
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

func coveredByTopmost() bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	own, ok := windowRect(hwnd)
	if !ok {
		return false
	}
	probe := winPoint{X: (own.Left + own.Right) / 2, Y: own.Top + 2}
	if info, ok := monitorOf(hwnd); ok && probe.Y < info.RcMonitor.Top+2 {
		probe.Y = info.RcMonitor.Top + 2
	}
	cur := hwnd
	for i := 0; i < maxWindowsAbove; i++ {
		prev, _, _ := procGetWindow.Call(cur, gwHwndPrev)
		if prev == 0 {
			return false
		}
		cur = prev
		if visible, _, _ := procIsWindowVisible.Call(prev); visible == 0 {
			continue
		}
		exIndex := int32(gwlExStyle)
		ex, _, _ := procGetWindowLongPtrW.Call(prev, uintptr(exIndex))
		if ex&wsExTopmost == 0 {
			return false
		}
		r, ok := windowRect(prev)
		if ok && r.Right-r.Left >= own.Right-own.Left && probe.X >= r.Left && probe.X < r.Right && probe.Y >= r.Top && probe.Y < r.Bottom {
			return true
		}
	}
	return false
}

func raiseAboveTopmost() {
	if hwnd := ownWindow(); hwnd != 0 {
		_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZOrder|swpAsyncWindowPos)
	}
}

func leftButtonDown() bool {
	state, _, _ := procGetAsyncKeyState.Call(vkLButton)
	return state&keyDownBit != 0
}

func followCursorDrag(clientX, clientY float64, at *overlayAnchor, still func() bool) bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	start, ok := windowRect(hwnd)
	if !ok {
		return false
	}
	if center, top, placed := at.get(); placed {
		width, height := start.Right-start.Left, start.Bottom-start.Top
		start = winRect{Left: center - width/2, Top: top, Right: center - width/2 + width, Bottom: top + height}
	}
	scale := windowScale(hwnd)
	press := winPoint{X: start.Left + int32(math.Round(clientX*scale)), Y: start.Top + int32(math.Round(clientY*scale))}
	w, h := start.Right-start.Left, start.Bottom-start.Top
	moved := false
	ticker := time.NewTicker(dragPoll)
	defer ticker.Stop()
	for range ticker.C {
		if !leftButtonDown() || !still() {
			return moved
		}
		var p winPoint
		if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
			continue
		}
		dx, dy := p.X-press.X, p.Y-press.Y
		if !moved && dx <= dragThreshold && dx >= -dragThreshold && dy <= dragThreshold && dy >= -dragThreshold {
			continue
		}
		moved = true
		at.place(start.Left+dx+w/2, start.Top+dy)
		setWindowPosAsync(hwnd, 0, winRect{Left: start.Left + dx, Top: start.Top + dy, Right: start.Left + dx + w, Bottom: start.Top + dy + h}, swpNoSize|swpNoZOrder|swpNoOwnerZOrder)
	}
	return moved
}

func monitorAt(x, y int32) (monitorInfo, bool) {
	return monitorFrom(x, y, monitorDefaultToNull)
}

func monitorNear(x, y int32) (monitorInfo, bool) {
	return monitorFrom(x, y, monitorDefaultToNearest)
}

func monitorFrom(x, y int32, fallback uintptr) (monitorInfo, bool) {
	m, _, _ := procMonitorFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, fallback)
	if m == 0 {
		return monitorInfo{}, false
	}
	info := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	ok, _, _ := procGetMonitorInfoW.Call(m, uintptr(unsafe.Pointer(&info)))
	return info, ok != 0
}

func pointOnScreen(x, y int32) bool {
	m, _, _ := procMonitorFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, monitorDefaultToNull)
	return m != 0
}

func overlayAnchorNow() (center, top int32, ok bool) {
	return anchor.get()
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
	exIndex := int32(gwlExStyle)
	if ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintptr(exIndex)); ex&wsExTopmost != 0 {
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
