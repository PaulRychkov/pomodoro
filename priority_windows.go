//go:build windows

package main

import (
	"errors"
	"fmt"
	"unsafe"
)

const (
	aboveNormalPriorityClass   = 0x00008000
	processPowerThrottling     = 4
	powerThrottlingVersion     = 1
	throttleExecutionSpeed     = 0x1
	throttleIgnoreTimerSetting = 0x4
)

var (
	procGetCurrentProcess     = kernel32.NewProc("GetCurrentProcess")
	procSetPriorityClass      = kernel32.NewProc("SetPriorityClass")
	procSetProcessInformation = kernel32.NewProc("SetProcessInformation")
)

type powerThrottlingState struct {
	Version     uint32
	ControlMask uint32
	StateMask   uint32
}

func runAheadOfLoad() error {
	process, _, _ := procGetCurrentProcess.Call()
	var failed error
	if ok, _, err := procSetPriorityClass.Call(process, aboveNormalPriorityClass); ok == 0 {
		failed = fmt.Errorf("raise the priority: %w", err)
	}
	state := powerThrottlingState{Version: powerThrottlingVersion, ControlMask: throttleExecutionSpeed | throttleIgnoreTimerSetting}
	if ok, _, err := procSetProcessInformation.Call(process, processPowerThrottling, uintptr(unsafe.Pointer(&state)), unsafe.Sizeof(state)); ok == 0 {
		failed = errors.Join(failed, fmt.Errorf("leave the efficiency mode: %w", err))
	}
	return failed
}
