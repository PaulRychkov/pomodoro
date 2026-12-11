package main

import "testing"

func TestOverlayFrameStaysTheSameWhenTheCardOpens(t *testing.T) {
	for _, size := range []int{60, 96, 180, 240, 300, 600} {
		closed := layoutOverlay(size, 0, 0)
		open := layoutOverlay(size, overlayCardW, 300)
		if closed.FrameW != open.FrameW || closed.FrameH != open.FrameH {
			t.Fatalf("size %d: frame %dx%d closed, %dx%d open", size, closed.FrameW, closed.FrameH, open.FrameW, open.FrameH)
		}
		if closed.Circle != open.Circle {
			t.Fatalf("size %d: circle moved from %+v to %+v", size, closed.Circle, open.Circle)
		}
		if closed.FrameW != max(size, overlayCardW) || closed.FrameH != size+overlayCardGap+overlayPanelMaxH {
			t.Fatalf("size %d: frame %dx%d", size, closed.FrameW, closed.FrameH)
		}
	}
}

func TestOverlayCircleAndCardAreCentred(t *testing.T) {
	cases := []struct {
		name         string
		size, cw, ch int
		circle, card cssRect
	}{
		{"closed", 180, 0, 0, cssRect{X: 30, W: 180, H: 180}, cssRect{}},
		{"half reported", 180, 240, 0, cssRect{X: 30, W: 180, H: 180}, cssRect{}},
		{"card wider than circle", 180, 240, 150, cssRect{X: 30, W: 180, H: 180}, cssRect{Y: 180, W: 240, H: 150}},
		{"circle wider than card", 300, 240, 150, cssRect{W: 300, H: 300}, cssRect{X: 30, Y: 300, W: 240, H: 150}},
		{"odd difference", 181, 240, 100, cssRect{X: 29.5, W: 181, H: 181}, cssRect{Y: 181, W: 240, H: 100}},
		{"limits", 96, 5000, 5000, cssRect{X: 72, W: 96, H: 96}, cssRect{Y: 96, W: 240, H: overlayCardGap + overlayPanelMaxH}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := layoutOverlay(c.size, c.cw, c.ch)
			if l.Circle != c.circle {
				t.Fatalf("circle %+v, want %+v", l.Circle, c.circle)
			}
			if l.Card != c.card {
				t.Fatalf("card %+v, want %+v", l.Card, c.card)
			}
		})
	}
}

func TestOverlayHoverZone(t *testing.T) {
	closed := layoutOverlay(180, 0, 0)
	open := layoutOverlay(180, 240, 200)
	cases := []struct {
		name   string
		l      overlayLayout
		x, y   float64
		inside bool
	}{
		{"circle centre", closed, 120, 90, true},
		{"circle corner", closed, 31, 1, true},
		{"side strip next to the circle", closed, 10, 90, false},
		{"below the circle while closed", closed, 120, 190, false},
		{"gap under the circle while open", open, 120, 183, true},
		{"card while open", open, 5, 300, true},
		{"side strip next to the circle while open", open, 10, 90, false},
		{"below the card", open, 120, 381, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.l.hovered(c.x, c.y); got != c.inside {
				t.Fatalf("hovered(%v,%v) = %v, want %v", c.x, c.y, got, c.inside)
			}
		})
	}
}
