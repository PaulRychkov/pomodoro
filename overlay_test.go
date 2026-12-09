package main

import "testing"

func TestOverlayFrameGrowsDownAroundTheCircle(t *testing.T) {
	cases := []struct {
		name         string
		size, pw, ph int
		wantW, wantH int
	}{
		{"closed", 96, 0, 0, 96, 96},
		{"half open", 96, 240, 0, 96, 96},
		{"panel wider than circle", 96, 240, 150, 240, 246},
		{"circle wider than panel", 300, 240, 150, 300, 450},
		{"limits", 96, 5000, 5000, overlayPanelMaxW, 96 + overlayPanelMaxH},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, h := overlayFrame(c.size, c.pw, c.ph)
			if w != c.wantW || h != c.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, c.wantW, c.wantH)
			}
		})
	}
}
