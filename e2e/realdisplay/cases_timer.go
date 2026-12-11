//go:build windows

package main

import (
	"fmt"
	"strings"
	"time"
)

func init() {
	register("timer.focus-button-overlay", "Focus button: focus starts, the window shrinks to the overlay at top centre, always on top", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-focus")
		st := app.WaitState(5*time.Second, "focus running", func(s State) bool { return s.Phase == "focus" && !s.Paused })
		want := app.PlannedFocusSeconds(1500)
		t.Check(st.PlannedSeconds == want, "planned %d s, want %d", st.PlannedSeconds, want)
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 180)
		t.expectCircleAtTop(app, 180)
		digits := app.Text("overlay-digits")
		mm := want / 60
		t.Check(strings.HasPrefix(digits, fmt.Sprintf("%02d:", mm-1)) || digits == fmt.Sprintf("%02d:00", mm), "overlay digits %q for %d s", digits, want)
	})

	register("timer.double-click-returns", "Double click on the circle returns the main window at its previous size, not topmost, with working buttons", func(t *T) {
		app := t.Launch(AppOpts{})
		before := app.MustWindow()
		app.Click("btn-focus")
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 180)
		app.ToMain()
		w := app.MustWindow()
		t.Check(w.W == before.W && w.H == before.H, "main window %dx%d after the overlay, was %dx%d", w.W, w.H, before.W, before.H)
		t.Check(!w.Topmost, "main window stayed topmost")
		t.Check(app.State().Phase == "focus", "focus did not survive the return")
		app.Click("btn-pause")
		app.WaitState(5*time.Second, "paused by the main button", func(s State) bool { return s.Paused })
	})

	register("timer.escape-returns", "Esc in the overlay returns the main window", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-focus")
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 180)
		x, y := t.b.circleCentre(180)
		if err := t.b.Agent.Click(x, y, 1); err != nil {
			t.Fatalf("click circle: %v", err)
		}
		t.Sleep(400 * time.Millisecond)
		if err := t.b.Agent.Keys(vkEscape); err != nil {
			t.Fatalf("esc: %v", err)
		}
		app.WaitMode("main", 6*time.Second)
		t.Check(app.State().Phase == "focus", "focus did not survive Esc")
	})

	register("timer.f9-toggles", "F9 toggles between the main window and the overlay", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-focus")
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 180)
		for i, want := range []string{"main", "overlay", "main"} {
			if err := t.b.Agent.Keys(vkF9); err != nil {
				t.Fatalf("F9: %v", err)
			}
			if !app.WaitMode(want, 6*time.Second) {
				t.Fatalf("F9 #%d did not switch to %s", i+1, want)
			}
			if want == "overlay" {
				t.ExpectOverlayFrame(app, 180)
			}
			t.Sleep(500 * time.Millisecond)
		}
	})

	register("timer.pause-resume", "Pause and resume from the main window: time stands still, pause accumulates", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-focus")
		app.WaitMode("overlay", 8*time.Second)
		app.ToMain()
		app.Click("btn-pause")
		app.WaitState(5*time.Second, "paused", func(s State) bool { return s.Paused })
		t.Eventually(5*time.Second, "paused label", func() (bool, string) { return app.Has("paused-label"), "" })
		d1 := app.Text("timer-digits")
		t.Sleep(2500 * time.Millisecond)
		d2 := app.Text("timer-digits")
		t.Check(d1 == d2 && d1 != "", "digits moved on pause: %q -> %q", d1, d2)
		app.Click("btn-pause")
		st := app.WaitState(5*time.Second, "resumed", func(s State) bool { return !s.Paused && s.Phase == "focus" })
		t.Check(st.PausedTotalSeconds >= 2, "paused total %d s, want >= 2", st.PausedTotalSeconds)
		t.Sleep(2200 * time.Millisecond)
		d3 := app.Text("timer-digits")
		t.Check(d3 != d2, "digits do not run after resume: %q", d3)
	})

	register("timer.complete-partial", "Complete halfway: fraction 1/2, the break starts by itself, chime, day counter", func(t *T) {
		app := t.Launch(AppOpts{Settings: shortDay(60)})
		app.InstallAudioProbe()
		app.Click("btn-focus")
		st := app.WaitState(5*time.Second, "focus", func(s State) bool { return s.Phase == "focus" })
		t.Check(st.PlannedSeconds == 60, "planned %d s, want 60", st.PlannedSeconds)
		focusID := st.Session()
		app.WaitMode("overlay", 8*time.Second)
		app.ToMain()
		app.InstallAudioProbe()
		t.WaitElapsed(app, 29)
		hint := app.Attr("credit-hint", "data-twelfths")
		t.Check(hint == "6", "credit hint %q twelfths, want 6", hint)
		app.Click("btn-complete")
		after := app.WaitState(6*time.Second, "break after finish", func(s State) bool { return s.Break() })
		t.Check(after.CompletedToday == 1, "completed today %d", after.CompletedToday)
		t.Check(after.CreditToday == 0.5, "credit today %.2f, want 0.5", after.CreditToday)
		s, ok := app.SessionByID(focusID)
		if t.Check(ok, "focus session missing") {
			t.Check(s.OutcomeValue() == "completed", "outcome %q", s.OutcomeValue())
			t.Check(s.CreditTwelfths != nil && *s.CreditTwelfths == 6, "credit twelfths %v", s.CreditTwelfths)
			t.Check(s.FocusSeconds != nil && *s.FocusSeconds >= 29 && *s.FocusSeconds <= 36, "focus seconds %v", s.FocusSeconds)
		}
		t.Eventually(5*time.Second, "end sound", func() (bool, string) {
			p := app.Plays()
			return len(p) >= 1 && strings.Contains(p[0], "/sound/default"), fmt.Sprint(p)
		})
		t.Eventually(5*time.Second, "new pomodoro button", func() (bool, string) {
			txt := app.Text("btn-skip-break")
			return strings.Contains(txt, "Новый помидор"), txt
		})
		var status string
		t.Check(app.CDP.Eval(`fetch("/sound/default").then(r => r.status + " " + r.headers.get("content-type"))`, &status) == nil && strings.HasPrefix(status, "200 audio/"), "default chime %q", status)
		t.Eventually(5*time.Second, "day counter", func() (bool, string) {
			done := app.Attr("day-counter", "data-completed")
			dot, _ := app.CDP.Attr(`[data-testid="day-dot"][data-idx="0"]`, "data-state")
			return done == "1" && dot == "done", "completed " + done + ", first dot " + dot
		})
	})

	register("timer.stop-abandons", "Stop abandons the pomodoro without credit and returns to idle", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-focus")
		st := app.WaitState(5*time.Second, "focus", func(s State) bool { return s.Phase == "focus" })
		app.WaitMode("overlay", 8*time.Second)
		app.ToMain()
		app.Click("btn-stop")
		after := app.WaitState(5*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		t.Check(after.CompletedToday == 0 && after.CreditToday == 0, "stop counted: %+v", after)
		s, ok := app.SessionByID(st.Session())
		if t.Check(ok, "session missing") {
			t.Check(s.OutcomeValue() == "abandoned", "outcome %q", s.OutcomeValue())
			t.Check(s.CreditTwelfths == nil || *s.CreditTwelfths == 0, "credit %v", s.CreditTwelfths)
		}
		t.Eventually(3*time.Second, "focus button back", func() (bool, string) { return app.Has("btn-focus"), "" })
	})

	register("timer.focus-expires", "Focus expires by itself: credit 1, chime, break in the overlay, main window at the end of the break without stealing focus", func(t *T) {
		app := t.Launch(AppOpts{Settings: shortDay(60)})
		bg := t.Spawn("notepad", "Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		app.InstallAudioProbe()
		st := t.StartedFocus(app, "Истечение")
		app.InstallAudioProbe()
		t.Check(st.PlannedSeconds == 60, "planned %d", st.PlannedSeconds)
		brk := app.WaitState(90*time.Second, "break after the focus ran out", func(s State) bool { return s.Break() })
		t.Check(brk.CompletedToday == 1 && brk.CreditToday == 1, "after expiry: completed %d credit %.2f", brk.CompletedToday, brk.CreditToday)
		s, ok := app.SessionByID(st.Session())
		t.Check(ok && s.OutcomeValue() == "completed" && s.CreditTwelfths != nil && *s.CreditTwelfths == 12, "expired session %+v", s)
		t.Eventually(5*time.Second, "end sound", func() (bool, string) { return len(app.Plays()) >= 1, "" })
		t.Check(app.Mode() == "overlay", "break left the overlay: %s", app.Mode())
		t.expectCircleAtTop(app, 180)
		t.Check(int(t.Foreground().Pid) == bg.Pid, "focus left the user window during the break")
		wantBreak := 120
		if plan, err := app.REST.Plan(); err == nil && len(plan) > 0 && plan[0].BreakMinutes != nil && *plan[0].BreakMinutes > 0 {
			wantBreak = *plan[0].BreakMinutes * 60
		}
		t.Check(brk.PlannedSeconds == wantBreak, "break planned for %d s, the plan of the slot says %d s", brk.PlannedSeconds, wantBreak)
		app.WaitState(time.Duration(brk.PlannedSeconds+40)*time.Second, "idle after the break", func(s State) bool { return s.Phase == "idle" })
		app.WaitMode("main", 8*time.Second)
		t.Eventually(5*time.Second, "main window back", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Visible && !w.Topmost && w.W == t.b.px(980), fmt.Sprintf("%+v", w)
		})
		t.KeepsForeground(bg.Pid, 3*time.Second, "user window keeps the focus when the main window returns")
	})

	register("timer.auto-start-focus", "Focus auto-starts after a break: focus by itself, overlay without stealing focus", func(t *T) {
		app := t.Launch(AppOpts{Settings: combine(shortDay(60), func(s Settings) { s["auto_start_focus"] = true })})
		bg := t.Spawn("notepad", "Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		if _, err := app.REST.StartBreak(); err != nil {
			t.Fatalf("start break: %v", err)
		}
		app.WaitState(5*time.Second, "break", func(s State) bool { return s.Break() })
		app.WaitState(90*time.Second, "focus started by itself", func(s State) bool { return s.Phase == "focus" && !s.Paused })
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 180)
		t.KeepsForeground(bg.Pid, 3*time.Second, "user window keeps the focus when the overlay appears")
	})

	register("timer.break-button", "Break button in idle, and Stop as end the break", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-break")
		st := app.WaitState(5*time.Second, "break", func(s State) bool { return s.Break() })
		t.Check(app.Mode() == "main", "break moved to the overlay: %s", app.Mode())
		title := app.Attr("btn-stop", "title")
		t.Check(title == "Закончить перерыв", "stop title %q", title)
		app.Click("btn-stop")
		app.WaitState(5*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		s, ok := app.SessionByID(st.Session())
		t.Check(ok && s.Kind == "break" && s.EndedAt != nil, "break session %+v", s)
	})

	register("timer.skip-break-new-pomodoro", "New pomodoro during a break: the break is cancelled, the pomodoro keeps its topic", func(t *T) {
		app := t.Launch(AppOpts{Settings: shortDay(60)})
		first := t.StartedFocus(app, "Тема А")
		t.WaitElapsed(app, 10)
		if _, err := app.REST.Stop("completed"); err != nil {
			t.Fatalf("finish: %v", err)
		}
		brk := app.WaitState(5*time.Second, "break", func(s State) bool { return s.Break() })
		s, _ := app.SessionByID(first.Session())
		t.Check(s.CreditTwelfths != nil && *s.CreditTwelfths == 3, "credit after 10 s of 60: %v", s.CreditTwelfths)
		app.ToMain()
		app.Click("btn-skip-break")
		next := app.WaitState(5*time.Second, "new focus", func(s State) bool { return s.Phase == "focus" })
		t.Check(next.Session() != first.Session(), "same session reused")
		t.Check(next.Title() == "Тема А", "new pomodoro title %q", next.Title())
		b, ok := app.SessionByID(brk.Session())
		t.Check(ok && b.EndedAt != nil, "break not closed: %+v", b)
		app.WaitMode("overlay", 8*time.Second)
	})

	register("timer.day-progress", "Day progress: plan dots and the Today X of Y counter, also right after a settings change", func(t *T) {
		app := t.Launch(AppOpts{Settings: shortDay(60)})
		agree := func(what string) {
			t.Eventually(10*time.Second, what, func() (bool, string) {
				st, err := app.REST.State()
				if err != nil {
					return false, err.Error()
				}
				n, _ := app.CDP.Count(tid("day-dot"))
				total := app.Attr("day-counter", "data-total")
				return n == st.DayTotal && n > 0 && total == fmt.Sprint(st.DayTotal), fmt.Sprintf("%d dots, counter total %s, REST day total %d", n, total, st.DayTotal)
			})
		}
		agree("day dots after start")
		before := app.State().DayTotal
		if _, err := app.REST.Patch(func(s Settings) { s["focus_duration_seconds"] = 120 }); err != nil {
			t.Fatalf("settings: %v", err)
		}
		agree("day dots after the plan was rebuilt")
		t.Logf("day total %d -> %d", before, app.State().DayTotal)
	})
}
