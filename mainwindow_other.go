//go:build !windows

package main

import (
	"time"

	"github.com/PaulRychkov/pomodoro/internal/widget"
)

type windowPlacement struct {
	minimised bool
	valid     bool
}

func savePlacement() windowPlacement { return windowPlacement{} }

func restoreMainWindow(windowPlacement, bool, bool) bool { return false }

func tuckMain() {}

func mainInFront() bool { return false }

func giveKeysToPage() {}

func mainWindowSpot() widget.Point { return widget.Point{} }

func uiResponds(uint32) (bool, bool) { return false, false }

func placementFromRect(screenRect) windowPlacement { return windowPlacement{} }

func placementRect(windowPlacement) (screenRect, bool) { return screenRect{}, false }

func visibleMainPlacement() (windowPlacement, bool) { return windowPlacement{}, false }

func placeMainAtStart(windowPlacement) bool { return false }

func foregroundWindow() uintptr { return 0 }

func keepForeground(uintptr, time.Duration) bool { return false }
