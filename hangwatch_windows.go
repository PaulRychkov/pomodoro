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

const (
	swHide                    = 0
	processQueryInformation   = 0x0400
	processVMRead             = 0x0010
	processDupHandle          = 0x0040
	miniDumpWithHandleData    = 0x00000004
	miniDumpWithUnloadedMods  = 0x00000020
	miniDumpWithProcessThread = 0x00000100
	miniDumpWithThreadInfo    = 0x00001000
	argDumpPID                = "--dump-pid="
	argDumpFile               = "--dump-file="
)

var procMiniDumpWriteDump = syscall.NewLazyDLL("dbghelp.dll").NewProc("MiniDumpWriteDump")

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

func requestMinidump(path string) error {
	return startSelf([]string{fmt.Sprintf("%s%d", argDumpPID, os.Getpid()), argDumpFile + path}, swHide)
}

func runDumperIfAsked(args []string) bool {
	var pid int
	var path string
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, argDumpPID):
			_, _ = fmt.Sscanf(strings.TrimPrefix(a, argDumpPID), "%d", &pid)
		case strings.HasPrefix(a, argDumpFile):
			path = strings.TrimPrefix(a, argDumpFile)
		}
	}
	if pid == 0 || path == "" {
		return false
	}
	if err := writeMinidump(pid, path); err != nil {
		_ = os.WriteFile(path+".error.txt", []byte(err.Error()), 0o644)
	}
	return true
}

func writeMinidump(pid int, path string) error {
	h, err := syscall.OpenProcess(processQueryInformation|processVMRead|processDupHandle, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("open process %d: %w", pid, err)
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create dump file: %w", err)
	}
	defer func() { _ = f.Close() }()
	kind := uintptr(miniDumpWithHandleData | miniDumpWithUnloadedMods | miniDumpWithProcessThread | miniDumpWithThreadInfo)
	ok, _, callErr := procMiniDumpWriteDump.Call(uintptr(h), uintptr(pid), f.Fd(), kind, 0, 0, 0)
	if ok == 0 {
		return fmt.Errorf("MiniDumpWriteDump: %w", callErr)
	}
	return nil
}
