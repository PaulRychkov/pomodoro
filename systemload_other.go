//go:build !windows

package main

func shellResponds(uint32) (bool, bool) { return false, false }

func readMemoryLoad() (memoryLoad, bool) { return memoryLoad{}, false }
