package main

import "math"

const (
	mainDefaultW = 980
	mainDefaultH = 700
	mainMinW     = 480
	mainMinH     = 360
)

func scaled(v int, scale float64) int32 {
	return int32(math.Round(float64(v) * scale))
}

func saneMainSize(w, h int32, scale float64) (int32, int32) {
	if scale <= 0 {
		scale = 1
	}
	if float64(w) >= mainMinW*scale && float64(h) >= mainMinH*scale {
		return w, h
	}
	return scaled(mainDefaultW, scale), scaled(mainDefaultH, scale)
}
