//go:build windows

package main

import (
	"fmt"
	"time"
)

func everythingAutomatic(focusSeconds int) func(Settings) {
	return combine(shortDay(focusSeconds), withActivity(true, true, true), func(s Settings) {
		s["auto_start_focus"], s["auto_start_break"] = true, true
	})
}

func (a *App) noFocusWhileAway(d time.Duration, what string) {
	a.t.Holds(d, what, func() (bool, string) {
		st, err := a.REST.State()
		if err != nil {
			return true, ""
		}
		return st.Phase != "focus" || st.Paused, fmt.Sprintf("phase %s title %q remaining %d", st.Phase, st.Title(), st.RemainingSeconds)
	})
}

func (t *T) workingUntil(w *UserWindow, limit time.Duration, what string, done func() bool) {
	for end := time.Now().Add(limit); time.Now().Before(end); t.Sleep(1500 * time.Millisecond) {
		w.Type(2)
		if done() {
			return
		}
	}
	t.Fatalf("not reached: %s", what)
}

func (t *T) wheelMacro(w *UserWindow) {
	x, y := w.Point()
	for i := range 11 {
		turn := int32(120)
		if i >= 5 {
			turn = -120
		}
		if err := t.b.Agent.Wheel(x, y, turn); err != nil {
			t.Fatalf("wheel: %v", err)
		}
		time.Sleep(60 * time.Millisecond)
	}
}

func init() {
	register("absence.wheel-of-the-mouse", "The mouse turns its own wheel there and back every 25 seconds over a work window: nobody is at the laptop, no pomodoro starts, a running one is paused", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Page(workPage, workArea)
		code.Focus()
		t.Sleep(35 * time.Second)
		turning := func(d time.Duration, what string, holds func() (bool, string)) {
			for end := time.Now().Add(d); time.Now().Before(end); {
				t.wheelMacro(code)
				for next := time.Now().Add(25 * time.Second); time.Now().Before(next); time.Sleep(time.Second) {
					if ok, detail := holds(); !ok {
						t.Errorf("%s: %s", what, detail)
						return
					}
				}
			}
		}
		turning(150*time.Second, "an empty room", func() (bool, string) {
			st, err := app.REST.State()
			a := app.Status()
			return err != nil || st.SessionID == nil && a.Kind == "idle", fmt.Sprintf("phase %s activity %s idle %d s", st.Phase, a.Kind, a.IdleSeconds)
		})
		t.Check(len(app.Sessions()) == 0, "sessions in an empty room: %+v", app.Sessions())
		st := app.WaitAutoFocus(code, autoFocusWait)
		began := time.Now()
		turning(50*time.Second, "after the person left", func() (bool, string) {
			s, err := app.REST.State()
			away := time.Since(began) < 40*time.Second
			return away || err != nil || s.Paused || s.Break() || s.SessionID == nil, fmt.Sprintf("pomodoro %s runs on: %+v", st.Session(), s)
		})
	})

	register("absence.after-a-break", "The break ends while nobody is at the laptop: no pomodoro runs until the person is back, then the interrupted one goes on", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: everythingAutomatic(900)})
		code := t.Page(workPage, workArea)
		code.Focus()
		var focus State
		t.workingUntil(code, 130*time.Second, "a pomodoro of the work", func() bool {
			focus = app.State()
			return focus.Phase == "focus" && !focus.Paused
		})
		app.WaitState(70*time.Second, "a break because nobody is there", func(s State) bool { return s.Break() })
		t.NothingHangs(app, 5*time.Second, "during the break of an empty room")
		app.WaitState(150*time.Second, "the break is over and the app waits", func(s State) bool { return s.Phase == "idle" && s.AwaitsReturn })
		t.NothingHangs(app, 10*time.Second, "after the break of an empty room")
		app.noFocusWhileAway(90*time.Second, "no pomodoro in an empty room")
		code.Focus()
		t.workingUntil(code, 60*time.Second, "the interrupted pomodoro after the return", func() bool {
			st := app.State()
			return st.Phase == "focus" && !st.Paused && st.Session() == focus.Session()
		})
		t.expectCircleAtTop(app, 180)
		spent := t.Elapsed(app.State())
		t.Check(spent < 200, "the empty room was counted as work: %d s", spent)
		t.Check(len(app.Sessions()) <= 2, "extra sessions: %+v", app.Sessions())
	})

	register("absence.nobody-came", "The person leaves right after a break: the pomodoro that has just started is not credited and nothing starts again", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: everythingAutomatic(60)})
		code := t.Page(workPage, workArea)
		code.Focus()
		t.workingUntil(code, 130*time.Second, "a pomodoro of the work", func() bool { return app.State().Phase == "focus" })
		t.workingUntil(code, 100*time.Second, "the break after it", func() bool { return app.State().Break() })
		t.workingUntil(code, 150*time.Second, "the next pomodoro by itself", func() bool { return app.State().Phase == "focus" })
		next := app.State()
		app.WaitState(60*time.Second, "the empty pomodoro is taken back", func(s State) bool { return s.Phase != "focus" })
		app.noFocusWhileAway(60*time.Second, "nothing starts again")
		after := app.State()
		t.Check(after.CompletedToday == next.CompletedToday && after.CreditToday == next.CreditToday, "an empty pomodoro was credited: %+v, before it %+v", after, next)
		if s, ok := app.SessionByID(next.Session()); ok {
			t.Check(s.OutcomeValue() != "completed", "the empty pomodoro is completed: %+v", s)
		}
	})

	register("overlay.buttons-size", "The size of the circle buttons follows the setting at once and from the slider", func(t *T) {
		app := t.Launch(AppOpts{Settings: func(s Settings) { sub(s, "overlay")["buttons_size"] = 20 }})
		t.StartedFocus(app, "Кнопки")
		app.openCard()
		width := func() float64 { return app.controlSize("overlay-btn-pause") }
		t.Eventually(5*time.Second, "small buttons", func() (bool, string) { w := width(); return w > 18 && w < 22, fmt.Sprint(w) })
		if _, err := app.REST.Patch(func(s Settings) { sub(s, "overlay")["buttons_size"] = 48 }); err != nil {
			t.Fatalf("settings: %v", err)
		}
		t.Eventually(5*time.Second, "big buttons", func() (bool, string) { w := width(); return w > 45 && w < 51, fmt.Sprint(w) })
		app.ToMain()
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "the slider", func() (bool, string) { return app.Has("set-overlay-buttons-size"), "" })
		app.Click("set-overlay-buttons-size")
		if err := t.b.Agent.Keys(vkHome); err != nil {
			t.Fatalf("slider keys: %v", err)
		}
		app.SettingsBecome("the smallest buttons", func(s Settings) bool { return sub(s, "overlay")["buttons_size"] == float64(16) })
	})
}
