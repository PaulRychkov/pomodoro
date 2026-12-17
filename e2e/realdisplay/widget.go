//go:build windows

package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	widgetClass     = "PomodoroWidget"
	circleID        = "overlay-circle"
	cardID          = "overlay-card"
	pillID          = "rest-pill"
	controlCaption  = 18
	cardMinimumPart = 100
)

var widgetPrefixes = []string{"overlay-btn-", "rest-"}

var widgetElements = map[string]bool{
	circleID: true, cardID: true, "overlay-digits": true, "overlay-task": true, "overlay-open": true, "overlay-off": true,
	"overlay-now": true, "overlay-plan": true, "useful-pomodoro": true, "useful-today": true,
	"pomodoro-total": true, "pomodoro-item": true, "today-total": true, "today-item": true,
}

func onWidget(id string) bool {
	for _, p := range widgetPrefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return widgetElements[id]
}

type WidgetSpot struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Rect
}

type WidgetView struct {
	Mode     string       `json:"mode"`
	Open     bool         `json:"open"`
	Outside  bool         `json:"outside"`
	Paused   bool         `json:"paused"`
	Scale    float64      `json:"scale"`
	Window   WidgetSpot   `json:"window"`
	Elements []WidgetSpot `json:"elements"`
}

func (v WidgetView) spot(id string) (WidgetSpot, bool) {
	for _, e := range v.Elements {
		if e.ID == id {
			return e, true
		}
	}
	return WidgetSpot{}, false
}

func (v WidgetView) count(id string) int {
	n := 0
	for _, e := range v.Elements {
		if e.ID == id {
			n++
		}
	}
	return n
}

type Screen struct {
	Mode   string     `json:"mode"`
	Closed bool       `json:"closed"`
	Widget WidgetView `json:"widget"`
}

func (s Screen) shown() string {
	want := s.Mode
	if s.Mode == "main" {
		want = ""
	}
	if s.Widget.Mode != want {
		return fmt.Sprintf("%s with the widget %q", s.Mode, s.Widget.Mode)
	}
	return s.Mode
}

func (r *REST) Screen() (Screen, error) {
	var out Screen
	return out, r.do(http.MethodGet, "/api/v1/screen", nil, &out)
}

func (a *App) WidgetView() WidgetView {
	s, err := a.REST.Screen()
	if err != nil {
		a.t.Logf("screen: %v", err)
	}
	return s.Widget
}

func (a *App) Mode() string {
	s, err := a.REST.Screen()
	if err != nil {
		return "error: " + err.Error()
	}
	return s.shown()
}

func (a *App) Widget() (Window, bool) {
	for _, w := range a.windowsOf(widgetClass) {
		if w.Visible {
			return w, true
		}
	}
	return Window{}, false
}

func (a *App) MustWidget() Window {
	w, ok := a.Widget()
	if !ok {
		a.t.Fatalf("no overlay window on the screen")
	}
	return w
}

func (a *App) mainOnScreen() (Window, bool) {
	w, ok := a.Window()
	return w, ok && w.Visible && !w.Iconic
}

func (a *App) Spot(id string) Rect {
	s, ok := a.WidgetView().spot(id)
	if !ok {
		a.t.Fatalf("%s is not on the overlay", id)
	}
	return s.Rect
}

func (b *Bench) visiblePoint(r Rect) (int32, int32) {
	left, right := max(r.X, b.Screen.X), min(r.Right(), b.Screen.Right())
	top, bottom := max(r.Y, b.Screen.Y), min(r.Bottom(), b.Screen.Bottom())
	return (left + right) / 2, (top + bottom) / 2
}

func (a *App) hoverWidget() {
	t := a.t
	v := a.WidgetView()
	body, ok := v.spot(circleID)
	if !ok {
		body, ok = v.spot("rest-open")
	}
	if !ok {
		return
	}
	x, y := t.b.visiblePoint(body.Rect)
	if err := t.b.Agent.Move(x, y, 8, 200); err != nil {
		t.Fatalf("hover: %v", err)
	}
}

func (a *App) leaveWidget() {
	t := a.t
	b := t.b
	x, y := b.Screen.X+b.px(20), b.Screen.Bottom()-b.px(120)
	if w, ok := a.Widget(); ok && w.Rect().Contains(x, y) {
		x, y = b.Screen.CX(), b.Screen.CY()
	}
	if err := b.Agent.Move(x, y, 8, 250); err != nil {
		t.Fatalf("leave the overlay: %v", err)
	}
	t.Eventually(4*time.Second, "the card closes when the cursor is away", func() (bool, string) {
		v := a.WidgetView()
		return !v.Open, fmt.Sprintf("%+v", v.Window)
	})
}

func (a *App) openCard() {
	a.hoverWidget()
	a.t.Eventually(5*time.Second, "the card under the cursor", func() (bool, string) {
		v := a.WidgetView()
		_, ok := v.spot(cardID)
		return v.Open && ok, fmt.Sprintf("open %v, %d elements", v.Open, len(v.Elements))
	})
}

func (a *App) pointOnWidget(id string) (int32, int32) {
	t := a.t
	if _, ok := a.WidgetView().spot(id); !ok {
		a.openCard()
	}
	var found Rect
	t.Eventually(8*time.Second, id+" on the overlay", func() (bool, string) {
		s, ok := a.WidgetView().spot(id)
		found = s.Rect
		return ok, "not drawn"
	})
	return t.b.visiblePoint(found)
}

func (a *App) clickWidget(id string) {
	x, y := a.pointOnWidget(id)
	if err := a.t.b.Agent.Click(x, y, 1); err != nil {
		a.t.Fatalf("click %s at %d,%d: %v", id, x, y, err)
	}
}

func near(a, b Rect, by int32) bool {
	return abs32(a.X-b.X) <= by && abs32(a.Y-b.Y) <= by && abs32(a.W-b.W) <= by && abs32(a.H-b.H) <= by
}

func (a *App) widgetWhole() (WidgetView, bool, string) {
	v := a.WidgetView()
	w, ok := a.Widget()
	main, onScreen := a.mainOnScreen()
	whole := ok && w.Topmost && w.Layered && w.NoActivate && w.Rect() == v.Window.Rect && !onScreen
	return v, whole, fmt.Sprintf("overlay window %+v, drawn at %v, main window %+v", w, v.Window.Rect, main)
}

func (t *T) ExpectOverlayFrame(app *App, size int) {
	want := t.b.OverlayRect(size)
	t.Eventually(8*time.Second, "the circle in its own window, the main one away", func() (bool, string) {
		v, whole, detail := app.widgetWhole()
		circle, ok := v.spot(circleID)
		return ok && whole && near(circle.Rect, want, 2), fmt.Sprintf("circle %v, want %v; %s", circle.Rect, want, detail)
	})
}

func (t *T) StaysOverlay(app *App, d time.Duration, what string) bool {
	return t.Holds(d, "only the overlay "+what, func() (bool, string) {
		mode := app.Mode()
		w, ok := app.Widget()
		main, onScreen := app.mainOnScreen()
		return mode == "overlay" && ok && w.Topmost && !onScreen, fmt.Sprintf("mode %s overlay %+v main %+v", mode, w, main)
	})
}

func (t *T) NothingHangs(app *App, d time.Duration, what string) bool {
	t.Eventually(3*time.Second, "the circle goes away "+what, func() (bool, string) {
		w, shown := app.Widget()
		return !shown, fmt.Sprintf("%+v", w)
	})
	return t.Holds(d, "nothing on the screen "+what, func() (bool, string) {
		w, shown := app.Widget()
		main, onScreen := app.mainOnScreen()
		return !shown && !onScreen, fmt.Sprintf("overlay %+v main %+v", w, main)
	})
}

func (a *App) fromTaskbar() {
	t := a.t
	if err := t.b.Agent.Post(a.Pid, mainClass, wmSysCommand, scRestore, 0); err != nil {
		t.Fatalf("restore from the taskbar: %v", err)
	}
	a.WaitMode("main", 5*time.Second)
}

func (a *App) circleSits(what string, want Rect) {
	a.t.Eventually(5*time.Second, what, func() (bool, string) {
		v, whole, detail := a.widgetWhole()
		circle, ok := v.spot(circleID)
		return ok && whole && near(circle.Rect, want, 2), fmt.Sprintf("circle %v, want %v; %s", circle.Rect, want, detail)
	})
}

func (a *App) pillSits(what string, centre, top int32) {
	a.t.Eventually(6*time.Second, what, func() (bool, string) {
		v, whole, detail := a.widgetWhole()
		pill, ok := v.spot(pillID)
		return ok && whole && abs32(pill.CX()-centre) <= 2 && abs32(pill.Y-top) <= 1, fmt.Sprintf("pill %v, want centre %d top %d; %s", pill.Rect, centre, top, detail)
	})
}

func (a *App) controlSize(id string) float64 {
	v := a.WidgetView()
	s, ok := v.spot(id)
	if !ok || v.Scale == 0 {
		return 0
	}
	return math.Round(float64(s.H)/v.Scale) - controlCaption
}

func (a *App) cardPixels(name string) int {
	t := a.t
	v := a.WidgetView()
	circle, ok := v.spot(circleID)
	if !ok {
		t.Fatalf("no circle for the card")
	}
	r := circle.Rect
	area := Rect{X: r.CX() - t.b.px(cardMinimumPart), Y: r.Bottom() + t.b.px(16), W: 2 * t.b.px(cardMinimumPart), H: t.b.px(cardMinimumPart)}
	return countPixels(t.Grab(area, name), func(r, g, b uint8) bool { return r >= 200 && g >= 200 && b >= 200 })
}
