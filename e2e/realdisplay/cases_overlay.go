//go:build windows

package main

import (
	"fmt"
	"math"
	"time"
)

func (t *T) clickThrough(name string, bg, under *FakeWin, x, y int32) {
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

func init() {
	register("overlay.appears-without-focus", "The overlay appears on an external focus start and does not take focus from the user's window", func(t *T) {
		app := t.Launch(AppOpts{})
		bg := t.Spawn("notepad", "Заметки — работа", Rect{X: 40, Y: 560, W: 520, H: 420})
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
		f := t.b.overlayFrame(180)
		under := t.Spawn("notepad", "Под оверлеем", Rect{X: f.X - 150, Y: 0, W: f.W + 300, H: 860}, "-popup")
		bg := t.Spawn("notepad", "Фон", Rect{X: 30, Y: 760, W: 320, H: 260})
		bg.Focus()
		t.StartedFocus(app, "Сквозные клики")
		t.ExpectOverlayFrame(app, 180)
		t.expectCircleAtTop(app, 180)
		c := t.b.OverlayRect(180)
		_, midY := t.b.circleCentre(180)
		t.clickThrough("left strip", bg, under, c.X-t.b.px(12), midY)
		t.clickThrough("right strip", bg, under, c.Right()+t.b.px(12), midY)
		t.clickThrough("hidden card zone", bg, under, c.CX(), c.Bottom()+t.b.px(140))
		t.Check(app.State().Phase == "focus" && app.Mode() == "overlay", "clicks changed the timer")
	})

	register("overlay.hover-buttons", "Circle buttons show only on hover; pause and resume from the circle", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		c := t.b.OverlayRect(180)
		band := Rect{X: c.X, Y: c.Bottom() - t.b.px(36), W: c.W, H: t.b.px(36)}
		before := countPixels(t.Grab(band, "buttons-hidden"), dark)
		x, y := t.b.circleCentre(180)
		if err := t.b.Agent.Move(x, y, 8, 300); err != nil {
			t.Fatalf("hover: %v", err)
		}
		t.Eventually(4*time.Second, "buttons shown on hover", func() (bool, string) {
			var op string
			_ = app.CDP.Eval(`getComputedStyle(document.querySelector('[data-testid="overlay-btn-pause"]').parentElement.parentElement).opacity`, &op)
			return op == "1", "opacity " + op
		})
		t.Sleep(300 * time.Millisecond)
		after := countPixels(t.Grab(band, "buttons-shown"), dark)
		t.Check(after > before+150, "buttons not drawn: %d dark pixels before hover, %d after", before, after)
		app.Click("overlay-btn-pause")
		app.WaitState(5*time.Second, "paused from the circle", func(s State) bool { return s.Paused })
		t.Eventually(3*time.Second, "pause mark in the digits", func() (bool, string) {
			d := app.Text("overlay-digits")
			return len(d) > 0 && []rune(d)[0] == '⏸', d
		})
		app.Click("overlay-btn-pause")
		app.WaitState(5*time.Second, "resumed from the circle", func(s State) bool { return !s.Paused })
		bx, by, ok := app.ScreenPoint(tid("overlay-btn-pause"))
		if !ok {
			t.Fatalf("pause button not found")
		}
		if err := t.b.Agent.Click(bx, by, 2); err != nil {
			t.Fatalf("double click on pause: %v", err)
		}
		t.Holds(1500*time.Millisecond, "overlay after a double click on a circle button", func() (bool, string) {
			m := app.Mode()
			return m == "overlay", m
		})
		if err := t.b.Agent.Move(x+t.b.px(400), y+t.b.px(400), 8, 300); err != nil {
			t.Fatalf("leave: %v", err)
		}
		t.Eventually(4*time.Second, "buttons hidden again", func() (bool, string) {
			var op string
			_ = app.CDP.Eval(`getComputedStyle(document.querySelector('[data-testid="overlay-btn-pause"]').parentElement.parentElement).opacity`, &op)
			return op == "0", "opacity " + op
		})
	})

	register("overlay.complete-skip-stop", "From the circle: Complete with a fraction, New pomodoro during a break, Stop keeps the idle circle, Start from the idle circle", func(t *T) {
		app := t.Launch(AppOpts{Settings: shortDay(60)})
		bg := t.Spawn("notepad", "Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		first := t.StartedFocus(app, "Кнопки круга")
		t.expectCircleAtTop(app, 180)
		t.WaitElapsed(app, 10)
		x, y := t.b.circleCentre(180)
		_ = t.b.Agent.Move(x, y, 6, 200)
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
		t.StaysOverlay(app, 2*time.Second, "after Stop on the circle")
		t.expectCircleAtTop(app, 180)
		_ = t.b.Agent.Move(x, y, 6, 200)
		app.Click("overlay-btn-start")
		again := app.WaitState(6*time.Second, "focus from the idle circle", func(s State) bool { return s.Phase == "focus" })
		t.Check(again.Session() != next.Session(), "start from the idle circle reused the stopped session")
		t.StaysOverlay(app, 2*time.Second, "after Start on the circle")
	})

	register("overlay.drag", "Dragging the circle: the window follows the cursor, the card opens at the new place, the circle reopens there, also after a restart", func(t *T) {
		app, _ := t.overlayWithFocus(AppOpts{})
		w0 := app.MustWindow()
		x, y := t.b.circleCentre(180)
		dx, dy := int32(450), int32(300)
		if err := t.b.Agent.Drag(x, y, x+dx, y+dy, 250); err != nil {
			t.Fatalf("drag: %v", err)
		}
		_ = t.b.Agent.Move(x+dx-t.b.px(500), y+dy, 8, 300)
		t.Sleep(1500 * time.Millisecond)
		t.Eventually(4*time.Second, "window follows the drag", func() (bool, string) {
			w, _ := app.Window()
			return abs32(w.X-(w0.X+dx)) <= 3 && abs32(w.Y-(w0.Y+dy)) <= 3 && w.W == w0.W && w.H == w0.H, fmt.Sprintf("%+v from %+v", w, w0)
		})
		w1 := app.MustWindow()
		cx := w1.X + w1.W/2
		circleTop := w1.Y
		size := t.b.px(180)
		box := t.circleAt(app, cx, circleTop, 180)
		t.Check(box.N > 3000 && math.Abs(float64(box.X0+box.X1)/2-float64(cx)) <= 3 && abs32(box.Y0-circleTop) <= 3, "circle after drag %+v, want centre %d top %d", box, cx, circleTop)
		card := Rect{X: cx - t.b.px(130), Y: circleTop + size + t.b.px(10), W: t.b.px(260), H: t.b.px(160)}
		closed := countPixels(t.Grab(card, "card-closed"), func(r, g, b uint8) bool { return r >= 200 && g >= 200 && b >= 200 })
		_ = t.b.Agent.Move(cx, circleTop+size/2, 8, 300)
		t.Sleep(1500 * time.Millisecond)
		open := countPixels(t.Grab(card, "card-open"), func(r, g, b uint8) bool { return r >= 200 && g >= 200 && b >= 200 })
		t.Check(closed < 800 && open > 6000, "card at the new place: %d light pixels closed, %d open", closed, open)
		box2 := t.circleAt(app, cx, circleTop, 180)
		t.Check(abs32(box2.X0-box.X0) <= 1 && abs32(box2.Y0-box.Y0) <= 1, "circle moved when the card opened: %+v -> %+v", box, box2)
		_ = t.b.Agent.Move(cx-t.b.px(400), circleTop+size/2, 8, 300)
		t.Sleep(1500 * time.Millisecond)
		again := countPixels(t.Grab(card, "card-closed-again"), func(r, g, b uint8) bool { return r >= 200 && g >= 200 && b >= 200 })
		t.Check(again < 800, "card stayed open after leaving: %d light pixels", again)
		if err := t.b.Agent.Click(cx, circleTop+size/2, 2); err != nil {
			t.Fatalf("double click: %v", err)
		}
		app.WaitMode("main", 6*time.Second)
		app.Click("btn-overlay")
		app.WaitMode("overlay", 6*time.Second)
		t.Eventually(5*time.Second, "overlay reopens where it was dragged", func() (bool, string) {
			w, _ := app.Window()
			return w.Topmost && abs32(w.X-w1.X) <= 2 && abs32(w.Y-w1.Y) <= 2, fmt.Sprintf("%+v, want at %d,%d", w, w1.X, w1.Y)
		})
		box3 := t.circleAt(app, cx, circleTop, 180)
		t.Check(box3.N > 3000 && abs32(box3.Y0-circleTop) <= 3, "circle after reopening %+v, want top %d", box3, circleTop)
		app.Kill()
		app = t.Launch(AppOpts{Keep: true})
		if _, err := app.REST.StartFocus("После перезапуска"); err != nil {
			t.Fatalf("start focus after restart: %v", err)
		}
		app.WaitMode("overlay", 10*time.Second)
		t.Eventually(5*time.Second, "overlay after a restart where it was dragged", func() (bool, string) {
			w, _ := app.Window()
			return w.Topmost && abs32(w.X-w1.X) <= 2 && abs32(w.Y-w1.Y) <= 2, fmt.Sprintf("%+v, want at %d,%d", w, w1.X, w1.Y)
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
		t.Eventually(4*time.Second, "frame grown around the same centre and top", func() (bool, string) {
			w, _ := app.Window()
			wantW, wantH := t.b.px(240), t.b.px(240+6+520)
			return w.Topmost && abs32(w.X+w.W/2-c.CX()) <= 1 && w.Y == c.Y && abs32(w.W-wantW) <= 1 && abs32(w.H-wantH) <= 1, fmt.Sprintf("%+v", w)
		})
	})

	register("overlay.stays-on-stop", "Stopping the timer externally keeps only the overlay: no main window pops up, the user keeps the focus", func(t *T) {
		app, bg := t.overlayWithFocus(AppOpts{})
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		app.WaitState(6*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		t.StaysOverlay(app, 3*time.Second, "after an external stop")
		t.expectCircleAtTop(app, 180)
		t.KeepsForeground(bg.Pid, 3*time.Second, "user window keeps the focus")
	})

	register("overlay.above-remote-fullscreen", "The circle stays above a full-screen remote desktop, also after a click into it", func(t *T) {
		app := t.Launch(AppOpts{})
		rdp := t.Spawn("mstsc", "pc - Подключение к удалённому рабочему столу", t.b.Screen, "-class", "TscShellContainerClass", "-popup", "-bg", "1E293B")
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
		bg := t.Spawn("notepad", "Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		t.StartedFocus(app, "Удалённая работа")
		t.expectCircleAtTop(app, 180)
		rdp := t.Spawn("mstsc", "pc - Подключение к удалённому рабочему столу", t.b.Screen, "-class", "TscShellContainerClass", "-popup", "-topmost", "-bg", "1E293B")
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
