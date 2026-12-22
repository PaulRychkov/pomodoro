//go:build windows

package main

import (
	"errors"
	"syscall"
	"unsafe"
)

const (
	swHide               = 0
	swShow               = 5
	swRestore            = 9
	asfwAny              = ^uintptr(0)
	errorAlreadyExists   = syscall.Errno(183)
	instanceMutexPrefix  = `Local\`
	instanceMutexPostfix = "-alive"
	sightGrid            = 6
	gaRoot               = 2
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW             = kernel32.NewProc("CreateMutexW")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procWindowFromPoint          = user32.NewProc("WindowFromPoint")
	procGetAncestor              = user32.NewProc("GetAncestor")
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
	if hwnd == 0 || !windowShown() || isIconic(hwnd) {
		return false
	}
	r, ok := windowRect(hwnd)
	if !ok {
		return true
	}
	stepX, stepY := (r.Right-r.Left)/sightGrid, (r.Bottom-r.Top)/sightGrid
	for i := int32(0); i < sightGrid; i++ {
		for j := int32(0); j < sightGrid; j++ {
			if rootWindowAt(winPoint{X: r.Left + stepX*i + stepX/2, Y: r.Top + stepY*j + stepY/2}) == hwnd {
				return true
			}
		}
	}
	return false
}

func rootWindowAt(p winPoint) uintptr {
	hit, _, _ := procWindowFromPoint.Call(uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32)
	if hit == 0 {
		return 0
	}
	root, _, _ := procGetAncestor.Call(hit, gaRoot)
	return root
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
