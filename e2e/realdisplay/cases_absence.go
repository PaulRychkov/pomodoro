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

func init() {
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
		app.WaitState(150*time.Second, "the break is over and the app waits", func(s State) bool { return s.Phase == "idle" && s.AwaitsReturn })
		app.noFocusWhileAway(100*time.Second, "no pomodoro in an empty room")
		code.Focus()
		t.workingUntil(code, 60*time.Second, "the interrupted pomodoro after the return", func() bool {
			st := app.State()
			return st.Phase == "focus" && !st.Paused && st.Session() == focus.Session()
		})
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
		width := func() float64 {
			var w float64
			_ = app.CDP.Eval(`document.querySelector('[data-testid="overlay-btn-pause"]')?.getBoundingClientRect().width ?? 0`, &w)
			return w
		}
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
