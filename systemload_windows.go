//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const shellTrayClass = "Shell_TrayWnd"

var (
	procFindWindowW          = user32.NewProc("FindWindowW")
	procGlobalMemoryStatusEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func shellResponds(timeoutMs uint32) (responsive, known bool) {
	class, err := syscall.UTF16PtrFromString(shellTrayClass)
	if err != nil {
		return false, false
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), 0)
	if hwnd == 0 {
		return false, false
	}
	var result uintptr
	ok, _, _ := procSendMessageTimeoutW.Call(hwnd, wmNull, 0, 0, smtoAbortIfHung|smtoErrorOnExit, uintptr(timeoutMs), uintptr(unsafe.Pointer(&result)))
	return ok != 0, true
}

func readMemoryLoad() (memoryLoad, bool) {
	status := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return memoryLoad{}, false
	}
	return memoryLoad{
		Percent:       status.MemoryLoad,
		FreeRAMMB:     status.AvailPhys >> 20,
		TotalRAMMB:    status.TotalPhys >> 20,
		FreeCommitMB:  status.AvailPageFile >> 20,
		TotalCommitMB: status.TotalPageFile >> 20,
	}, true
}
