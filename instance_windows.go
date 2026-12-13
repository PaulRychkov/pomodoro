//go:build windows

package main

import (
	"errors"
	"syscall"
	"unsafe"
)

const (
	swShow               = 5
	swRestore            = 9
	asfwAny              = ^uintptr(0)
	errorAlreadyExists   = syscall.Errno(183)
	instanceMutexPrefix  = `Local\`
	instanceMutexPostfix = "-alive"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW             = kernel32.NewProc("CreateMutexW")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

func claimInstance(id string) (running bool) {
	name, err := syscall.UTF16PtrFromString(instanceMutexPrefix + id + instanceMutexPostfix)
	if err != nil {
		return false
	}
	_, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	return errors.Is(callErr, errorAlreadyExists)
}

func allowForeground() {
	_, _, _ = procAllowSetForegroundWindow.Call(asfwAny)
}

func windowShown() bool {
	hwnd := ownWindow()
	if hwnd == 0 {
		return false
	}
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	return visible != 0
}

func windowInSight() bool {
	hwnd := ownWindow()
	return hwnd != 0 && windowShown() && !isIconic(hwnd)
}

func hideWindow() {
	if hwnd := ownWindow(); hwnd != 0 {
		showWindowAsync(hwnd, swHide)
	}
}

func activateWindow() {
	hwnd := ownWindow()
	if hwnd == 0 {
		return
	}
	cmd := uintptr(swShow)
	if isIconic(hwnd) {
		cmd = swRestore
	}
	showWindowAsync(hwnd, cmd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}
