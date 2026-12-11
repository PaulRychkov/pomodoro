//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type path struct {
	moves []MoveStep
	at    int
}

func (p *path) jump(x, y int32) {
	p.moves = append(p.moves, MoveStep{X: x, Y: y, At: p.at})
}

func (p *path) wait(ms int) { p.at += ms }

func (p *path) glide(x0, y0, x1, y1 int32, ms int) {
	steps := max(1, ms/8)
	for i := 0; i <= steps; i++ {
		f := float64(i) / float64(steps)
		p.moves = append(p.moves, MoveStep{
			X:  x0 + int32(math.Round(float64(x1-x0)*f)),
			Y:  y0 + int32(math.Round(float64(y1-y0)*f)),
			At: p.at + ms*i/steps,
		})
	}
	p.at += ms
}

type JitterReport struct {
	Frames         int     `json:"frames"`
	FPS            float64 `json:"fps"`
	BaseBox        BlueBox `json:"base_box"`
	ShiftedFrames  int     `json:"shifted_frames"`
	MaxShiftPx     float64 `json:"max_shift_px"`
	MissingFrames  int     `json:"missing_frames"`
	RectChanges    int     `json:"rect_changes"`
	MoveChanges    int     `json:"move_changes"`
	Opens          int     `json:"opens"`
	Closes         int     `json:"closes"`
	ForegroundLost bool    `json:"foreground_lost"`
	Worst          string  `json:"worst"`
}

const (
	cardOpenPixels   = 6000
	cardClosedPixels = 800
)

func boxCenter(b BlueBox) (float64, float64) {
	return float64(b.X0+b.X1) / 2, float64(b.Y0)
}

func analyzeHover(obs Observation, appPid int) JitterReport {
	r := JitterReport{Frames: len(obs.Frames)}
	if n := len(obs.Frames); n > 1 {
		r.FPS = float64(n-1) / ((obs.Frames[n-1].T - obs.Frames[0].T) / 1000)
	}
	var baseBox *BlueBox
	for _, f := range obs.Frames {
		if f.T > 250 {
			break
		}
		if f.Blue != nil && f.Blue.N > 0 {
			b := *f.Blue
			baseBox = &b
		}
	}
	if baseBox == nil && len(obs.Frames) > 0 && obs.Frames[0].Blue != nil {
		b := *obs.Frames[0].Blue
		baseBox = &b
	}
	if baseBox != nil {
		r.BaseBox = *baseBox
		bx, by := boxCenter(*baseBox)
		bw := float64(baseBox.X1 - baseBox.X0)
		for _, f := range obs.Frames {
			if f.Blue == nil {
				continue
			}
			if f.Blue.N < baseBox.N/2 {
				r.MissingFrames++
				if r.Worst == "" {
					r.Worst = fmt.Sprintf("t=%.0fms circle missing (%d of %d blue px) file=%s", f.T, f.Blue.N, baseBox.N, f.File)
				}
				continue
			}
			x, y := boxCenter(*f.Blue)
			w := float64(f.Blue.X1 - f.Blue.X0)
			shift := math.Max(math.Abs(x-bx), math.Max(math.Abs(y-by), math.Abs(w-bw)/2))
			if shift > 2 {
				r.ShiftedFrames++
				if shift > r.MaxShiftPx {
					r.MaxShiftPx = shift
					r.Worst = fmt.Sprintf("t=%.0fms circle shifted %.0fpx box=%+v base=%+v file=%s", f.T, shift, *f.Blue, *baseBox, f.File)
				}
			}
		}
	}
	var prev *ObsRect
	for i := range obs.Rects {
		rc := obs.Rects[i]
		if int(rc.Pid) != appPid || !rc.Visible || rc.W < 50 {
			continue
		}
		if prev != nil {
			r.RectChanges++
			if rc.X != prev.X || rc.Y != prev.Y {
				r.MoveChanges++
			}
		}
		p := rc
		prev = &p
	}
	open := false
	for _, f := range obs.Frames {
		switch {
		case !open && f.Light >= cardOpenPixels:
			open = true
			r.Opens++
		case open && f.Light <= cardClosedPixels:
			open = false
			r.Closes++
		}
	}
	if len(obs.Foreground) > 1 {
		first := obs.Foreground[0].Pid
		for _, f := range obs.Foreground[1:] {
			if f.Pid != first && int(f.Pid) == appPid {
				r.ForegroundLost = true
			}
		}
	}
	return r
}

func (t *T) hoverRegion() (region, blue, light Rect) {
	b := t.b
	c := b.OverlayRect(180)
	visible := c.Bottom() - b.Screen.Y
	region = Rect{X: max(b.Screen.X, c.X-160), Y: b.Screen.Y, W: c.W + 320, H: min(b.Screen.H, visible+b.px(420))}
	blue = Rect{X: 0, Y: 0, W: region.W, H: max(1, visible-2)}
	light = Rect{X: 0, Y: visible + b.px(10), W: region.W, H: b.px(200)}
	return region, blue, light
}

func (t *T) observeHover(app *App, name string, p path, ms int) JitterReport {
	b := t.b
	region, blue, light := t.hoverRegion()
	dir := filepath.Join(t.dir, name)
	obs, err := b.Agent.Observe(ObserveReq{
		X: region.X, Y: region.Y, W: region.W, H: region.H, Ms: ms, Pids: strconv.Itoa(app.Pid),
		Moves: p.moves, Dir: dir, Save: 160, Blue: &blue, Light: &light,
	})
	if err != nil {
		t.Fatalf("observe %s: %v", name, err)
	}
	raw, _ := json.Marshal(obs)
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "observation.json"), raw, 0o644)
	rep := analyzeHover(obs, app.Pid)
	t.Metric(name, rep)
	t.Logf("%s: frames=%d fps=%.0f shifted=%d max=%.0fpx missing=%d rects=%d moves=%d opens=%d closes=%d %s",
		name, rep.Frames, rep.FPS, rep.ShiftedFrames, rep.MaxShiftPx, rep.MissingFrames, rep.RectChanges, rep.MoveChanges, rep.Opens, rep.Closes, rep.Worst)
	return rep
}

func (t *T) circleBox(app *App) BlueBox {
	region, blue, _ := t.hoverRegion()
	obs, err := t.b.Agent.Observe(ObserveReq{X: region.X, Y: region.Y, W: region.W, H: region.H, Ms: 120, Pids: strconv.Itoa(app.Pid), Blue: &blue})
	if err != nil || len(obs.Frames) == 0 || obs.Frames[len(obs.Frames)-1].Blue == nil {
		return BlueBox{}
	}
	box := *obs.Frames[len(obs.Frames)-1].Blue
	box.X0 += region.X
	box.X1 += region.X
	box.Y0 += region.Y
	box.Y1 += region.Y
	return box
}

func (t *T) expectCircleAtTop(app *App, size int) {
	want := t.b.OverlayRect(size)
	var box BlueBox
	t.Eventually(8*time.Second, "circle drawn at the top centre", func() (bool, string) {
		box = t.circleBox(app)
		cx := float64(box.X0+box.X1) / 2
		ok := box.N > 1000 && math.Abs(cx-float64(want.X)-float64(want.W)/2) <= 3 && box.Y0 == t.b.Screen.Y &&
			math.Abs(float64(box.Y1-want.Bottom())) <= 6 && math.Abs(float64(box.X1-box.X0)-float64(want.W)) <= 8
		return ok, fmt.Sprintf("blue box %+v, circle expected at %v", box, want)
	})
}

func (t *T) expectSteadyCircle(name string, rep JitterReport) {
	t.Check(rep.Frames > 30, "%s: too few frames captured (%d)", name, rep.Frames)
	t.Check(rep.BaseBox.N > 1000, "%s: circle not visible before hover (%d blue px)", name, rep.BaseBox.N)
	t.Check(rep.ShiftedFrames == 0, "%s: circle twitched in %d frames, up to %.0fpx: %s", name, rep.ShiftedFrames, rep.MaxShiftPx, rep.Worst)
	t.Check(rep.MissingFrames == 0, "%s: circle vanished in %d frames: %s", name, rep.MissingFrames, rep.Worst)
	t.Check(!rep.ForegroundLost, "%s: overlay took the foreground", name)
}

func (t *T) overlayWithFocus(opts AppOpts) (*App, *FakeWin) {
	app := t.Launch(opts)
	bg := t.Spawn("notepad", "Заметки — тест", Rect{X: 40, Y: 560, W: 520, H: 420})
	bg.Focus()
	if _, err := app.REST.StartFocus("Проверка наведения"); err != nil {
		t.Fatalf("start focus: %v", err)
	}
	app.WaitMode("overlay", 10*time.Second)
	t.expectCircleAtTop(app, 180)
	t.Sleep(1000 * time.Millisecond)
	return app, bg
}

func init() {
	register("hover.slow-in-dwell-out", "Slow hover onto the circle, waiting for the card, slow exit: the circle does not twitch", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w := t.b.OverlayRect(180)
		cx, cy := w.CX(), int32(max(20, int(w.Bottom())/2))
		var p path
		p.jump(cx-320, 620)
		p.wait(400)
		p.glide(cx-320, 620, cx, cy, 1200)
		p.wait(2600)
		p.glide(cx, cy, cx+320, 620, 1200)
		p.wait(1800)
		rep := t.observeHover(app, "slow", p, p.at+200)
		t.expectSteadyCircle("slow", rep)
		t.Check(rep.Opens >= 1, "slow: hover card never opened")
		t.Check(rep.Closes >= 1, "slow: hover card never closed")
	})
	register("hover.fast-pass", "Fast cursor pass across the circle: the card does not open, the circle does not twitch", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w := t.b.OverlayRect(180)
		cy := int32(max(20, int(w.Bottom())/2))
		var p path
		p.jump(w.X-300, cy)
		p.wait(400)
		p.glide(w.X-300, cy, w.Right()+300, cy, 160)
		p.wait(1500)
		rep := t.observeHover(app, "fast", p, p.at+200)
		t.expectSteadyCircle("fast", rep)
		t.Check(rep.Opens == 0, "fast: card opened %d times on a fast pass", rep.Opens)
	})
	register("hover.repeat", "Repeated entering and leaving the circle: one card per entry, no flicker", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w := t.b.OverlayRect(180)
		cx, cy := w.CX(), int32(max(20, int(w.Bottom())/2))
		var p path
		p.jump(cx, 700)
		p.wait(400)
		for i := 0; i < 3; i++ {
			p.glide(cx, 700, cx, cy, 300)
			p.wait(1300)
			p.glide(cx, cy, cx, 700, 300)
			p.wait(1300)
		}
		rep := t.observeHover(app, "repeat", p, p.at+300)
		t.expectSteadyCircle("repeat", rep)
		t.Check(rep.Opens == 3 && rep.Closes == 3, "repeat: expected 3 opens and 3 closes, got %d and %d", rep.Opens, rep.Closes)
	})
	register("hover.bottom-edge", "Cursor along the bottom edge of the circle: no card bounce or shifts", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w := t.b.OverlayRect(180)
		var p path
		y := w.Bottom() - 3
		p.jump(w.X-200, y)
		p.wait(400)
		p.glide(w.X-200, y, w.Right()+200, y, 3000)
		p.glide(w.Right()+200, y+6, w.X-200, y+6, 3000)
		p.wait(1500)
		rep := t.observeHover(app, "bottom-edge", p, p.at+200)
		t.expectSteadyCircle("bottom-edge", rep)
		t.Check(rep.Opens <= 1 && rep.Closes <= 1, "bottom-edge: card flickered: %d opens, %d closes", rep.Opens, rep.Closes)
	})
	register("hover.side-edge", "Cursor along the side edges of the circle: the circle stays put", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w := t.b.OverlayRect(180)
		var p path
		x := w.X + 2
		p.jump(x, w.Bottom()+250)
		p.wait(400)
		p.glide(x, w.Bottom()+250, x, 2, 2000)
		p.wait(800)
		p.glide(x, 2, w.X-2, 2, 200)
		p.glide(w.X-2, 2, w.X-2, w.Bottom()+250, 2000)
		p.wait(1500)
		rep := t.observeHover(app, "side-edge", p, p.at+200)
		t.expectSteadyCircle("side-edge", rep)
	})
	register("hover.into-card", "Hover and move the cursor into the open card: the card stays, the circle stays put", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w := t.b.OverlayRect(180)
		cx, cy := w.CX(), int32(max(20, int(w.Bottom())/2))
		var p path
		p.jump(cx+400, 650)
		p.wait(300)
		p.glide(cx+400, 650, cx, cy, 700)
		p.wait(1500)
		p.glide(cx, cy, cx, w.Bottom()+t.b.px(60), 500)
		p.wait(2000)
		p.glide(cx, w.Bottom()+t.b.px(60), cx+500, w.Bottom()+t.b.px(60), 600)
		p.wait(1500)
		rep := t.observeHover(app, "into-card", p, p.at+200)
		t.expectSteadyCircle("into-card", rep)
		t.Check(rep.Opens >= 1 && rep.Closes >= 1, "into-card: expected the card to open and close, got %d/%d", rep.Opens, rep.Closes)
	})
}
