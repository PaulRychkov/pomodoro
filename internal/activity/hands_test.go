package activity

import (
	"testing"
	"time"
)

const (
	testMouse    = uintptr(11)
	testKeyboard = uintptr(12)
)

func wheelMacro(h *Hands, at time.Time) time.Time {
	for i := range 11 {
		turn := int32(120)
		if i >= 5 {
			turn = -120
		}
		at = at.Add(85 * time.Millisecond)
		h.Observe(Stroke{At: at, Device: testMouse, Kind: StrokeWheel, Y: turn})
	}
	return at
}

func slide(h *Hands, at time.Time, steps int, dx, dy int32) time.Time {
	for range steps {
		at = at.Add(8 * time.Millisecond)
		h.Observe(Stroke{At: at, Device: testMouse, Kind: StrokeMove, X: dx, Y: dy})
	}
	return at
}

func press(h *Hands, at time.Time, key uint16) time.Time {
	h.Observe(Stroke{At: at, Device: testKeyboard, Kind: StrokeKey, Key: key})
	h.Observe(Stroke{At: at.Add(70 * time.Millisecond), Device: testKeyboard, Kind: StrokeKey, Key: key})
	return at.Add(70 * time.Millisecond)
}

func TestWheelTurnedByTheMouseItselfIsNobody(t *testing.T) {
	h := NewHands(t0)
	for i := 1; i <= 40; i++ {
		at := wheelMacro(h, t0.Add(time.Duration(i)*61350*time.Millisecond))
		if got := h.Last(at.Add(5 * time.Second)); !got.Equal(t0) {
			t.Fatalf("burst %d of the mouse counted as a person at %s", i, got.Sub(t0))
		}
	}
}

func TestWheelOfTheMouseAmongRealWork(t *testing.T) {
	h := NewHands(t0)
	typed := press(h, t0.Add(time.Minute), 'A')
	burst := wheelMacro(h, typed.Add(10*time.Second))
	if got := h.Last(burst.Add(5 * time.Second)); !got.Equal(typed) {
		t.Fatalf("last person at %s, typed at %s", got.Sub(t0), typed.Sub(t0))
	}
}

func TestRealInputIsAPerson(t *testing.T) {
	cases := map[string]func(h *Hands, at time.Time) time.Time{
		"one key":          func(h *Hands, at time.Time) time.Time { return press(h, at, 'A') },
		"mouse travel":     func(h *Hands, at time.Time) time.Time { return slide(h, at, 30, 4, 2) },
		"scrolling down":   func(h *Hands, at time.Time) time.Time { return scroll(h, at, 3, -120) },
		"one scroll notch": func(h *Hands, at time.Time) time.Time { return scroll(h, at, 1, -120) },
		"click": func(h *Hands, at time.Time) time.Time {
			h.Observe(Stroke{At: at, Device: testMouse, Kind: StrokeButton, Key: 1})
			h.Observe(Stroke{At: at.Add(90 * time.Millisecond), Device: testMouse, Kind: StrokeButton, Key: 2})
			return at.Add(90 * time.Millisecond)
		},
		"touch or pen": func(h *Hands, at time.Time) time.Time {
			for range 4 {
				at = at.Add(100 * time.Millisecond)
				h.Observe(Stroke{At: at, Device: unheard, Kind: StrokeOther})
			}
			return at
		},
	}
	for name, act := range cases {
		h := NewHands(t0)
		end := act(h, t0.Add(10*time.Minute))
		if got := h.Last(end.Add(2 * time.Second)); !got.Equal(end) {
			t.Errorf("%s: last person at %s, want %s", name, got.Sub(t0), end.Sub(t0))
		}
	}
}

const unheard = ^uintptr(0)

func scroll(h *Hands, at time.Time, notches int, turn int32) time.Time {
	for range notches {
		at = at.Add(60 * time.Millisecond)
		h.Observe(Stroke{At: at, Device: testMouse, Kind: StrokeWheel, Y: turn})
	}
	return at
}

func TestInputWithoutEffectIsNobody(t *testing.T) {
	cases := map[string]func(h *Hands, at time.Time) time.Time{
		"sensor noise":          func(h *Hands, at time.Time) time.Time { return slide(h, at, 3, 1, 0) },
		"jiggle there and back": func(h *Hands, at time.Time) time.Time { return slide(h, slide(h, at, 20, 5, 0), 20, -5, 0) },
		"f15 of a keep-awake":   func(h *Hands, at time.Time) time.Time { return press(h, at, 0x7E) },
		"shift alone":           func(h *Hands, at time.Time) time.Time { return press(h, at, keyShift) },
		"two unheard events": func(h *Hands, at time.Time) time.Time {
			h.Observe(Stroke{At: at, Device: unheard, Kind: StrokeOther})
			h.Observe(Stroke{At: at.Add(300 * time.Millisecond), Device: unheard, Kind: StrokeOther})
			return at.Add(300 * time.Millisecond)
		},
	}
	for name, act := range cases {
		h := NewHands(t0)
		end := act(h, t0.Add(10*time.Minute))
		if got := h.Last(end.Add(2 * time.Second)); !got.Equal(t0) {
			t.Errorf("%s: counted as a person at %s", name, got.Sub(t0))
		}
	}
}

func TestTheSameInputByTheClockIsAMachine(t *testing.T) {
	h := NewHands(t0)
	var last time.Time
	for i := range 10 {
		last = scroll(h, t0.Add(time.Duration(i+1)*45*time.Second), 2, -120)
		h.Last(last.Add(2 * time.Second))
	}
	if got := h.Last(last.Add(2 * time.Second)); last.Sub(got) < 5*45*time.Second {
		t.Fatalf("a scroll every 45 s still counts as a person: %s before the last one", last.Sub(got))
	}
}

func TestReadingWithTheWheelIsAPerson(t *testing.T) {
	h := NewHands(t0)
	at := t0
	for _, pause := range []int{25, 31, 22, 40, 27, 35, 24, 29} {
		at = scroll(h, at.Add(time.Duration(pause)*time.Second), 2, -120)
		if got := h.Last(at.Add(2 * time.Second)); !got.Equal(at) {
			t.Fatalf("a scroll at %s is not noticed, last person at %s", at.Sub(t0), got.Sub(t0))
		}
	}
}

func TestLongMovementCountsBeforeItEnds(t *testing.T) {
	h := NewHands(t0)
	at := slide(h, t0.Add(time.Minute), 600, 1, 1)
	if got := h.Last(at); at.Sub(got) > 100*time.Millisecond {
		t.Fatalf("last person %s before the end of the movement", at.Sub(got))
	}
}
