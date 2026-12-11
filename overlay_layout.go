package main

const (
	overlayCardW      = 240
	overlayCardGap    = 6
	overlayPanelMaxH  = 520
	overlayLeaveDwell = 2
)

type cssRect struct {
	X, Y, W, H float64
}

func (r cssRect) empty() bool { return r.W <= 0 || r.H <= 0 }

func (r cssRect) contains(x, y float64) bool {
	return !r.empty() && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

type overlayLayout struct {
	FrameW, FrameH int
	Circle         cssRect
	Card           cssRect
}

func layoutOverlay(size, cardW, cardH int) overlayLayout {
	frameW := max(size, overlayCardW)
	l := overlayLayout{
		FrameW: frameW,
		FrameH: size + overlayCardGap + overlayPanelMaxH,
		Circle: cssRect{X: float64(frameW-size) / 2, W: float64(size), H: float64(size)},
	}
	if cardW > 0 && cardH > 0 {
		w := float64(min(cardW, frameW))
		l.Card = cssRect{X: (float64(frameW) - w) / 2, Y: float64(size), W: w, H: float64(min(cardH, overlayCardGap+overlayPanelMaxH))}
	}
	return l
}

func (l overlayLayout) hovered(x, y float64) bool {
	return l.Circle.contains(x, y) || l.Card.contains(x, y)
}
