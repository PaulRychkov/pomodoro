//go:build windows

package main

import "testing"

func TestTheAppIsScheduledAheadOfOrdinaryLoad(t *testing.T) {
	if err := runAheadOfLoad(); err != nil {
		t.Fatal(err)
	}
	process, _, _ := procGetCurrentProcess.Call()
	class, _, err := kernel32.NewProc("GetPriorityClass").Call(process)
	if class != aboveNormalPriorityClass {
		t.Fatalf("priority class %#x, %v", class, err)
	}
}
