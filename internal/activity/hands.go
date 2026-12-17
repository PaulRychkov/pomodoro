package activity

import (
	"math"
	"sync"
	"time"
)

type StrokeKind int

const (
	StrokeMove StrokeKind = iota
	StrokeButton
	StrokeWheel
	StrokeKey
	StrokeOther
)

type Stroke struct {
	At     time.Time
	Device uintptr
	Kind   StrokeKind
	X, Y   int32
	Key    uint16
}

const (
	gestureGap        = 1500 * time.Millisecond
	gestureLong       = 3 * time.Second
	gestureMemory     = 4
	gestureKinds      = 256
	regularWithin     = time.Second
	moveStrokes       = 5
	movePath          = 60
	moveReturned      = 4
	otherStrokes      = 3
	wheelReturnedPart = 5
	wheelNotch        = 120
)

type gesture struct {
	from, to time.Time
	moves    int
	path     float64
	netX     int32
	netY     int32
	buttons  int
	up, down int32
	keys     int
	typed    int
	print    uint32
	others   int
}

func (g *gesture) add(s Stroke) {
	g.to = s.At
	switch s.Kind {
	case StrokeMove:
		g.moves++
		g.path += math.Hypot(float64(s.X), float64(s.Y))
		g.netX += s.X
		g.netY += s.Y
	case StrokeButton:
		g.buttons++
		g.print = g.print*31 + uint32(s.Key) + 1
	case StrokeWheel:
		turn := s.X + s.Y
		if turn > 0 {
			g.up += turn
		} else {
			g.down -= turn
		}
	case StrokeKey:
		g.keys++
		g.print = g.print*31 + uint32(s.Key) + 7
		if !silentKey(s.Key) {
			g.typed++
		}
	default:
		g.others++
	}
}

func (g *gesture) purposeful() bool {
	if g.buttons > 0 || g.typed > 0 || g.others >= otherStrokes {
		return true
	}
	if total := g.up + g.down; total > 0 {
		left := g.up - g.down
		if max(left, -left)*wheelReturnedPart > total {
			return true
		}
	}
	return g.moves >= moveStrokes && g.path >= movePath && math.Hypot(float64(g.netX), float64(g.netY)) > moveReturned
}

type gestureKey struct {
	device     uintptr
	buttons    int
	keys       int
	print      uint32
	up, down   int32
	moves      int
	netX, netY int32
	others     int
}

func (g *gesture) key(device uintptr) gestureKey {
	return gestureKey{device: device, buttons: g.buttons, keys: g.keys, print: g.print, up: g.up / wheelNotch, down: g.down / wheelNotch,
		moves: g.moves, netX: g.netX, netY: g.netY, others: g.others}
}

type Hands struct {
	mu      sync.Mutex
	open    map[uintptr]*gesture
	seen    map[gestureKey][]time.Time
	last    time.Time
	touched time.Time
}

func NewHands(last time.Time) *Hands {
	return &Hands{open: map[uintptr]*gesture{}, seen: map[gestureKey][]time.Time{}, last: last}
}

func (h *Hands) Observe(s Stroke) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.touched = s.At
	g := h.open[s.Device]
	if g != nil && s.At.Sub(g.to) > gestureGap {
		h.finish(s.Device, g)
		g = nil
	}
	if g == nil {
		g = &gesture{from: s.At}
		h.open[s.Device] = g
	}
	g.add(s)
	if g.to.Sub(g.from) >= gestureLong && g.purposeful() {
		h.work(g.to)
	}
}

func (h *Hands) Last(now time.Time) time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	for device, g := range h.open {
		if now.Sub(g.to) > gestureGap {
			h.finish(device, g)
		}
	}
	return h.last
}

func (h *Hands) Touched() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.touched
}

func (h *Hands) finish(device uintptr, g *gesture) {
	delete(h.open, device)
	if g.purposeful() && !h.mechanical(device, g) {
		h.work(g.to)
	}
}

func (h *Hands) work(at time.Time) {
	if at.After(h.last) {
		h.last = at
	}
}

func (h *Hands) mechanical(device uintptr, g *gesture) bool {
	key := g.key(device)
	times := append(h.seen[key], g.from)
	if len(times) > gestureMemory {
		times = times[len(times)-gestureMemory:]
	}
	if len(h.seen) >= gestureKinds && len(times) == 1 {
		h.forgetOldest()
	}
	h.seen[key] = times
	return regular(times, gestureMemory, regularWithin) > 0
}

func (h *Hands) forgetOldest() {
	var oldest gestureKey
	var at time.Time
	for k, times := range h.seen {
		if last := times[len(times)-1]; at.IsZero() || last.Before(at) {
			oldest, at = k, last
		}
	}
	delete(h.seen, oldest)
}

const (
	keyShift      = 0x10
	keyMenu       = 0x12
	keyCapsLock   = 0x14
	keyF13        = 0x7C
	keyF24        = 0x87
	keyNumLock    = 0x90
	keyScrollLock = 0x91
	keyLeftShift  = 0xA0
	keyRightMenu  = 0xA5
	keyUnassigned = 0xE8
	keyFake       = 0xFF
)

func silentKey(key uint16) bool {
	switch {
	case key == 0, key >= keyShift && key <= keyMenu, key == keyCapsLock, key >= keyF13 && key <= keyF24,
		key == keyNumLock, key == keyScrollLock, key >= keyLeftShift && key <= keyRightMenu, key == keyUnassigned, key >= keyFake:
		return true
	}
	return false
}
