//go:build windows

package main

import (
	"fmt"
	"math"
	"time"
)

const (
	dragLagLimit   = 45.0
	dragPauseLimit = 70.0
)

func (a *App) dragPill(dx, dy int32, ms int) []DragPoint {
	t := a.t
	x, y := a.pointOnWidget("rest-name")
	trail, err := t.b.Agent.SlowDrag(x, y, x+dx, y+dy, ms)
	if err != nil {
		t.Fatalf("drag the pill: %v", err)
	}
	return trail
}

func (t *T) expectSmoothDrag(name string, trail []DragPoint) {
	if len(trail) < 20 {
		t.Errorf("%s: only %d points of the drag", name, len(trail))
		return
	}
	first, last := trail[0], trail[len(trail)-1]
	offX, offY := last.X-last.CX, last.Y-last.CY
	lag, pause, places := 0.0, 0.0, 1
	still := first.T
	for i, p := range trail[1:] {
		prev := trail[i]
		if p.X != prev.X || p.Y != prev.Y {
			places++
			pause = math.Max(pause, p.T-still)
			still = p.T
		}
		if p.CX == prev.CX && p.CY == prev.CY && p.CX == last.CX && p.CY == last.CY {
			continue
		}
		if abs32(p.CX-first.CX)+abs32(p.CY-first.CY) < 12 {
			still = p.T
			continue
		}
		lag = math.Max(lag, math.Hypot(float64(p.X-p.CX-offX), float64(p.Y-p.CY-offY)))
	}
	t.Metric(name, map[string]any{"points": len(trail), "places": places, "max_lag_px": lag, "max_pause_ms": pause})
	t.Logf("%s: %d points, %d window places, lag up to %.0fpx, pause up to %.0fms", name, len(trail), places, lag, pause)
	t.Check(places >= 25, "%s: the window moved only %d times", name, places)
	t.Check(lag <= dragLagLimit, "%s: the window fell %.0fpx behind the cursor", name, lag)
	t.Check(pause <= dragPauseLimit, "%s: the window froze for %.0fms", name, pause)
}

func init() {
	register("activity.pill-drag", "The pill follows the cursor smoothly, stays where it was put after ticks, opening the app and a restart, is kept on the screen, opens the app on a click and lets clicks through next to it", func(t *T) {
		settings := combine(withActivity(true, false, false), withPlaque(true))
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: settings})
		rest := Rect{X: 420, Y: 0, W: 1000, H: 820}
		steam := t.Page(gamePage, rest)
		steam.Focus()
		steam.WorkUntil(40*time.Second, func() bool { return app.Mode() == "rest" })
		app.WaitMode("rest", 5*time.Second)
		home := Point{X: t.b.Screen.CX(), Y: t.b.Screen.Y}
		app.pillSits("the pill at the top centre", home.X, home.Y)

		dx, dy := int32(330), int32(260)
		t.expectSmoothDrag("drag", app.dragPill(dx, dy, 800))
		app.pillSits("the pill where it was dropped", home.X+dx, home.Y+dy)
		t.Check(app.Mode() == "rest", "the drag opened the app: mode %s", app.Mode())
		t.Check(int(t.Foreground().Pid) == steam.Pid, "the drag took the focus: %+v", t.Foreground())
		digits := app.Text("rest-digits")
		steam.Focus()
		steam.WorkFor(15 * time.Second)
		t.Check(app.Text("rest-digits") != digits, "the pill stopped counting at %s", digits)
		app.pillSits("the pill after its ticks", home.X+dx, home.Y+dy)

		app.Click("rest-open")
		app.mainInFront("a click on the pill opens the app")
		app.mainStays(3*time.Second, "opened from the pill", nil)
		app.Click("btn-close")
		steam.Focus()
		app.WaitMode("rest", 10*time.Second)
		app.pillSits("the pill comes back where it was put", home.X+dx, home.Y+dy)
		t.KeepsForeground(steam.Pid, 2*time.Second, "the returned pill does not take the focus")

		app.Kill()
		app = t.Launch(AppOpts{Tasks: true, Closed: true, Keep: true, Settings: settings})
		steam.Focus()
		steam.WorkUntil(40*time.Second, func() bool { return app.Mode() == "rest" })
		app.WaitMode("rest", 5*time.Second)
		app.pillSits("the pill after a restart", home.X+dx, home.Y+dy)

		pill := app.Spot(pillID)
		app.dragPill(t.b.Screen.Right()-pill.X-pill.W/2-4, t.b.Screen.Bottom()-pill.Y-pill.H/2-4, 600)
		t.Eventually(5*time.Second, "the pill dropped at the corner stays whole", func() (bool, string) {
			p := app.Spot(pillID)
			return abs32(p.Right()-t.b.Screen.Right()) <= 2 && abs32(p.Bottom()-t.b.Screen.Bottom()) <= 2, fmt.Sprint(p)
		})
		pill = app.Spot(pillID)
		app.dragPill(home.X-pill.CX(), home.Y-pill.Y+t.b.px(80), 800)
		app.pillSits("the pill taken back from the corner", home.X, home.Y+t.b.px(80))

		typing := t.Page("Monkeytype — typing test", rest)
		typing.Focus()
		typing.WorkUntil(40*time.Second, func() bool { return app.WidgetView().Outside })
		t.Check(app.WidgetView().Outside, "the pill takes the work outside the plan for rest: %q", app.Text("rest-name"))
		app.pillSits("the same place for work outside the plan", home.X, home.Y+t.b.px(80))
		t.expectSmoothDrag("drag-unplanned", app.dragPill(-200, 150, 800))
		app.pillSits("the unplanned pill where it was dropped", home.X-200, home.Y+t.b.px(80)+150)
		t.Check(app.Mode() == "rest", "the second drag opened the app: mode %s", app.Mode())

		pill = app.Spot(pillID)
		back := t.Page("Фон", Rect{X: 30, Y: 860, W: 320, H: 160})
		t.clickThrough("the strip next to the pill", back, typing, pill.X-t.b.px(5), pill.CY())
		app.Click("rest-open")
		app.mainInFront("a click on the unplanned pill opens the app")
	})

	register("activity.pill-drag-taken-away", "The pill is switched off while it is being dragged: it goes away at once and the main window later opens at its own place", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: combine(withActivity(true, false, false), withPlaque(true))})
		main := app.MustWindow()
		app.CloseMain()
		steam := t.Page(gamePage, workArea)
		steam.Focus()
		steam.WorkUntil(40*time.Second, func() bool { return app.Mode() == "rest" })
		app.WaitMode("rest", 5*time.Second)
		switched := make(chan error, 1)
		go func() {
			time.Sleep(700 * time.Millisecond)
			_, err := app.REST.Patch(func(s Settings) { sub(s, "activity")["plaque"] = false })
			switched <- err
		}()
		app.dragPill(400, 300, 5000)
		if err := <-switched; err != nil {
			t.Fatalf("switch the pill off: %v", err)
		}
		app.waitHidden(3 * time.Second)
		app.LaunchAgain()
		app.mainInFront("the app opens after that")
		w := app.MustWindow()
		t.Check(abs32(w.X-main.X) <= 1 && abs32(w.Y-main.Y) <= 1 && w.W == main.W && w.H == main.H, "main window %+v, was %+v", w, main)
	})
}
