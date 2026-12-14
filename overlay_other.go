//go:build !windows

package main

import "time"

func showWithoutActivation() {}

func placeRestPill(int, int, ...placeSpot) bool { return false }

func settleRestPill() (screenPoint, bool) { return screenPoint{}, false }

func setPillRegion(cssRect) bool { return false }

func placeOverlay(overlayLayout, float64, *screenPoint) bool { return false }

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

type overlayAnchor struct{}

var anchor, pillAnchor overlayAnchor

func followCursorDrag(float64, float64, *overlayAnchor, func() bool) bool { return false }

func overlayAnchorNow() (int32, int32, bool) { return 0, 0, false }

func placementFromRect(screenRect) windowPlacement { return windowPlacement{} }

func placementRect(windowPlacement) (screenRect, bool) { return screenRect{}, false }

func visibleMainPlacement() (windowPlacement, bool) { return windowPlacement{}, false }

func placeMainAtStart(windowPlacement) bool { return false }

func foregroundWindow() uintptr { return 0 }

func keepForeground(uintptr, time.Duration) bool { return false }
