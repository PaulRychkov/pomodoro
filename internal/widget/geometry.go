package widget

import "math"

type Rect struct {
	X, Y, W, H float64
}

func (r Rect) Right() float64   { return r.X + r.W }
func (r Rect) Bottom() float64  { return r.Y + r.H }
func (r Rect) CentreX() float64 { return r.X + r.W/2 }
func (r Rect) CentreY() float64 { return r.Y + r.H/2 }
func (r Rect) empty() bool      { return r.W <= 0 || r.H <= 0 }

func (r Rect) contains(x, y float64) bool {
	return !r.empty() && x >= r.X && x < r.Right() && y >= r.Y && y < r.Bottom()
}

func (r Rect) grown(by float64) Rect {
	return Rect{X: r.X - by, Y: r.Y - by, W: r.W + 2*by, H: r.H + 2*by}
}

func (r Rect) union(o Rect) Rect {
	if r.empty() {
		return o
	}
	if o.empty() {
		return r
	}
	x, y := math.Min(r.X, o.X), math.Min(r.Y, o.Y)
	return Rect{X: x, Y: y, W: math.Max(r.Right(), o.Right()) - x, H: math.Max(r.Bottom(), o.Bottom()) - y}
}

type Room struct {
	Left, Top, Right, Bottom float64
}

type Point struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

type Box struct {
	Left, Top, Right, Bottom int32
}

func (b Box) Width() int32  { return b.Right - b.Left }
func (b Box) Height() int32 { return b.Bottom - b.Top }

func (b Box) contains(p Point) bool {
	return p.X >= b.Left && p.X < b.Right && p.Y >= b.Top && p.Y < b.Bottom
}

func (b Box) keep(width, height int32, centre, top int32) (int32, int32) {
	half := width / 2
	centre = max(min(centre, b.Right-(width-half)), b.Left+half)
	top = max(min(top, b.Bottom-height), b.Top)
	return centre, top
}

func (b Box) room(anchor Point, scale float64) Room {
	return Room{
		Left: float64(b.Left-anchor.X) / scale, Top: float64(b.Top-anchor.Y) / scale,
		Right: float64(b.Right-anchor.X) / scale, Bottom: float64(b.Bottom-anchor.Y) / scale,
	}
}

func cardPlace(w, h, gap float64, owner Rect, room Room) Rect {
	r := Rect{X: owner.CentreX() - w/2, Y: owner.Bottom() + gap, W: w, H: h}
	if room.Right-room.Left >= w {
		r.X = math.Max(room.Left, math.Min(r.X, room.Right-w))
	}
	if r.Bottom() > room.Bottom && owner.Y-gap-h >= room.Top {
		r.Y = owner.Y - gap - h
	} else if r.Bottom() > room.Bottom {
		r.Y = math.Max(room.Top, room.Bottom-h)
	}
	return r
}
