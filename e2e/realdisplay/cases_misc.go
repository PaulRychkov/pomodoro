//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	vkEnter      = 0x0D
	argKeepAlive = "--keep-alive"
	argExit      = "--exit"
	argLogin     = "--login"
)

func (a *App) waitHidden(timeout time.Duration) {
	a.t.Eventually(timeout, "window hidden", func() (bool, string) {
		w, ok := a.Window()
		return ok && !w.Visible, fmt.Sprintf("%+v", w)
	})
}

func (a *App) waitQuestion(want string) {
	a.t.Eventually(5*time.Second, "the question about "+want, func() (bool, string) {
		got := a.Attr("close-dialog", "data-question")
		return got == want, got
	})
}

func (a *App) slotControl(idx int) string {
	return fmt.Sprintf(`[data-testid="plan-slot"][data-idx="%d"] [data-testid="slot-control"]`, idx)
}

func (a *App) PlanNow() []PlanSlot {
	slots, err := a.REST.Plan()
	if err != nil {
		a.t.Fatalf("plan: %v", err)
	}
	return slots
}

func (a *App) WaitTitle(timeout time.Duration, title string) State {
	return a.WaitState(timeout, "focus on "+title, func(s State) bool { return s.Phase == "focus" && !s.Paused && s.Title() == title })
}

func (t *T) hangFiles(app *App) []string {
	m, _ := filepath.Glob(filepath.Join(app.Dir, "logs", "hang-*"))
	return m
}

func init() {
	register("startup.db-later", "Startup without the database: the window shows at once, the core reconnects with backoff and comes alive when the database appears", func(t *T) {
		dbDir := filepath.Join(t.runDir(), "later")
		began := time.Now()
		app := t.Launch(AppOpts{NoWait: true, Env: map[string]string{"POMO_DB_PATH": filepath.Join(dbDir, "test.db")}})
		t.Metric("window_seconds", time.Since(began).Seconds())
		t.Check(time.Since(began) < 15*time.Second, "window took %.1fs without a database", time.Since(began).Seconds())
		t.Eventually(15*time.Second, "loading screen", func() (bool, string) {
			var txt string
			_ = app.CDP.Eval(`document.body.innerText`, &txt)
			return strings.Contains(txt, "Ядро приложения запускается"), txt
		})
		t.Eventually(25*time.Second, "two failed attempts in the log", func() (bool, string) {
			n := strings.Count(app.Log(), "backend init failed")
			return n >= 2, fmt.Sprint(n)
		})
		t.Check(!app.REST.Healthy(), "REST answers without a database")
		if err := os.MkdirAll(dbDir, 0o755); err != nil {
			t.Fatalf("db dir: %v", err)
		}
		t.Eventually(25*time.Second, "core ready after the database appears", func() (bool, string) {
			_, err := app.REST.State()
			return err == nil, fmt.Sprint(err)
		})
		t.Eventually(15*time.Second, "timer screen", func() (bool, string) { return app.Has("phase-title"), "" })
		app.Click("btn-focus")
		app.WaitState(5*time.Second, "focus works", func(s State) bool { return s.Phase == "focus" })
	})

	register("startup.close-keeps-working", "The close button only hides the window: the timer works on, a new focus shows the overlay, opening the app again shows the same window", func(t *T) {
		app := t.Launch(AppOpts{})
		w0 := app.MustWindow()
		app.Click("btn-close")
		app.waitHidden(5 * time.Second)
		t.Check(app.REST.Healthy() && t.alive(app.Pid), "the app must keep running behind the closed window")
		t.Sleep(100 * time.Second)
		t.Check(!strings.Contains(app.Log(), "интерфейс не отвечает на пинг"), "a hidden page must not be taken for a hung one")
		w, _ := app.Window()
		t.Check(!w.Visible, "the closed window came back by itself: %+v", w)

		app.LaunchAgain()
		t.Eventually(8*time.Second, "the same window again", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Visible && !w.Iconic && w.Rect() == w0.Rect(), fmt.Sprintf("%+v, want %+v", w, w0)
		})
		t.Eventually(5*time.Second, "opened window in front", func() (bool, string) {
			fg := t.Foreground()
			return int(fg.Pid) == app.Pid, fmt.Sprintf("%+v", fg)
		})

		app.Click("btn-close")
		app.waitHidden(5 * time.Second)
		t.StartedFocus(app, "В фоне")
		t.ExpectOverlayFrame(app, 180)
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		app.ToMain()
	})

	register("startup.rest-keeps-closed", "The rest timer shows over a closed window and leaves it closed", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, false, false)})
		app.Click("btn-close")
		app.waitHidden(5 * time.Second)
		game := t.Spawn("steam", "Steam", workArea)
		game.Focus()
		game.WorkUntil(40*time.Second, func() bool { return app.Mode() == "rest" })
		app.WaitMode("rest", 5*time.Second)
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		code.WorkUntil(40*time.Second, func() bool { return app.Mode() == "main" })
		app.waitHidden(5 * time.Second)
	})

	register("startup.exit", "The exit in the settings ends the process; the keep-alive respects it, the user opens the app again", func(t *T) {
		app := t.Launch(AppOpts{})
		app.LaunchAgain(argKeepAlive)
		t.Check(t.alive(app.Pid), "a keep-alive launch must not touch the running app")
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "settings view", func() (bool, string) { return app.Has("app-exit"), "" })
		app.Click("app-exit")
		app.waitQuestion("exit")
		app.Click("close-cancel")
		t.Sleep(time.Second)
		t.Check(t.alive(app.Pid) && !app.Has("close-dialog"), "the cancelled exit must leave the app running")
		app.Click("app-exit")
		app.waitQuestion("exit")
		app.Click("close-exit")
		t.Eventually(15*time.Second, "process gone", func() (bool, string) {
			return !t.alive(app.Pid) && !app.REST.Healthy(), ""
		})
		for _, arg := range []string{argKeepAlive, argLogin} {
			app.LaunchAgain(arg)
			t.Check(!app.REST.Healthy(), "%s must not undo a full exit", arg)
		}
		app = t.Launch(AppOpts{Keep: true})
		app.LaunchAgain(argExit)
		t.Eventually(15*time.Second, "process gone after the exit command", func() (bool, string) {
			return !t.alive(app.Pid) && !app.REST.Healthy(), ""
		})
	})

	register("startup.collect-only", "Without the self-restore the close button asks; after the confirmation there are no pomodoros and no overlay, also after a kill and at login, but the activity is still recorded; opening the app brings the pomodoros back", func(t *T) {
		opts := func(o AppOpts) AppOpts {
			o.Tasks, o.Settings = true, withActivity(true, true, true)
			return o
		}
		app := t.Launch(opts(AppOpts{}))
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "settings view", func() (bool, string) { return app.Has("no-self-restore"), "" })
		app.Click("no-self-restore")
		t.Sleep(time.Second)
		app.Click("btn-close")
		app.waitQuestion("close")
		app.Click("close-cancel")
		w, _ := app.Window()
		t.Check(w.Visible, "the cancelled question must leave the window")

		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.WaitAutoFocus(code, 40*time.Second)
		app.ToMain()
		app.Click("btn-close")
		app.waitQuestion("close")
		app.Click("close-turn-off")
		app.waitHidden(5 * time.Second)
		app.WaitState(5*time.Second, "no pomodoro", func(s State) bool { return s.SessionID == nil })

		quiet := func(what string) {
			before, err := app.REST.Report()
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			code.Focus()
			code.WorkFor(35 * time.Second)
			s := app.State()
			t.Check(s.SessionID == nil, "%s: a pomodoro started: %+v", what, s)
			w, ok := app.Window()
			t.Check(!ok || !w.Visible, "%s: something is on the screen: %+v", what, w)
			after, err := app.REST.Report()
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			t.Check(after.Totals.Useful >= before.Totals.Useful+20, "%s: the activity is not recorded: %v, before %v", what, after.Totals.Useful, before.Totals.Useful)
		}
		quiet("after the confirmation")
		for _, arg := range []string{argKeepAlive, argLogin} {
			app.Kill()
			code.Focus()
			app = t.Launch(opts(AppOpts{Keep: true, Hidden: true, Args: []string{arg}}))
			quiet("after a kill and " + arg)
		}

		app.LaunchAgain()
		t.Eventually(8*time.Second, "the window again", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Visible, fmt.Sprintf("%+v", w)
		})
		code.Focus()
		app.WaitAutoFocus(code, 60*time.Second)
		app.WaitMode("overlay", 8*time.Second)
	})

	register("startup.keep-alive", "After a crash the keep-alive brings the app back in the background without taking the focus, and the work gets its pomodoro again", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.WaitAutoFocus(code, 40*time.Second)
		app.Kill()
		code.Focus()
		app = t.Launch(AppOpts{Tasks: true, Keep: true, Hidden: true, Args: []string{argKeepAlive}, Settings: withActivity(true, true, true)})
		t.Sleep(2 * time.Second)
		t.Check(code.IsForeground(), "the background start took the focus: %+v", t.Foreground())
		app.WaitAutoFocus(code, 60*time.Second)
		app.WaitMode("overlay", 8*time.Second)
	})

	register("activity.no-database", "Without the database the activity is written to disk and reaches the report when the database appears", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, false, false)})
		t.Sleep(6 * time.Second)
		app.Kill()
		dbDir := filepath.Join(t.runDir(), "later")
		app = t.Launch(AppOpts{Tasks: true, Keep: true, NoWait: true, Env: map[string]string{"POMO_DB_PATH": filepath.Join(dbDir, "test.db")}})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		code.WorkFor(25 * time.Second)
		t.Check(!app.REST.Healthy(), "REST answers without a database")
		if err := os.MkdirAll(dbDir, 0o755); err != nil {
			t.Fatalf("db dir: %v", err)
		}
		t.Eventually(30*time.Second, "core ready", func() (bool, string) {
			_, err := app.REST.State()
			return err == nil, fmt.Sprint(err)
		})
		t.Eventually(30*time.Second, "the time without the database in the report", func() (bool, string) {
			r, err := app.REST.Report()
			if err != nil {
				return false, err.Error()
			}
			return r.Totals.Useful >= 18, fmt.Sprintf("%+v", r.Totals)
		})
		t.Eventually(30*time.Second, "everything is delivered", func() (bool, string) {
			_, err := os.Stat(filepath.Join(app.Dir, "appdata", "pomodoro", "activity-spool.json"))
			return os.IsNotExist(err), fmt.Sprint(err)
		})
	})

	register("window.minimise-restore", "Minimise; an external focus start shows the overlay from the minimised state; stop keeps the overlay, a double click returns the normal main window", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("btn-minimise")
		t.Eventually(5*time.Second, "minimised", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Iconic, fmt.Sprintf("%+v", w)
		})
		t.StartedFocus(app, "Из свёрнутого")
		t.ExpectOverlayFrame(app, 180)
		t.expectCircleAtTop(app, 180)
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		app.WaitState(6*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		t.StaysOverlay(app, 2*time.Second, "after the stop")
		app.ToMain()
		t.Eventually(5*time.Second, "main window restored", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Visible && !w.Iconic && !w.Topmost && w.W == t.b.px(980) && w.H == t.b.px(700), fmt.Sprintf("%+v", w)
		})
	})

	register("window.main-position-kept", "The main window reopens where the user moved it: after the overlay and after a restart", func(t *T) {
		app := t.Launch(AppOpts{})
		w0 := app.MustWindow()
		x, y, ok := app.ScreenPoint("header")
		if !ok {
			t.Fatalf("no header on screen")
		}
		dx, dy := -t.b.px(160), t.b.px(60)
		if err := t.b.Agent.Drag(x, y, x+dx, y+dy, 400); err != nil {
			t.Fatalf("drag: %v", err)
		}
		var moved Window
		t.Eventually(5*time.Second, "main window moved", func() (bool, string) {
			w, _ := app.Window()
			moved = w
			return w.X-w0.X <= dx/2 && w.Y-w0.Y >= dy/2 && w.W == w0.W && w.H == w0.H, fmt.Sprintf("%+v from %+v", w, w0)
		})
		t.Sleep(3 * time.Second)
		app.Click("btn-focus")
		app.WaitMode("overlay", 6*time.Second)
		t.expectCircleAtTop(app, 180)
		app.ToMain()
		t.Eventually(5*time.Second, "main window back at the moved place", func() (bool, string) {
			w, _ := app.Window()
			return abs32(w.X-moved.X) <= 2 && abs32(w.Y-moved.Y) <= 2 && w.W == moved.W && w.H == moved.H, fmt.Sprintf("%+v, want %+v", w, moved)
		})
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		app.Kill()
		app = t.Launch(AppOpts{Keep: true})
		t.Eventually(5*time.Second, "main window after a restart at the moved place", func() (bool, string) {
			w, _ := app.Window()
			return w.Visible && abs32(w.X-moved.X) <= 2 && abs32(w.Y-moved.Y) <= 2 && w.W == moved.W && w.H == moved.H, fmt.Sprintf("%+v, want %+v", w, moved)
		})
	})

	register("plan.list", "Day plan from tasks: slots and groups in the UI match REST", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true})
		var slots []PlanSlot
		t.Eventually(15*time.Second, "plan with tasks", func() (bool, string) {
			slots = app.PlanNow()
			return len(slots) > 0 && slots[0].Task != nil, fmt.Sprint(len(slots))
		})
		t.Eventually(15*time.Second, "slots on screen", func() (bool, string) {
			n, _ := app.CDP.Count(tid("plan-slot"))
			return n == len(slots), fmt.Sprintf("%d on screen, %d in REST", n, len(slots))
		})
		first, _ := app.CDP.Text(`[data-testid="plan-slot"][data-idx="0"]`)
		t.Check(strings.Contains(first, slots[0].Title()), "first slot %q does not show %q", first, slots[0].Title())
		groups, _ := app.CDP.Count(tid("plan-group"))
		t.Check(groups >= 1, "no plan groups")
		titles := map[string]int{}
		for _, s := range slots {
			titles[s.Title()]++
		}
		t.Logf("%d slots %v, %d groups", len(slots), titles, groups)
		t.Check(titles["Работа"] > 0 && titles["ИИ"] > 0, "plan misses tasks: %v", titles)
	})

	register("plan.start-slot-parks", "Starting another slot parks the current pomodoro; resuming the parked one continues the same session", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true})
		var slots []PlanSlot
		t.Eventually(15*time.Second, "plan", func() (bool, string) {
			slots = app.PlanNow()
			return len(slots) >= 3 && slots[0].Task != nil, fmt.Sprint(len(slots))
		})
		otherIdx := -1
		for i, s := range slots {
			if i > 0 && s.Title() != slots[0].Title() {
				otherIdx = s.Idx
				break
			}
		}
		if otherIdx < 0 {
			t.Fatalf("no slot of another topic in %d slots", len(slots))
		}
		firstTitle, otherTitle := slots[0].Title(), slots[otherIdx].Title()
		app.Click("btn-focus")
		a := app.WaitTitle(6*time.Second, firstTitle)
		app.WaitMode("overlay", 8*time.Second)
		app.ToMain()
		app.ClickSel(app.slotControl(otherIdx))
		b := app.WaitTitle(6*time.Second, otherTitle)
		t.Check(b.Session() != a.Session(), "other slot reused the session")
		parked, ok := app.SessionByID(a.Session())
		t.Check(ok && parked.EndedAt == nil, "parked pomodoro was closed: %+v", parked)
		app.WaitMode("overlay", 8*time.Second)
		app.ToMain()
		var parkedIdx = -1
		t.Eventually(10*time.Second, "parked slot in the plan", func() (bool, string) {
			for _, s := range app.PlanNow() {
				if s.SessionState == "paused" && s.Title() == firstTitle {
					parkedIdx = s.Idx
					return true, ""
				}
			}
			return false, ""
		})
		if parkedIdx < 0 {
			t.Fatalf("parked slot not found")
		}
		t.Sleep(1500 * time.Millisecond)
		app.ClickSel(app.slotControl(parkedIdx))
		c := app.WaitTitle(6*time.Second, firstTitle)
		t.Check(c.Session() == a.Session(), "resuming the parked slot started a new session")
		t.Check(c.PausedTotalSeconds > 0, "parked time not counted as pause")
	})

	register("plan.advice", "Plan advice: what the plan expects now, on the main screen and in REST", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, false, false)})
		var adv *Advice
		t.Eventually(15*time.Second, "advice", func() (bool, string) {
			a, err := app.REST.Advice()
			adv = a
			return err == nil && a != nil && a.Title != "", fmt.Sprint(err)
		})
		if adv == nil {
			return
		}
		slots := app.PlanNow()
		t.Check(len(slots) > 0 && adv.Title == slots[0].Title(), "advice %q, first slot %q", adv.Title, slots[0].Title())
		t.Eventually(15*time.Second, "advice line on the main screen", func() (bool, string) {
			txt := app.Text("activity-plan")
			return strings.Contains(txt, adv.Title), txt
		})
		app.Click("btn-focus")
		app.WaitTitle(6*time.Second, slots[0].Title())
		t.Eventually(10*time.Second, "advice confirms the running pomodoro", func() (bool, string) {
			a, err := app.REST.Advice()
			return err == nil && a != nil && a.Matches, fmt.Sprintf("%+v", a)
		})
	})

	register("sessions.relabel", "Day session list and relabelling a finished session", func(t *T) {
		app := t.Launch(AppOpts{})
		st := t.StartedFocus(app, "Старая метка")
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		app.WaitState(6*time.Second, "idle", func(s State) bool { return s.Phase == "idle" })
		app.ToMain()
		row := fmt.Sprintf(`[data-testid="session-row"][data-id="%s"]`, st.Session())
		sel := `[data-testid="session-row"]`
		if ok, _ := app.CDP.Exists(row); ok {
			sel = row
		}
		t.Eventually(10*time.Second, "session row", func() (bool, string) {
			txt, _ := app.CDP.Text(sel)
			return strings.Contains(txt, "Старая метка"), txt
		})
		app.ClickSel(sel + ` [data-testid="session-relabel"]`)
		t.Eventually(5*time.Second, "relabel panel", func() (bool, string) { return app.Has("session-relabel-panel"), "" })
		app.Click("binding-mode-label")
		app.Click("binding-label-input")
		app.TypeText("20261210")
		if err := t.b.Agent.Keys(vkEnter); err != nil {
			t.Fatalf("enter: %v", err)
		}
		t.Eventually(8*time.Second, "relabelled session", func() (bool, string) {
			s, ok := app.SessionByID(st.Session())
			return ok && s.Title() == "20261210", s.Title()
		})
		t.Eventually(8*time.Second, "new title on screen", func() (bool, string) {
			txt, _ := app.CDP.Text(sel)
			return strings.Contains(txt, "20261210"), txt
		})
	})

	register("settings.durations-ui", "Durations and auto-starts change in settings through real input", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "settings view", func() (bool, string) { return app.Has("set-focus"), "" })
		app.Click("set-focus")
		app.SelectAll()
		app.TypeText("30")
		app.Click("set-short")
		app.SelectAll()
		app.TypeText("7")
		before := app.Attr("set-autostart-break", "data-checked")
		app.Click("set-autostart-break")
		app.Click("settings-save")
		t.Eventually(5*time.Second, "saved", func() (bool, string) { return app.Has("settings-status"), app.Text("settings-error") })
		s, err := app.REST.Settings()
		if err != nil {
			t.Fatalf("settings: %v", err)
		}
		t.Check(s["focus_duration_seconds"] == float64(1800), "focus %v", s["focus_duration_seconds"])
		t.Check(s["short_break_seconds"] == float64(420), "short break %v", s["short_break_seconds"])
		t.Check(fmt.Sprint(s["auto_start_break"]) != before, "auto_start_break %v, was %s", s["auto_start_break"], before)
	})

	register("settings.overlay-ui", "Circle size and digits change in settings and apply to the overlay", func(t *T) {
		app := t.Launch(AppOpts{})
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "settings view", func() (bool, string) { return app.Has("set-overlay-size"), "" })
		app.Click("set-overlay-size")
		keys := []uint16{vkHome}
		for i := 0; i < 18; i++ {
			keys = append(keys, vkRight)
		}
		if err := t.b.Agent.Keys(keys...); err != nil {
			t.Fatalf("slider keys: %v", err)
		}
		app.Click("set-overlay-show-time")
		app.Click("settings-save")
		t.Eventually(5*time.Second, "saved", func() (bool, string) { return app.Has("settings-status"), app.Text("settings-error") })
		s, _ := app.REST.Settings()
		o := sub(s, "overlay")
		t.Check(o["size"] == float64(240) && o["show_time"] == false, "overlay settings %v", o)
		app.Click("nav-timer")
		t.Eventually(5*time.Second, "timer view", func() (bool, string) { return app.Has("btn-focus"), "" })
		app.Click("btn-focus")
		app.WaitMode("overlay", 8*time.Second)
		t.ExpectOverlayFrame(app, 240)
		c := t.b.OverlayRect(240)
		t.Eventually(5*time.Second, "circle of 240", func() (bool, string) {
			box := t.circleAround(app, c.CX(), 240)
			return box.N > 1000 && abs32(box.X1-box.X0+1-c.W) <= 8 && abs32(box.Y1+1-c.Bottom()) <= 6, fmt.Sprintf("%+v want %v", box, c)
		})
		t.Check(!app.Has("overlay-digits"), "digits shown although switched off")
	})

	register("restore.paused-survives", "A parked pomodoro survives a restart; Resume continues the same session", func(t *T) {
		app := t.Launch(AppOpts{})
		st := t.StartedFocus(app, "До перезапуска")
		if _, err := app.REST.Pause(); err != nil {
			t.Fatalf("pause: %v", err)
		}
		app.Kill()
		app = t.Launch(AppOpts{Keep: true})
		t.Check(app.State().Phase == "idle", "phase after restart %s", app.State().Phase)
		s, ok := app.SessionByID(st.Session())
		t.Check(ok && s.EndedAt == nil, "parked session closed by the restart: %+v", s)
		t.Eventually(5*time.Second, "continue button", func() (bool, string) {
			txt := app.Text("btn-focus")
			return strings.Contains(txt, "Продолжить"), txt
		})
		app.Click("btn-focus")
		res := app.WaitState(6*time.Second, "resumed", func(s State) bool { return s.Phase == "focus" && !s.Paused })
		t.Check(res.Session() == st.Session(), "continue started a new session")
	})

	register("restore.running-interrupted", "A pomodoro running during a crash is closed as interrupted on the next start", func(t *T) {
		app := t.Launch(AppOpts{})
		st := t.StartedFocus(app, "Упадёт")
		t.Sleep(2 * time.Second)
		app.Kill()
		app = t.Launch(AppOpts{Keep: true})
		t.Check(app.State().Phase == "idle", "phase after crash %s", app.State().Phase)
		s, ok := app.SessionByID(st.Session())
		t.Check(ok && s.EndedAt != nil && s.OutcomeValue() == "interrupted", "crashed session %+v outcome %q", s, s.OutcomeValue())
	})

	register("watchdog.ui-freeze", "UI thread hang: dump after 15 s, restart after 60 s, back to the overlay with the same pomodoro without stealing focus", func(t *T) {
		app := t.Launch(AppOpts{})
		bg := t.Spawn("notepad", "Заметки — фон", Rect{X: 40, Y: 600, W: 500, H: 380})
		bg.Focus()
		st := t.StartedFocus(app, "Зависание")
		t.ExpectOverlayFrame(app, 180)
		old := app.Pid
		if err := t.b.Agent.Thread(old, mainClass, false); err != nil {
			t.Fatalf("suspend ui thread: %v", err)
		}
		frozen := time.Now()
		t.Eventually(40*time.Second, "hang snapshot", func() (bool, string) {
			return len(t.hangFiles(app)) >= 1, ""
		})
		t.Metric("snapshot_seconds", time.Since(frozen).Seconds())
		pid := t.FindApp(old)
		t.Metric("restart_seconds", time.Since(frozen).Seconds())
		t.Logf("restarted as pid %d after %.0fs, hang files %v", pid, time.Since(frozen).Seconds(), t.hangFiles(app))
		app.Adopt(pid)
		after := app.State()
		t.Check(after.Session() == st.Session() && after.Phase == "focus", "after restart: %+v", after)
		app.WaitMode("overlay", 15*time.Second)
		t.ExpectOverlayFrame(app, 180)
		t.expectCircleAtTop(app, 180)
		t.Check(int(t.Foreground().Pid) == bg.Pid, "restarted app took the focus: %+v", t.Foreground())
		t.Eventually(30*time.Second, "old process gone", func() (bool, string) {
			procs, _ := t.b.Agent.Processes()
			for _, p := range procs {
				if p.Pid == old {
					return false, "alive"
				}
			}
			return true, ""
		})
	})

	register("watchdog.page-silent", "The page stops answering pings: reload after 75 s in the same process", func(t *T) {
		app := t.Launch(AppOpts{})
		if err := app.CDP.Eval(`(() => { window.runtime.EventsOff("app:ping"); window.__marker = 1; return true; })()`, nil); err != nil {
			t.Fatalf("silence pings: %v", err)
		}
		silenced := time.Now()
		t.Eventually(110*time.Second, "page reloaded", func() (bool, string) {
			var m any
			err := app.CDP.Eval(`window.__marker === 1`, &m)
			if err != nil {
				app.Reconnect()
				return false, err.Error()
			}
			return m == false, fmt.Sprint(m)
		})
		took := time.Since(silenced)
		t.Metric("reload_seconds", took.Seconds())
		t.Check(took >= 60*time.Second, "reloaded after only %.0fs", took.Seconds())
		app.Reconnect()
		t.Eventually(20*time.Second, "timer screen after reload", func() (bool, string) { return app.Has("phase-title"), "" })
		t.Holds(20*time.Second, "same process answers after the reload", func() (bool, string) {
			procs, _ := t.b.Agent.Processes()
			for _, p := range procs {
				if p.Pid == app.Pid {
					return app.REST.Healthy(), ""
				}
			}
			return false, "app process gone"
		})
	})
}
