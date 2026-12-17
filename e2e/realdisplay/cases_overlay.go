//go:build windows

package main

import (
	"fmt"
	"math"
	"time"
)

func (t *T) clickThrough(name string, bg, under *UserWindow, x, y int32) {
	bg.Focus()
	t.Eventually(4*time.Second, "background window in front before "+name, func() (bool, string) {
		return int(t.Foreground().Pid) == bg.Pid, ""
	})
	if err := t.b.Agent.Click(x, y, 1); err != nil {
		t.Fatalf("click %s: %v", name, err)
	}
	t.Eventually(3*time.Second, name+" click reaches the window under the overlay", func() (bool, string) {
		fg := t.Foreground()
		return int(fg.Pid) == under.Pid, fmt.Sprintf("foreground pid %d %q", fg.Pid, fg.Title)
	})
}

func (t *T) circleAround(app *App, cx int32, size int) BlueBox {
	half := t.b.px(float64(size))
	r := Rect{X: max(t.b.Screen.X, cx-half), Y: t.b.Screen.Y, W: 2 * half, H: min(t.b.Screen.H, 2*half+t.b.px(40))}
	return t.BlueIn(r, app.Pid)
}

func (t *T) circleAt(app *App, cx, top int32, size int) BlueBox {
	side := t.b.px(float64(size))
	return t.BlueIn(Rect{X: cx - side, Y: top, W: 2 * side, H: side}, app.Pid)
}

func (t *T) expectCircleVisible(app *App, what string) {
	t.Eventually(5*time.Second, what, func() (bool, string) {
		box := t.circleBox(app)
		return box.N > 1000, fmt.Sprintf("blue box %+v", box)
	})
}

const (
	wmSysCommand     = 0x0112
	scRestore        = 0xF120
	paintedTolerance = 12
)

func (a *App) leaveAway() {
	b := a.t.b
	if err := b.Agent.Move(b.Screen.CX(), b.Screen.CY(), 8, 250); err != nil {
		a.t.Fatalf("leave the overlay: %v", err)
	}
	a.t.Sleep(700 * time.Millisecond)
}

type Painted struct {
	Quarters [4]int
}

func (p Painted) same(o Painted) bool {
	for i := range p.Quarters {
		if abs32(int32(p.Quarters[i]-o.Quarters[i])) > paintedTolerance {
			return false
		}
	}
	return true
}

func (a *App) MainPicture(name string) Painted {
	t := a.t
	t.Sleep(700 * time.Millisecond)
	w := a.MustWindow()
	var out Painted
	for i := range out.Quarters {
		part := Rect{X: w.X + int32(i%2)*w.W/2, Y: w.Y + int32(i/2)*w.H/2, W: w.W / 2, H: w.H / 2}
		img := t.Grab(part, fmt.Sprintf("%s-%d", name, i))
		if img == nil {
			continue
		}
		r, g, b := meanRGB(img)
		out.Quarters[i] = int(r+g+b) / 3
	}
	return out
}

func init() {
	register("overlay.appears-without-focus", "The overlay appears on an external focus start and does not take focus from the user's window", func(t *T) {
		app := t.Launch(AppOpts{})
		bg := t.Page("Заметки — работа", Rect{X: 40, Y: 560, W: 520, H: 420})
		bg.Focus()
		t.StartedFocus(app, "Снаружи")
		t.ExpectOverlayFrame(app, 180)
		t.expectCircleAtTop(app, 180)
		t.KeepsForeground(bg.Pid, 4*time.Second, "user window keeps the focus")
		bg.Type(6)
		t.Check(int(t.Foreground().Pid) == bg.Pid, "typing did not stay in the user window")
	})

	register("overlay.click-through", "Clicks on the transparent strips and the hidden card area pass through to the window below", func(t *T) {
		app := t.Launch(AppOpts{})
		c := t.b.OverlayRect(180)
		under := t.Page("Под оверлеем", Rect{X: c.CX() - t.b.px(270), Y: 0, W: t.b.px(540), H: 860})
		bg := t.Page("Фон", Rect{X: 30, Y: 760, W: 320, H: 260})
		bg.Focus()
		t.StartedFocus(app, "Сквозные клики")
		t.ExpectOverlayFrame(app, 180)
		t.expectCircleAtTop(app, 180)
		_, midY := t.b.circleCentre(180)
		t.clickThrough("left strip", bg, under, c.X-t.b.px(12), midY)
		t.clickThrough("right strip", bg, under, c.Right()+t.b.px(12), midY)
		t.clickThrough("the corner of the circle's square", bg, under, c.X+t.b.px(6), c.Bottom()-t.b.px(6))
		t.clickThrough("closed card zone", bg, under, c.CX(), c.Bottom()+t.b.px(140))
		t.Check(app.State().Phase == "focus" && app.Mode() == "overlay", "clicks changed the timer")
	})

	register("overlay.hover-buttons", "The buttons live in the card that opens under the cursor; pause and resume from it, a double click on a button does not open the app, the card closes when the cursor leaves", func(t *T) {
		app, bg := t.overlayWithFocus(AppOpts{})
		app.leaveWidget()
		t.Check(!app.Has("overlay-btn-pause"), "the buttons are drawn without the cursor")
		closed := app.cardPixels("card-closed")
		app.openCard()
		for _, id := range []string{"overlay-btn-pause", "overlay-btn-complete", "overlay-btn-stop", "overlay-open", "overlay-off"} {
			t.Check(app.Has(id), "%s is not in the card", id)
		}
		open := app.cardPixels("card-open")
		t.Check(closed < cardClosedPixels && open > cardOpenPixels, "card not drawn: %d light pixels closed, %d open", closed, open)
		running := app.Spot("overlay-digits")
		app.Click("overlay-btn-pause")
		app.WaitState(5*time.Second, "paused from the circle", func(s State) bool { return s.Paused })
		t.Eventually(3*time.Second, "the pause mark pushes the digits aside", func() (bool, string) {
			v := app.WidgetView()
			d, _ := v.spot("overlay-digits")
			return v.Paused && d.X >= running.X+t.b.px(5), fmt.Sprintf("paused %v digits %v, running %v", v.Paused, d.Rect, running)
		})
		app.Click("overlay-btn-pause")
		app.WaitState(5*time.Second, "resumed from the circle", func(s State) bool { return !s.Paused })
		x, y := app.pointOnWidget("overlay-btn-pause")
		if err := t.b.Agent.Click(x, y, 2); err != nil {
			t.Fatalf("double click on pause: %v", err)
		}
		t.Holds(1500*time.Millisecond, "overlay after a double click on a circle button", func() (bool, string) {
			m := app.Mode()
			return m == "overlay", m
		})
		app.leaveWidget()
		again := app.cardPixels("card-closed-again")
		t.Check(again < cardClosedPixels, "the card is still drawn: %d light pixels", again)
		t.Check(int(t.Foreground().Pid) == bg.Pid, "the card took the focus: %+v", t.Foreground())
	})

	register("overlay.complete-skip-stop", "From the circle: Complete with a fraction, New pomodoro during a break, Stop takes the circle away, the next pomodoro brings it back", func(t *T) {
		app := t.Launch(AppOpts{Settings: shortDay(60)})
		bg := t.Page("Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		first := t.StartedFocus(app, "Кнопки круга")
		t.expectCircleAtTop(app, 180)
		t.WaitElapsed(app, 10)
		app.Click("overlay-btn-complete")
		brk := app.WaitState(6*time.Second, "break after finish", func(s State) bool { return s.Break() })
		s, _ := app.SessionByID(first.Session())
		t.Check(s.OutcomeValue() == "completed" && s.CreditTwelfths != nil && *s.CreditTwelfths == 3, "finished session %+v", s)
		t.Check(app.Mode() == "overlay", "break left the overlay")
		app.Click("overlay-btn-skip-break")
		next := app.WaitState(6*time.Second, "new focus", func(s State) bool { return s.Phase == "focus" })
		t.Check(next.Session() != first.Session() && next.Title() == "Кнопки круга", "new pomodoro %s %q", next.Session(), next.Title())
		b, _ := app.SessionByID(brk.Session())
		t.Check(b.EndedAt != nil, "break not closed")
		app.Click("overlay-btn-stop")
		app.WaitState(6*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		t.NothingHangs(app, 2*time.Second, "after Stop on the circle")
		again := t.StartedFocus(app, "После остановки")
		t.Check(again.Session() != next.Session(), "the new pomodoro reused the stopped session")
		t.expectCircleAtTop(app, 180)
		t.StaysOverlay(app, 2*time.Second, "with the new pomodoro")
	})

	register("overlay.drag", "Dragging the circle: it follows the cursor smoothly, the card opens at the new place, the circle comes back there after the main window and after a restart", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		app.leaveWidget()
		from := app.Spot(circleID)
		x, y := t.b.visiblePoint(from)
		dx, dy := int32(450), int32(300)
		trail, err := t.b.Agent.SlowDrag(x, y, x+dx, y+dy, 800)
		if err != nil {
			t.Fatalf("drag: %v", err)
		}
		t.expectSmoothDrag("drag", trail)
		want := Rect{X: from.X + dx, Y: from.Y + dy, W: from.W, H: from.H}
		app.circleSits("the circle where it was dropped", want)
		app.leaveWidget()
		box := t.circleAt(app, want.CX(), want.Y, 180)
		t.Check(box.N > 3000 && math.Abs(float64(box.X0+box.X1)/2-float64(want.CX())) <= 3 && abs32(box.Y0-want.Y) <= 3, "circle drawn at %+v, want %v", box, want)
		closed := app.cardPixels("card-closed")
		app.openCard()
		open := app.cardPixels("card-open")
		t.Check(closed < cardClosedPixels && open > cardOpenPixels, "card at the new place: %d light pixels closed, %d open", closed, open)
		opened := t.circleAt(app, want.CX(), want.Y, 180)
		t.Check(abs32(opened.X0-box.X0) <= 1 && abs32(opened.Y0-box.Y0) <= 1, "circle moved when the card opened: %+v -> %+v", box, opened)
		app.leaveWidget()
		app.ToMain()
		app.Click("btn-overlay")
		app.WaitMode("overlay", 6*time.Second)
		app.circleSits("the circle comes back where it was dragged", want)
		app.Kill()
		app = t.Launch(AppOpts{Keep: true})
		if _, err := app.REST.StartFocus("После перезапуска"); err != nil {
			t.Fatalf("start focus after restart: %v", err)
		}
		app.WaitMode("overlay", 10*time.Second)
		app.circleSits("the circle after a restart where it was dragged", want)
	})

	register("overlay.card-at-edges", "The card of a circle dragged to the bottom and to the sides stays whole on the screen and its buttons work", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		for _, corner := range []struct {
			name string
			x, y int32
		}{
			{"bottom right", t.b.Screen.Right() - t.b.px(60), t.b.Screen.Bottom() - t.b.px(70)},
			{"bottom left", t.b.Screen.X + t.b.px(60), t.b.Screen.Bottom() - t.b.px(70)},
			{"top left", t.b.Screen.X + t.b.px(60), t.b.Screen.Y + t.b.px(100)},
		} {
			app.leaveWidget()
			x, y := t.b.visiblePoint(app.Spot(circleID))
			if err := t.b.Agent.Drag(x, y, corner.x, corner.y, 120); err != nil {
				t.Fatalf("drag to the %s: %v", corner.name, err)
			}
			app.leaveAway()
			app.openCard()
			card := app.Spot(cardID)
			s := t.b.Screen
			t.Check(card.X >= s.X && card.Y >= s.Y && card.Right() <= s.Right() && card.Bottom() <= s.Bottom(), "%s: card %v is cut by the screen %v", corner.name, card, s)
			paused := app.State().Paused
			app.Click("overlay-btn-pause")
			app.WaitState(5*time.Second, corner.name+": the pause button works", func(s State) bool { return s.Paused != paused })
		}
	})

	register("overlay.main-window-whole", "Going from the circle to the app and back many times: every time the main window is whole, painted, at its place, and the circle is whole", func(t *T) {
		app := t.Launch(AppOpts{})
		home := app.MustWindow().Rect()
		blank := app.MainPicture("main-first")
		app.Click("btn-focus")
		for i := range 8 {
			app.WaitMode("overlay", 8*time.Second)
			t.ExpectOverlayFrame(app, 180)
			t.expectCircleVisible(app, fmt.Sprintf("circle #%d", i+1))
			if i%2 == 0 {
				app.ToMain()
			} else {
				app.Click("overlay-open")
				app.mainInFront(fmt.Sprintf("the app #%d", i+1))
			}
			w := app.MustWindow()
			t.Check(w.Rect() == home, "#%d: main window %v, was %v", i+1, w.Rect(), home)
			painted := app.MainPicture(fmt.Sprintf("main-%d", i+1))
			t.Check(painted.same(blank), "#%d: the main window is torn: %+v, whole %+v", i+1, painted, blank)
			app.Click("btn-overlay")
		}
	})

	register("overlay.taskbar-returns", "The app minimised behind the circle comes back from the taskbar and the circle goes away", func(t *T) {
		app := t.Launch(AppOpts{})
		home := app.MustWindow().Rect()
		app.Click("btn-focus")
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 180)
		w := app.MustWindow()
		t.Check(w.Visible && w.Iconic, "no window for the taskbar behind the circle: %+v", w)
		app.fromTaskbar()
		t.Eventually(5*time.Second, "main window at its place", func() (bool, string) {
			w := app.MustWindow()
			return w.Visible && !w.Iconic && w.Rect() == home, fmt.Sprintf("%+v, want %v", w, home)
		})
	})

	register("overlay.settings-live", "Circle size, digits and opacity change live without moving the centre", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		c := t.b.OverlayRect(180)
		patch := Rect{X: c.CX() - t.b.px(45) - 8, Y: c.Bottom() - t.b.px(40) - 8, W: 16, H: 16}
		_, _, b0 := meanRGB(t.Grab(patch, "opaque"))
		t.Check(app.Has("overlay-digits"), "digits hidden by default")
		if _, err := app.REST.Patch(func(s Settings) {
			o := sub(s, "overlay")
			o["size"] = 240
			o["show_time"] = false
			o["circle_opacity"] = 0.35
		}); err != nil {
			t.Fatalf("settings: %v", err)
		}
		want := t.b.px(240)
		t.Eventually(6*time.Second, "bigger circle in place", func() (bool, string) {
			box := t.circleAround(app, c.CX(), 240)
			cx := float64(box.X0+box.X1) / 2
			ok := box.N > 1000 && math.Abs(cx-float64(c.CX())) <= 3 && box.Y0 == t.b.Screen.Y && abs32(box.X1-box.X0+1-want) <= 8 &&
				abs32(box.Y1+1-(c.Y+want)) <= 6
			return ok, fmt.Sprintf("box %+v, want width %d bottom %d", box, want, c.Y+want)
		})
		t.Eventually(4*time.Second, "digits hidden", func() (bool, string) { return !app.Has("overlay-digits"), "" })
		_, _, b1 := meanRGB(t.Grab(patch, "translucent"))
		t.Check(math.Abs(b0-b1) >= 25, "circle opacity did not change the picture: blue %.0f -> %.0f", b0, b1)
		app.circleSits("the circle grown around the same centre and top", Rect{X: c.CX() - want/2, Y: c.Y, W: want, H: want})
	})

	register("overlay.leaves-on-stop", "Stopping the timer externally takes the circle away: nothing hangs, no main window pops up, the user keeps the focus", func(t *T) {
		app, bg := t.overlayWithFocus(AppOpts{})
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		app.WaitState(6*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		t.NothingHangs(app, 3*time.Second, "after an external stop")
		t.KeepsForeground(bg.Pid, 3*time.Second, "user window keeps the focus")
	})

	register("overlay.above-remote-fullscreen", "The circle stays above a full-screen remote desktop, also after a click into it", func(t *T) {
		app := t.Launch(AppOpts{})
		rdp := t.Page(remotePage, t.b.Screen, FullScreen)
		rdp.Focus()
		t.StartedFocus(app, "Удалённая работа")
		t.expectCircleAtTop(app, 180)
		rdp.Focus()
		rdp.Type(4)
		t.Sleep(1500 * time.Millisecond)
		t.expectCircleVisible(app, "circle above the remote desktop after a click into it")
		t.Holds(3*time.Second, "circle above the remote desktop", func() (bool, string) {
			box := t.circleBox(app)
			return box.N > 1000, fmt.Sprintf("%+v", box)
		})
	})

	register("overlay.above-topmost-fullscreen", "The circle stays above a full-screen topmost window (pinned remote desktop)", func(t *T) {
		app := t.Launch(AppOpts{})
		bg := t.Page("Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		t.StartedFocus(app, "Удалённая работа")
		t.expectCircleAtTop(app, 180)
		rdp := t.Page(remotePage, t.b.Screen, FullScreen, Topmost)
		rdp.Focus()
		t.Sleep(1500 * time.Millisecond)
		t.expectCircleVisible(app, "circle above a topmost remote desktop opened after the overlay")
		bg.Close()
		rdp.Focus()
		rdp.Type(4)
		t.Sleep(2500 * time.Millisecond)
		t.expectCircleVisible(app, "circle back above the topmost remote desktop after a click into it")
	})
}
