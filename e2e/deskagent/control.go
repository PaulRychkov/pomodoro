//go:build windows

package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procIsWindowVisibleFast = user32.NewProc("IsWindowVisible")
	procSuspendThread       = kernel32.NewProc("SuspendThread")
)

func suspendThread(h windows.Handle) (uint32, error) {
	r, _, err := procSuspendThread.Call(uintptr(h))
	if int32(r) == -1 {
		return 0, err
	}
	return uint32(r), nil
}

func currentThreadDesktop() uintptr {
	h, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	return h
}

func describeFast(h uintptr) Window {
	var r rect
	_, _, _ = procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	idx := int32(gwlExStyle)
	ex, _, _ := procGetWindowLongPtrW.Call(h, uintptr(idx))
	vis, _, _ := procIsWindowVisibleFast.Call(h)
	return Window{
		Hwnd:    fmt.Sprintf("0x%X", h),
		Pid:     windowPid(h),
		X:       r.Left,
		Y:       r.Top,
		W:       r.Right - r.Left,
		H:       r.Bottom - r.Top,
		Visible: vis != 0,
		Topmost: ex&wsExTopmost != 0,
		hwnd:    h,
	}
}

func imagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func (a *agent) underRoot(path string) bool {
	return path != "" && strings.HasPrefix(strings.ToLower(filepath.Clean(path)), a.root)
}

func isAgentImage(path string) bool {
	self, err := os.Executable()
	return err == nil && strings.EqualFold(filepath.Clean(self), filepath.Clean(path))
}

func (a *agent) testImage(path string) bool {
	if !a.underRoot(path) || isAgentImage(path) {
		return false
	}
	toolDir := strings.TrimSuffix(a.root, string(filepath.Separator)) + string(filepath.Separator) + "bin"
	return !strings.EqualFold(filepath.Dir(filepath.Clean(path)), toolDir)
}

func (a *agent) isTest(pid uint32) bool {
	if pid == 0 || pid == uint32(os.Getpid()) {
		return false
	}
	if a.childPids()[pid] {
		return true
	}
	return a.testImage(imagePath(pid))
}

func (a *agent) testProcesses() []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var out []uint32
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID != uint32(os.Getpid()) && a.testImage(imagePath(e.ProcessID)) {
			out = append(out, e.ProcessID)
		}
	}
	return out
}

func (a *agent) handleProcesses(w http.ResponseWriter, _ *http.Request) {
	type proc struct {
		Pid  uint32 `json:"pid"`
		Path string `json:"path"`
	}
	var out []proc
	for _, pid := range a.testProcesses() {
		out = append(out, proc{Pid: pid, Path: imagePath(pid)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *agent) handleObserve(w http.ResponseWriter, r *http.Request) {
	var req observeReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	dir := ""
	if req.Dir != "" {
		var err error
		if dir, err = a.checkPath(req.Dir); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	if req.Ms <= 0 || req.Ms > 120000 {
		req.Ms = 3000
	}
	if dir == "" {
		req.Save = 0
	}
	writeJSON(w, http.StatusOK, a.observe(req, dir))
}

type threadReq struct {
	Pid    uint32 `json:"pid"`
	Class  string `json:"class"`
	Resume bool   `json:"resume"`
}

func (a *agent) windowThread(pid uint32, class string) (uint32, error) {
	var tid uint32
	err := onInputDesktop(func() error {
		for _, win := range desktopWindows(currentThreadDesktop(), map[uint32]bool{pid: true}) {
			if class != "" && win.Class != class {
				continue
			}
			if t, _, _ := procGetWindowThreadProcessID.Call(win.hwnd, 0); t != 0 {
				tid = uint32(t)
				return nil
			}
		}
		return errors.New("no window of that process")
	})
	return tid, err
}

func (a *agent) handleThread(w http.ResponseWriter, r *http.Request) {
	var req threadReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !a.isTest(req.Pid) {
		fail(w, http.StatusConflict, fmt.Errorf("pid %d is not a test process", req.Pid))
		return
	}
	tid, err := a.windowThread(req.Pid, req.Class)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	h, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, tid)
	if err != nil {
		fail(w, http.StatusInternalServerError, fmt.Errorf("OpenThread(%d): %w", tid, err))
		return
	}
	defer windows.CloseHandle(h)
	var count uint32
	if req.Resume {
		count, err = windows.ResumeThread(h)
	} else {
		count, err = suspendThread(h)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	a.log.Printf("thread %d of pid %d resume=%v previous count %d", tid, req.Pid, req.Resume, count)
	writeJSON(w, http.StatusOK, map[string]any{"tid": tid, "previous": count})
}
