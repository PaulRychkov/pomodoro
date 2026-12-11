//go:build !windows

package main

func showWithoutActivation() {}

func placeAtTopCenter(int, int, float64) bool { return false }

func placeOverlay(overlayLayout, float64) bool { return false }

func resizeOverlayKeepingCircle(overlayLayout) bool { return false }

func setOverlayRegion(overlayLayout) bool { return false }

func clearWindowRegion() {}

func cursorInOverlay(overlayLayout) (bool, bool) { return false, false }

type windowPlacement struct {
	minimised bool
	valid     bool
}

func savePlacement() windowPlacement { return windowPlacement{} }

func restoreMainWindow(windowPlacement, bool, bool) bool { return false }

func setNoActivate(bool) {}

func uiResponds(uint32) (bool, bool) { return false, false }

func coveredByTopmost() bool { return false }

func raiseAboveTopmost() {}

func followCursorDrag(float64, float64) bool { return false }
