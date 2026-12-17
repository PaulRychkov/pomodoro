//go:build windows

package activity

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	processQueryLimited     = 0x1000
	monitorDefaultToNearest = 2
	halftone                = 4
	srcCopy                 = 0x00CC0020
	dibRGBColors            = 0
	th32csSnapProcess       = 0x2
	agentProbeTTL           = 15 * time.Second
	agentProbeDepth         = 8
	desktopReadObjects      = 0x0001
	uoiName                 = 2
	inputPoll               = 100 * time.Millisecond
	rawInputLag             = 500 * time.Millisecond
	unheardDevice           = ^uintptr(0)
)

var (
	user32                         = syscall.NewLazyDLL("user32.dll")
	gdi32                          = syscall.NewLazyDLL("gdi32.dll")
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID   = user32.NewProc("GetWindowThreadProcessId")
	procInternalGetWindowText      = user32.NewProc("InternalGetWindowText")
	procGetClassNameW              = user32.NewProc("GetClassNameW")
	procFindWindowExW              = user32.NewProc("FindWindowExW")
	coreWindowClass, _             = syscall.UTF16PtrFromString("Windows.UI.Core.CoreWindow")
	procGetLastInputInfo           = user32.NewProc("GetLastInputInfo")
	procOpenInputDesktop           = user32.NewProc("OpenInputDesktop")
	procCloseDesktop               = user32.NewProc("CloseDesktop")
	procGetUserObjectInformationW  = user32.NewProc("GetUserObjectInformationW")
	procGetWindowRect              = user32.NewProc("GetWindowRect")
	procIsIconic                   = user32.NewProc("IsIconic")
	procMonitorFromWindow          = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")
	procGetDC                      = user32.NewProc("GetDC")
	procReleaseDC                  = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC         = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap     = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject               = gdi32.NewProc("SelectObject")
	procSetStretchBltMode          = gdi32.NewProc("SetStretchBltMode")
	procSetBrushOrgEx              = gdi32.NewProc("SetBrushOrgEx")
	procStretchBlt                 = gdi32.NewProc("StretchBlt")
	procGetDIBits                  = gdi32.NewProc("GetDIBits")
	procDeleteObject               = gdi32.NewProc("DeleteObject")
	procDeleteDC                   = gdi32.NewProc("DeleteDC")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procGetTickCount               = kernel32.NewProc("GetTickCount")
	procCreateToolhelp32Snapshot   = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW            = kernel32.NewProc("Process32FirstW")
	procProcess32NextW             = kernel32.NewProc("Process32NextW")
)

type processEntry32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

type agentProbe struct {
	agent string
	at    time.Time
}

type rect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rect
	RcWork    rect
	DwFlags   uint32
}

type lastInputInfo struct {
	CbSize uint32
	DwTime uint32
}

type bitmapInfo struct {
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
	Colors        [4]uint32
}

type procInfo struct {
	app  string
	path string
}

type winSampler struct {
	ownPID     uint32
	mu         sync.Mutex
	procs      map[uint32]procInfo
	agents     map[uint32]agentProbe
	hands      *Hands
	calls      *CallDetector
	inputWatch sync.Once
}

func NewSampler(ownPID uint32) Sampler {
	return &winSampler{ownPID: ownPID, procs: map[uint32]procInfo{}, agents: map[uint32]agentProbe{}, calls: NewCallDetector(ownPID),
		hands: NewHands(time.Now().Add(-idleDuration()))}
}

func (s *winSampler) Sample(now time.Time) (Sample, error) {
	s.inputWatch.Do(func() {
		go listenRawInput(s.hands)
		go s.watchUnheardInput()
		go watchAudio(s.calls, func(pid uint32) string { return s.process(pid).app })
	})
	w, err := s.Foreground()
	if err != nil {
		return Sample{}, err
	}
	out := Sample{At: now, Window: w, LastInput: s.hands.Last(now)}
	out.Call, out.CallSeen = s.calls.State(now)
	if w.Handle == 0 {
		out.SecureDesktop = secureDesktop()
	}
	classify(&out, s.ownPID)
	return out, nil
}

func secureDesktop() bool {
	desk, _, _ := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if desk == 0 {
		return true
	}
	defer procCloseDesktop.Call(desk)
	name := make([]uint16, 64)
	var needed uint32
	ok, _, _ := procGetUserObjectInformationW.Call(desk, uoiName, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&needed)))
	if ok == 0 {
		return false
	}
	return !strings.EqualFold(syscall.UTF16ToString(name), "Default")
}

func (s *winSampler) watchUnheardInput() {
	ticker := time.NewTicker(inputPoll)
	defer ticker.Stop()
	var seen uint32
	for range ticker.C {
		at, ok := lastInputTick()
		if !ok || at == seen {
			continue
		}
		first := seen == 0
		seen = at
		tick, _, _ := procGetTickCount.Call()
		when := time.Now().Add(-time.Duration(uint32(tick)-at) * time.Millisecond)
		if !first && absDuration(when.Sub(s.hands.Touched())) > rawInputLag {
			s.hands.Observe(Stroke{At: when, Device: unheardDevice, Kind: StrokeOther})
		}
	}
}

func lastInputTick() (uint32, bool) {
	info := lastInputInfo{CbSize: uint32(unsafe.Sizeof(lastInputInfo{}))}
	if ok, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0, false
	}
	return info.DwTime, true
}

func idleDuration() time.Duration {
	info := lastInputInfo{CbSize: uint32(unsafe.Sizeof(lastInputInfo{}))}
	if ok, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0
	}
	tick, _, _ := procGetTickCount.Call()
	return time.Duration(uint32(tick)-info.DwTime) * time.Millisecond
}

func (s *winSampler) Foreground() (Window, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return Window{}, nil
	}
	pid := windowPID(hwnd)
	title := make([]uint16, 512)
	n, _, _ := procInternalGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	class := make([]uint16, 128)
	c, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	info := s.process(pid)
	if info.app == frameHost {
		if core, _, _ := procFindWindowExW.Call(hwnd, 0, uintptr(unsafe.Pointer(coreWindowClass)), 0); core != 0 {
			pid = windowPID(core)
			info = s.process(pid)
		}
	}
	w := Window{
		Handle: hwnd,
		PID:    pid,
		App:    info.app,
		Path:   info.path,
		Title:  syscall.UTF16ToString(title[:n]),
		Class:  syscall.UTF16ToString(class[:c]),
	}
	if devApps[info.app] && !aiAgentApps[info.app] {
		w.AIAgent = s.aiAgentUnder(pid)
	}
	return w, nil
}

func windowPID(hwnd uintptr) uint32 {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func (s *winSampler) aiAgentUnder(pid uint32) string {
	s.mu.Lock()
	if p, ok := s.agents[pid]; ok && time.Since(p.at) < agentProbeTTL {
		s.mu.Unlock()
		return p.agent
	}
	s.mu.Unlock()
	agent := findAgentUnder(pid)
	s.mu.Lock()
	if len(s.agents) > 64 {
		s.agents = map[uint32]agentProbe{}
	}
	s.agents[pid] = agentProbe{agent: agent, at: time.Now()}
	s.mu.Unlock()
	return agent
}

func findAgentUnder(root uint32) string {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return ""
	}
	defer procCloseHandle.Call(snap)
	type candidate struct {
		pid  uint32
		name string
	}
	parents := map[uint32]uint32{}
	var found []candidate
	e := processEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for ok, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&e))); ok != 0; ok, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&e))) {
		parents[e.ProcessID] = e.ParentProcessID
		name := strings.ToLower(strings.TrimSuffix(syscall.UTF16ToString(e.ExeFile[:]), ".exe"))
		if aiAgentApps[name] {
			found = append(found, candidate{pid: e.ProcessID, name: name})
		}
	}
	for _, c := range found {
		cur := c.pid
		for depth := 0; depth < agentProbeDepth && cur != 0; depth++ {
			cur = parents[cur]
			if cur == root {
				return c.name
			}
		}
	}
	return ""
}

func (s *winSampler) process(pid uint32) procInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if info, ok := s.procs[pid]; ok {
		return info
	}
	info := procInfo{}
	h, _, _ := procOpenProcess.Call(processQueryLimited, 0, uintptr(pid))
	if h != 0 {
		buf := make([]uint16, 1024)
		size := uint32(len(buf))
		if ok, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok != 0 {
			info.path = syscall.UTF16ToString(buf[:size])
			base := filepath.Base(info.path)
			info.app = strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
		}
		_, _, _ = procCloseHandle.Call(h)
	}
	if len(s.procs) > 512 {
		s.procs = map[uint32]procInfo{}
	}
	s.procs[pid] = info
	return info
}

func visibleRect(w Window) (rect, error) {
	if w.Handle == 0 {
		return rect{}, errors.New("no window")
	}
	if iconic, _, _ := procIsIconic.Call(w.Handle); iconic != 0 {
		return rect{}, errors.New("window is minimised")
	}
	var r rect
	if ok, _, _ := procGetWindowRect.Call(w.Handle, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return rect{}, errors.New("window rect unavailable")
	}
	monitor, _, _ := procMonitorFromWindow.Call(w.Handle, monitorDefaultToNearest)
	mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&mi))); ok != 0 {
		m := mi.RcMonitor
		r.Left = max(r.Left, m.Left)
		r.Top = max(r.Top, m.Top)
		r.Right = min(r.Right, m.Right)
		r.Bottom = min(r.Bottom, m.Bottom)
	}
	if r.Right-r.Left < 8 || r.Bottom-r.Top < 8 {
		return rect{}, errors.New("window is not visible")
	}
	return r, nil
}

func (s *winSampler) Thumb(w Window) ([]byte, error) {
	r, err := visibleRect(w)
	if err != nil {
		return nil, err
	}
	bgra, err := capture(r, thumbWidth, thumbHeight)
	if err != nil {
		return nil, err
	}
	return grayscale(bgra), nil
}

func (s *winSampler) Shot(w Window, maxWidth int) ([]byte, error) {
	r, err := visibleRect(w)
	if err != nil {
		return nil, err
	}
	width, height := scaledSize(int(r.Right-r.Left), int(r.Bottom-r.Top), maxWidth)
	bgra, err := capture(r, width, height)
	if err != nil {
		return nil, err
	}
	return encodeJPEG(bgra, width, height)
}

func capture(r rect, w, h int) ([]byte, error) {
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("screen dc unavailable")
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("memory dc unavailable")
	}
	defer procDeleteDC.Call(mem)
	bmp, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, errors.New("bitmap unavailable")
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(mem, bmp)
	_, _, _ = procSetStretchBltMode.Call(mem, halftone)
	_, _, _ = procSetBrushOrgEx.Call(mem, 0, 0, 0)
	ok, _, _ := procStretchBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen,
		uintptr(int(r.Left)), uintptr(int(r.Top)), uintptr(int(r.Right-r.Left)), uintptr(int(r.Bottom-r.Top)), srcCopy)
	_, _, _ = procSelectObject.Call(mem, old)
	if ok == 0 {
		return nil, errors.New("screen copy failed")
	}
	bi := bitmapInfo{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Offsetof(bi.Colors))
	buf := make([]byte, w*h*4)
	lines, _, _ := procGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), dibRGBColors)
	if int(lines) != h {
		return nil, errors.New("bitmap read failed")
	}
	return buf, nil
}
