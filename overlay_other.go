//go:build !windows

package main

func showWithoutActivation() {}

func placeAtTopCenter(int, int, float64) bool { return false }

func resizeKeepingTopCenter(int, int) bool { return false }

func cursorOverOwnWindow() (bool, bool) { return false, false }

type windowPlacement struct {
	minimised bool
	valid     bool
}

func savePlacement() windowPlacement { return windowPlacement{} }

func restoreMainWindow(windowPlacement, bool, bool) bool { return false }

func setNoActivate(bool) {}

func uiResponds(uint32) (bool, bool) { return false, false }
