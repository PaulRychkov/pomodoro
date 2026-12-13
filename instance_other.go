//go:build !windows

package main

func claimInstance(string) bool { return false }

func allowForeground() {}

func windowShown() bool { return true }

func windowInSight() bool { return true }

func hideWindow() {}

func activateWindow() {}
