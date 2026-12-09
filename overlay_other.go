//go:build !windows

package main

func showWithoutActivation() {}

func placeAtTopCenter(float64) bool { return false }

func dropTopmost() {}

type windowPlacement struct{}

func savePlacement() windowPlacement { return windowPlacement{} }

func restorePlacement(windowPlacement) bool { return false }

func setNoActivate(bool) {}
