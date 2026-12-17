package widget

type Spot struct {
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
	X    int32  `json:"x"`
	Y    int32  `json:"y"`
	W    int32  `json:"w"`
	H    int32  `json:"h"`
}

type Snapshot struct {
	Mode     Mode    `json:"mode"`
	Open     bool    `json:"open"`
	Paused   bool    `json:"paused"`
	Outside  bool    `json:"outside"`
	Scale    float64 `json:"scale"`
	Window   Spot    `json:"window"`
	Elements []Spot  `json:"elements"`
}

type Spots struct {
	Circle *Point
	Pill   *Point
}

type Handlers struct {
	Act   func(id string)
	Moved func(mode Mode, at Point)
	Open  func(open bool)
	Home  func() Point
}

func describe(v View, state Interaction, scene Scene, anchor Point, scale float64) Snapshot {
	if scene.Image == nil {
		return Snapshot{Mode: ModeHidden, Elements: []Spot{}}
	}
	place := func(r Rect) Spot {
		x1, y1 := int32(r.X*scale), int32(r.Y*scale)
		return Spot{X: anchor.X + x1, Y: anchor.Y + y1, W: int32(r.Right()*scale) - x1, H: int32(r.Bottom()*scale) - y1}
	}
	size := scene.Image.Bounds()
	out := Snapshot{Mode: v.Mode, Open: state.Open, Scale: scale, Paused: v.Mode == ModeCircle && v.Circle.Paused, Outside: v.Mode == ModePill && v.Pill.Outside,
		Window: Spot{X: anchor.X + scene.Origin.X, Y: anchor.Y + scene.Origin.Y, W: int32(size.Dx()), H: int32(size.Dy())}}
	for _, e := range scene.Elements {
		s := place(e.Rect)
		s.ID, s.Text = e.ID, e.Text
		out.Elements = append(out.Elements, s)
	}
	return out
}
