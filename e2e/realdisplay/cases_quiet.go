//go:build windows

package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	trayWindowClass = "PomodoroTray"
	taskbarClass    = "Shell_TrayWnd"
	wmCommand       = 0x0111
	wmTrayCallback  = 0x8001
	wmLButtonUp     = 0x0202
	trayPlaque      = 103
	trayPomodoros   = 104
	trayExit        = 105
)

func (a *App) nothingOnScreen(d time.Duration, what string, act func()) {
	t := a.t
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if act != nil {
			act()
		}
		w, ok := a.Window()
		st, err := a.REST.State()
		if ok && w.Visible {
			t.Errorf("%s: a window appeared: %+v", what, w)
			return
		}
		if err == nil && st.SessionID != nil {
			t.Errorf("%s: a session started: phase %s title %q", what, st.Phase, st.Title())
			return
		}
		time.Sleep(700 * time.Millisecond)
	}
}

func (a *App) mainStays(d time.Duration, what string, act func()) {
	t := a.t
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if act != nil {
			act()
		}
		w, ok := a.Window()
		if !ok || !w.Visible || w.Iconic || w.W < t.b.px(600) {
			t.Errorf("%s: the open window was taken away: %+v", what, w)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (a *App) mainInFront(what string) {
	a.WaitMode("main", 5*time.Second)
	a.t.Eventually(5*time.Second, what, func() (bool, string) {
		w, ok := a.Window()
		fg := a.t.Foreground()
		return ok && w.Visible && !w.Iconic && !w.Topmost && w.W >= a.t.b.px(600) && int(fg.Pid) == a.Pid, fmt.Sprintf("window %+v foreground %d", w, fg.Pid)
	})
}

func (a *App) openCard() {
	t := a.t
	x, y := t.b.circleCentre(180)
	if err := t.b.Agent.Move(x, y, 8, 300); err != nil {
		t.Fatalf("hover: %v", err)
	}
	t.Eventually(5*time.Second, "card with the buttons", func() (bool, string) { return a.Has("overlay-open") && a.Has("overlay-off"), "" })
	t.Sleep(400 * time.Millisecond)
}

func (a *App) trayCommand(id int) {
	if err := a.t.b.Agent.Post(a.Pid, trayWindowClass, wmCommand, uint64(id), 0); err != nil {
		a.t.Fatalf("tray command %d: %v", id, err)
	}
}

func (a *App) activitySetting(name string) any {
	s, err := a.REST.Settings()
	if err != nil {
		return err
	}
	return sub(s, "activity")[name]
}

func init() {
	register("quiet.only-collects", "Tracking on, automatic pomodoros and breaks off: an hour-like mix of work, games, news, system windows and absence shows nothing, starts nothing and is still recorded", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, false, false)})
		steps := []struct {
			app, title string
			work       time.Duration
			idle       time.Duration
		}{
			{"code", "main.go — pomodoro — Visual Studio Code", 80 * time.Second, 0},
			{"steam", "Steam", 25 * time.Second, 0},
			{"searchhost", "Поиск", 15 * time.Second, 0},
			{"chrome", "Lenta.ru — новости дня — Google Chrome", 25 * time.Second, 0},
			{"lockapp", "Экран блокировки Windows по умолчанию", 10 * time.Second, 0},
			{"code", "main.go — pomodoro — Visual Studio Code", 10 * time.Second, 45 * time.Second},
		}
		var prev *FakeWin
		for _, s := range steps {
			w := t.Spawn(s.app, s.title, workArea)
			if prev != nil {
				prev.Close()
			}
			w.Focus()
			app.nothingOnScreen(s.work, s.app, func() { w.Type(2) })
			if s.idle > 0 {
				app.nothingOnScreen(s.idle, s.app+" without input", nil)
			}
			prev = w
		}
		t.Eventually(10*time.Second, "the time is in the report", func() (bool, string) {
			r, err := app.REST.Report()
			return err == nil && r.Totals.Useful >= 60 && r.Totals.Rest >= 30, fmt.Sprintf("%+v %v", r.Totals, err)
		})
		t.Check(len(app.Sessions()) == 0, "sessions without a request: %+v", app.Sessions())
	})

	register("quiet.system-windows", "System windows and a short glance at an editor start nothing and show nothing even with the automatic pomodoros on", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.nothingOnScreen(20*time.Second, "a glance at the editor", func() { code.Type(2) })
		for _, s := range []struct{ app, title string }{{"searchhost", "Поиск"}, {"lockapp", "Экран блокировки Windows по умолчанию"}} {
			w := t.Spawn(s.app, s.title, workArea)
			w.Focus()
			app.nothingOnScreen(40*time.Second, s.app, func() { w.Type(2) })
			w.Close()
		}
		app.nothingOnScreen(50*time.Second, "nobody at the keyboard", nil)
		t.Check(len(app.Sessions()) == 0, "sessions: %+v", app.Sessions())
	})

	register("quiet.outside-day", "Outside the hours of the day no pomodoro starts by itself", func(t *T) {
		now := time.Now()
		minute := now.Hour()*60 + now.Minute()
		start, end := 0, 30
		if minute < 60 {
			start, end = 1380, 1440
		}
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: combine(withActivity(true, true, true), func(s Settings) {
			s["day_start_minutes"], s["day_end_minutes"] = start, end
		})})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.nothingOnScreen(90*time.Second, "work at night", func() { code.Type(2) })
	})

	register("quiet.open-window-stays", "The open main window is never taken away by automatic events; a closed or covered one gives way to the circle", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: combine(withActivity(true, true, true), withPlaque(true))})
		steam := t.Spawn("steam", "Steam", workArea)
		steam.Focus()
		app.mainStays(25*time.Second, "rest", func() { steam.Type(2) })
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		steam.Close()
		code.Focus()
		app.WaitAutoFocus(code, autoFocusWait)
		app.mainStays(10*time.Second, "an automatic pomodoro", func() { code.Type(2) })
		app.Click("btn-close")
		app.WaitMode("overlay", 5*time.Second)
		t.expectCircleAtTop(app, 180)
		app.ToMain()
		app.mainStays(10*time.Second, "after the return from the circle", nil)
		full := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", t.b.Screen, "-popup")
		full.Focus()
		app.WaitMode("overlay", 10*time.Second)
		t.KeepsForeground(full.Pid, 2*time.Second, "the covering window keeps the focus")
	})

	register("quiet.pill-buttons", "The rest pill opens the app and can be switched off from itself; switched off it never comes back by itself", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: combine(withActivity(true, false, false), withPlaque(true))})
		steam := t.Spawn("steam", "Steam", workArea)
		steam.Focus()
		steam.WorkUntil(40*time.Second, func() bool { return app.Mode() == "rest" })
		app.WaitMode("rest", 5*time.Second)
		app.Click("rest-open")
		app.mainInFront("the app opens from the pill")
		app.mainStays(12*time.Second, "opened during the rest", nil)
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "the plaque switch", func() (bool, string) {
			v := app.Attr("set-activity-plaque", "data-checked")
			return v == "true", v
		})
		app.Click("btn-close")
		app.WaitMode("rest", 10*time.Second)
		steam.Focus()
		app.Click("rest-hide")
		app.waitHidden(5 * time.Second)
		t.Check(app.activitySetting("plaque") == false, "plaque setting %v", app.activitySetting("plaque"))
		steam.Focus()
		app.nothingOnScreen(30*time.Second, "rest with the plaque off", func() { steam.Type(2) })
		app.LaunchAgain()
		app.mainInFront("the app opens again")
		t.Eventually(5*time.Second, "the switch is off", func() (bool, string) {
			if !app.Has("set-activity-plaque") {
				app.Click("nav-settings")
			}
			v := app.Attr("set-activity-plaque", "data-checked")
			return v == "false", v
		})
	})

	register("quiet.circle-buttons", "The circle opens the app and switches the pomodoros off", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.WaitAutoFocus(code, autoFocusWait)
		app.WaitMode("overlay", 8*time.Second)
		app.openCard()
		app.Click("overlay-open")
		app.mainInFront("the app opens from the circle")
		app.mainStays(10*time.Second, "opened from the circle", nil)
		app.Click("btn-close")
		app.WaitMode("overlay", 5*time.Second)
		t.Sleep(time.Second)
		app.openCard()
		app.Click("overlay-off")
		app.waitQuestion("close")
		app.mainInFront("the question is in front")
		app.Click("close-turn-off")
		app.waitHidden(5 * time.Second)
		code.Focus()
		app.nothingOnScreen(80*time.Second, "work with the pomodoros off", func() { code.Type(2) })
	})

	register("quiet.tray", "The tray icon opens the app, switches the plaque and the pomodoros and ends the app", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: combine(withActivity(true, false, false), withPlaque(true))})
		bar := t.Spawn("explorer", "taskbar", Rect{X: 0, Y: t.b.Screen.H - 50, W: t.b.Screen.W, H: 50}, "-class", taskbarClass, "-popup", "-activate=false")
		title := func() string {
			list, _ := t.b.Agent.Windows(fmt.Sprint(bar.Pid))
			for _, w := range list {
				if w.Class == taskbarClass {
					return w.Title
				}
			}
			return ""
		}
		t.Eventually(15*time.Second, "icon in the taskbar", func() (bool, string) {
			s := title()
			return strings.Contains(s, "icon=true") && strings.Contains(s, "tip=Pomodoro"), s
		})
		if err := t.b.Agent.Post(app.Pid, trayWindowClass, wmTrayCallback, 1, wmLButtonUp); err != nil {
			t.Fatalf("click the icon: %v", err)
		}
		app.mainInFront("a click on the icon opens the app")
		app.CloseMain()
		steam := t.Spawn("steam", "Steam", workArea)
		steam.Focus()
		steam.WorkUntil(40*time.Second, func() bool { return app.Mode() == "rest" })
		app.WaitMode("rest", 5*time.Second)
		app.trayCommand(trayPlaque)
		app.waitHidden(5 * time.Second)
		t.Check(app.activitySetting("plaque") == false, "plaque setting %v", app.activitySetting("plaque"))
		t.StartedFocus(app, "Из области уведомлений")
		app.trayCommand(trayPomodoros)
		app.waitHidden(5 * time.Second)
		app.WaitState(5*time.Second, "no pomodoro", func(s State) bool { return s.SessionID == nil })
		app.trayCommand(trayExit)
		t.Eventually(15*time.Second, "process gone", func() (bool, string) { return !t.alive(app.Pid), "" })
		t.Eventually(5*time.Second, "the icon is removed", func() (bool, string) {
			s := title()
			return s == "tray empty", s
		})
	})

	asleep := func(autoBreak bool, phase string) func(t *T) {
		return func(t *T) {
			app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, autoBreak)})
			code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
			code.Focus()
			before := app.WaitAutoFocus(code, autoFocusWait)
			if err := t.b.Agent.Suspend(app.Pid, false); err != nil {
				t.Fatalf("suspend: %v", err)
			}
			t.Sleep(150 * time.Second)
			if err := t.b.Agent.Suspend(app.Pid, true); err != nil {
				t.Fatalf("resume: %v", err)
			}
			t.Eventually(20*time.Second, "answers after the sleep", func() (bool, string) { return app.REST.Healthy(), "" })
			t.Sleep(5 * time.Second)
			t.Check(t.alive(app.Pid), "the app was restarted after the sleep")
			st := app.State()
			t.Check(st.CompletedToday == 0, "the pomodoro finished during the sleep: %+v", st)
			t.Check(st.Phase == phase && (phase == "short_break" || st.Paused), "after the sleep: phase %s paused %v", st.Phase, st.Paused)
			after := app.WaitAutoFocus(code, 40*time.Second)
			t.Check(after.Session() == before.Session(), "another pomodoro after the sleep")
			passed := t.Elapsed(after) - t.Elapsed(before)
			t.Check(passed >= 0 && passed < 45, "%d s of the sleep counted", passed)
		}
	}
	register("quiet.sleep", "The laptop sleeps during a pomodoro: the sleep is a break since the last input, the same pomodoro goes on after the return", asleep(true, "short_break"))
	register("quiet.sleep-no-breaks", "The laptop sleeps during a pomodoro with the automatic breaks off: the pomodoro waits on pause and goes on after the return", asleep(false, "focus"))

	register("settings.apply-at-once", "Settings are saved the moment they change, also with a dead network, when the window closes right after typing, and after a kill", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		t.b.Hub.Link.Freeze()
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "settings view", func() (bool, string) { return app.Has("set-activity-autofocus"), "" })
		app.Click("set-activity-autofocus")
		app.SettingsBecome("no automatic pomodoros", func(s Settings) bool { return sub(s, "activity")["auto_focus"] == false })
		app.Click("set-activity-autobreak")
		app.SettingsBecome("no automatic breaks", func(s Settings) bool { return sub(s, "activity")["auto_break"] == false })
		t.Eventually(3*time.Second, "the note about collecting only", func() (bool, string) {
			return app.Has("only-collects") && app.Attr("set-activity-plaque", "data-checked") == "false", ""
		})
		app.Click("set-focus")
		app.SelectAll()
		app.TypeText("33")
		app.CloseMain()
		app.SettingsBecome("focus length", func(s Settings) bool { return s["focus_duration_seconds"] == float64(1980) })
		app.Kill()
		app = t.Launch(AppOpts{Tasks: true, Keep: true, AsIs: true})
		s, err := app.REST.Settings()
		a := sub(s, "activity")
		t.Check(err == nil && s["focus_duration_seconds"] == float64(1980) && a["auto_focus"] == false && a["auto_break"] == false && a["track"] == true, "after a kill: %v", s)
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		app.CloseMain()
		code.Focus()
		app.nothingOnScreen(80*time.Second, "work with the switches off", func() { code.Type(2) })
	})

	register("hub.dead-at-start", "The network is dead from the start: everything works at once on the local database, and what was collected reaches the server when the network is back", func(t *T) {
		t.b.Hub.Link.Freeze()
		began := time.Now()
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		t.Metric("ready_seconds", time.Since(began).Seconds())
		t.Check(time.Since(began) < 20*time.Second, "ready after %.1fs", time.Since(began).Seconds())
		app.Click("btn-focus")
		st := app.WaitState(2*time.Second, "focus at once", func(s State) bool { return s.Phase == "focus" })
		app.WaitMode("overlay", 5*time.Second)
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		code.WorkFor(40 * time.Second)
		r, err := app.REST.Report()
		t.Check(err == nil && r.Totals.Useful >= 25, "report without the network: %+v %v", r.Totals, err)
		app.ToMain()
		app.Click("nav-settings")
		t.Eventually(60*time.Second, "the lost link is shown", func() (bool, string) {
			s := app.Text("sync-state")
			return strings.Contains(s, "Нет связи"), s
		})
		t.b.Hub.Link.Mend()
		name := t.hubDatabase(true, "")
		t.Eventually(90*time.Second, "the session and the activity reach the server", func() (bool, string) {
			sessions, err1 := t.b.Hub.Count(name, `SELECT count(*) FROM sessions WHERE id = ?`, st.Session())
			segments, err2 := t.b.Hub.Count(name, `SELECT count(*) FROM activity_segments WHERE kind = 'useful'`)
			return sessions == 1 && segments > 0, fmt.Sprintf("%d sessions, %d segments, %v %v", sessions, segments, err1, err2)
		})
		t.Eventually(15*time.Second, "the link is shown as restored", func() (bool, string) {
			s := app.Text("sync-state")
			return strings.Contains(s, "Обмен с сервером"), s
		})
	})

	register("hub.breaks", "The connection breaks every two seconds: the app answers at once all the time, and everything reaches the server", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		worst := time.Duration(0)
		nextBreak := time.Now()
		end := time.Now().Add(90 * time.Second)
		for time.Now().Before(end) {
			if time.Now().After(nextBreak) {
				t.b.Hub.Link.Break()
				nextBreak = time.Now().Add(2 * time.Second)
			}
			code.Type(2)
			asked := time.Now()
			if _, err := app.REST.State(); err != nil {
				t.Errorf("state: %v", err)
				return
			}
			worst = max(worst, time.Since(asked))
			time.Sleep(300 * time.Millisecond)
		}
		t.Metric("worst_answer_ms", float64(worst.Milliseconds()))
		t.Check(worst < time.Second, "an answer took %s", worst)
		st := app.State()
		t.Check(st.Phase == "focus", "no automatic pomodoro: %s", st.Phase)
		name := t.hubDatabase(true, "")
		t.Eventually(60*time.Second, "everything on the server", func() (bool, string) {
			sessions, err := t.b.Hub.Count(name, `SELECT count(*) FROM sessions WHERE id = ?`, st.Session())
			segments, _ := t.b.Hub.Count(name, `SELECT count(*) FROM activity_segments`)
			return sessions == 1 && segments > 0, fmt.Sprintf("%d sessions %d segments %v", sessions, segments, err)
		})
	})

	register("hub.takeover", "The first start on an existing server database: settings, sessions and activity of the past days come to the local database and are not overwritten by the defaults", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, AsIs: true, HubFrom: hubLive})
		name := t.hubDatabase(true, "")
		began := time.Now()
		focus, err := t.b.Hub.Count(name, `SELECT focus_duration_seconds FROM settings WHERE id = 1`)
		if err != nil {
			t.Fatalf("server settings: %v", err)
		}
		blocks, _ := t.b.Hub.Count(name, `SELECT jsonb_array_length(day_blocks::jsonb) FROM settings WHERE id = 1`)
		day, _ := t.b.Hub.Count(name, `SELECT day_end_minutes - day_start_minutes FROM settings WHERE id = 1`)
		track, _ := t.b.Hub.Count(name, `SELECT (activity->>'track')::boolean::int * 4 + (activity->>'auto_focus')::boolean::int * 2 + (activity->>'auto_break')::boolean::int FROM settings WHERE id = 1`)
		flag := func(v any) int {
			if v == true {
				return 1
			}
			return 0
		}
		t.Eventually(60*time.Second, "settings of the server", func() (bool, string) {
			s, err := app.REST.Settings()
			if err != nil {
				return false, err.Error()
			}
			a := sub(s, "activity")
			list, _ := s["day_blocks"].([]any)
			from, _ := s["day_start_minutes"].(float64)
			to, _ := s["day_end_minutes"].(float64)
			got := flag(a["track"])*4 + flag(a["auto_focus"])*2 + flag(a["auto_break"])
			return s["focus_duration_seconds"] == float64(focus) && len(list) == blocks && int(to-from) == day && got == track,
				fmt.Sprintf("%v, server: focus %d blocks %d day %d activity %d", s, focus, blocks, day, track)
		})
		t.Metric("settings_seconds", time.Since(began).Seconds())
		want, _ := t.b.Hub.Count(name, `SELECT count(DISTINCT (started_at AT TIME ZONE 'Asia/Qyzylorda')::date) FROM activity_segments`)
		t.Eventually(120*time.Second, "activity of the past days", func() (bool, string) {
			days := 0
			for back := 0; back < 14; back++ {
				r, err := app.REST.ReportOf(time.Now().AddDate(0, 0, -back).Format("2006-01-02"))
				if err == nil && r.Segments > 0 {
					days++
				}
			}
			return days > 0 && days >= min(want, 3), fmt.Sprintf("%d days of %d", days, want)
		})
		t.Metric("history_seconds", time.Since(began).Seconds())
		again, _ := t.b.Hub.Count(name, `SELECT focus_duration_seconds FROM settings WHERE id = 1`)
		t.Check(again == focus, "the server settings were overwritten: %d -> %d", focus, again)
	})
}
