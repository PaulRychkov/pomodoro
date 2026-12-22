//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func startSelf(args []string, show uint16) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("own executable: %w", err)
	}
	parts := []string{syscall.EscapeArg(exe)}
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	cmd, err := syscall.UTF16PtrFromString(strings.Join(parts, " "))
	if err != nil {
		return fmt.Errorf("command line: %w", err)
	}
	si := &syscall.StartupInfo{Flags: syscall.STARTF_USESHOWWINDOW, ShowWindow: show}
	si.Cb = uint32(unsafe.Sizeof(*si))
	var pi syscall.ProcessInformation
	if err := syscall.CreateProcess(nil, cmd, nil, nil, false, 0, nil, nil, si, &pi); err != nil {
		return fmt.Errorf("create process: %w", err)
	}
	_ = syscall.CloseHandle(pi.Thread)
	_ = syscall.CloseHandle(pi.Process)
	return nil
}

func relaunchSelf(restarts int, closed bool) error {
	return startSelf(relaunchArgs(os.Getpid(), restarts, closed), swShowNoActivate)
}

func waitProcessExit(pid int, timeout time.Duration) bool {
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return true
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	ev, err := syscall.WaitForSingleObject(h, uint32(timeout/time.Millisecond))
	return err == nil && ev == syscall.WAIT_OBJECT_0
}
