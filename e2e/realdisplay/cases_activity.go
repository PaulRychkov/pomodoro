//go:build windows

package main

import (
	"fmt"
	"strings"
	"time"
)

const autoFocusWait = 110 * time.Second

var workArea = Rect{X: 60, Y: 380, W: 900, H: 600}

func (a *App) Status() ActivityStatus {
	st, err := a.REST.ActivityStatus()
	if err != nil {
		a.t.Logf("activity status: %v", err)
	}
	return st
}

func (a *App) WaitActivity(timeout time.Duration, what string, w *FakeWin, cond func(ActivityStatus) bool) ActivityStatus {
	var st ActivityStatus
	end := time.Now().Add(timeout)
	for {
		st = a.Status()
		if cond(st) {
			return st
		}
		if time.Now().After(end) {
			a.t.Errorf("timed out waiting for %s: kind=%s category=%s activity=%q app=%s title=%q idle=%d", what, st.Kind, st.Category, st.Activity, st.App, st.Title, st.IdleSeconds)
			return st
		}
		if w != nil {
			w.Type(2)
		}
		time.Sleep(700 * time.Millisecond)
	}
}

func (a *App) WaitAutoFocus(w *FakeWin, timeout time.Duration) State {
	t := a.t
	var st State
	started := w.WorkUntil(timeout, func() bool {
		s, err := a.REST.State()
		st = s
		return err == nil && s.Phase == "focus" && s.SessionID != nil && !s.Paused
	})
	if !started {
		t.Fatalf("no auto-started focus after %s of work in %s: phase=%s session=%s", timeout, w.App, st.Phase, st.Session())
	}
	return st
}

func (t *T) quiet(d time.Duration) time.Time {
	last := time.Now()
	time.Sleep(d)
	return last
}

func init() {
	register("activity.settings-toggles", "Activity toggles in settings persist after real clicks", func(t *T) {
		app := t.Launch(AppOpts{Settings: withActivity(false, false, false)})
		app.Click("nav-settings")
		t.Eventually(5*time.Second, "settings view", func() (bool, string) { return app.Has("activity-section"), "" })
		for _, id := range []string{"set-activity-track", "set-activity-autofocus", "set-activity-autobreak"} {
			before := app.Attr(id, "data-checked")
			app.Click(id)
			t.Eventually(3*time.Second, id+" toggled", func() (bool, string) {
				v := app.Attr(id, "data-checked")
				return v != before, v
			})
		}
		app.SettingsBecome("activity switches", func(s Settings) bool {
			a := sub(s, "activity")
			return a["track"] == true && a["auto_focus"] == true && a["auto_break"] == true
		})
		app.Click("nav-timer")
		t.Eventually(5*time.Second, "timer view", func() (bool, string) { return app.Has("btn-focus"), "" })
	})

	register("activity.classify", "Rule-based window classification: code, news, messenger, mail, game, remote desktop; Explorer continues work; report and the Now line", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, false, false)})
		type step struct {
			app, title  string
			extra       []string
			kind, categ string
		}
		steps := []step{
			{"code", "main.go — pomodoro — Visual Studio Code", nil, "useful", "programming"},
			{"explorer", "Загрузки", nil, "useful", "programming"},
			{"chrome", "Lenta.ru — новости дня — Google Chrome", nil, "rest", "news"},
			{"telegram", "Telegram", nil, "unplanned", "messaging"},
			{"outlook", "Входящие - pavel@example.com - Outlook", nil, "unplanned", "mail"},
			{"steam", "Steam", nil, "rest", "games"},
			{"mstsc", "pc - Подключение к удалённому рабочему столу", []string{"-class", "TscShellContainerClass"}, "remote", "work"},
		}
		var prev *FakeWin
		for _, s := range steps {
			w := t.Spawn(s.app, s.title, workArea, s.extra...)
			if prev != nil {
				prev.Close()
			}
			w.Focus()
			st := app.WaitActivity(15*time.Second, s.app+" verdict", w, func(a ActivityStatus) bool {
				return a.Kind == s.kind && a.Category == s.categ
			})
			t.Logf("%s: kind=%s category=%s activity=%q summary=%q detector=%s", s.app, st.Kind, st.Category, st.Activity, st.Summary, st.Detector)
			w.WorkFor(3 * time.Second)
			prev = w
		}
		t.Eventually(70*time.Second, "report totals", func() (bool, string) {
			r, err := app.REST.Report()
			if err != nil {
				return false, err.Error()
			}
			return r.Totals.Useful > 0 && r.Totals.Unplanned > 0 && r.Totals.Rest > 0 && r.Totals.Remote > 0, fmt.Sprintf("%+v", r.Totals)
		})
		t.Eventually(70*time.Second, "activity block on the main screen", func() (bool, string) {
			now := app.Text("activity-now")
			useful := app.Text("total-useful")
			n, _ := app.CDP.Count(`[data-testid="activity-list"] li`)
			return now != "" && strings.Contains(useful, "Полезное") && n > 0, fmt.Sprintf("now %q useful %q items %d", now, useful, n)
		})
	})

	register("activity.autostart-tree", "Focus auto-starts after a minute of useful work, bound to a task tree node, and the minute counts; overlay appears without stealing focus", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		began := time.Now()
		st := app.WaitAutoFocus(code, autoFocusWait)
		took := time.Since(began)
		t.Metric("autostart_seconds", took.Seconds())
		t.Check(took >= 55*time.Second && took <= 85*time.Second, "auto-start after %.1fs, want about a minute", took.Seconds())
		t.Check(t.Elapsed(st) >= 45 && t.Elapsed(st) <= 75, "%d s of the pomodoro have passed at the start, want the minute of work", t.Elapsed(st))
		t.Check(st.Title() == "ИИ", "auto-started pomodoro title %q, want the tree node ИИ", st.Title())
		app.WaitMode("overlay", 8*time.Second)
		t.expectCircleAtTop(app, 180)
		code.Type(4)
		t.KeepsForeground(code.Pid, 3*time.Second, "editor keeps the focus when the overlay appears")
	})

	register("activity.autostart-no-tree", "Auto-start without the task tree: the pomodoro is named after the activity", func(t *T) {
		app := t.Launch(AppOpts{Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		st := app.WaitAutoFocus(code, autoFocusWait)
		t.Check(st.Title() == "Программирование", "title %q, want Программирование", st.Title())
		app.WaitMode("overlay", 8*time.Second)
		t.KeepsForeground(code.Pid, 3*time.Second, "editor keeps the focus")
	})

	register("activity.no-input-no-start", "No human input, no auto-start, even when the screen changes", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		t.Eventually(60*time.Second, "35 s without input", func() (bool, string) {
			st := app.Status()
			return st.IdleSeconds >= 35, fmt.Sprint(st.IdleSeconds)
		})
		code := t.Spawn("code", "agent.go — pomodoro — Visual Studio Code", workArea, "-animate", "700")
		t.Holds(40*time.Second, "no pomodoro without input", func() (bool, string) {
			st, err := app.REST.State()
			return err == nil && st.SessionID == nil, fmt.Sprintf("phase %s session %s", st.Phase, st.Session())
		})
		st := app.Status()
		t.Check(st.Kind == "idle", "kind %s with nobody at the keyboard", st.Kind)
		code.Close()
	})

	register("activity.one-pomodoro-retitle", "One pomodoro for different useful activities, named after the dominant one", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		st := app.WaitAutoFocus(code, autoFocusWait)
		id := st.Session()
		t.Check(st.Title() == "ИИ", "first title %q", st.Title())
		code.WorkFor(5 * time.Second)
		rdp := t.Spawn("mstsc", "pc - Подключение к удалённому рабочему столу", workArea, "-class", "TscShellContainerClass")
		code.Close()
		rdp.Focus()
		ok := rdp.WorkUntil(150*time.Second, func() bool {
			s, err := app.REST.State()
			if err != nil || s.Session() != id {
				return err == nil && s.Session() != id
			}
			return s.Title() == "Работа"
		})
		final := app.State()
		t.Check(final.Session() == id, "remote work started another pomodoro: %s -> %s", id, final.Session())
		t.Check(ok && final.Title() == "Работа", "pomodoro not renamed after remote work took over: %q", final.Title())
		sa, err := app.REST.SessionActivity(id)
		if t.Check(err == nil, "session activity: %v", err) {
			names := []string{}
			for _, a := range sa.Activities {
				names = append(names, fmt.Sprintf("%s/%s=%ds", a.Activity, a.Kind, a.Seconds))
			}
			t.Check(len(sa.Activities) >= 2, "pomodoro activities %v", names)
			t.Logf("activities %v", names)
		}
		t.Eventually(20*time.Second, "painted sectors", func() (bool, string) {
			n, _ := app.CDP.Count(`[data-testid="spent-sectors"] path`)
			return n >= 2, fmt.Sprint(n)
		})
	})

	register("activity.idle-break-backdated", "30 s without input: a backdated break; input during the break continues the same pomodoro; a new absence continues the same break", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		focus := app.WaitAutoFocus(code, autoFocusWait)
		code.WorkFor(4 * time.Second)
		last := t.quiet(0)
		brk := app.WaitState(50*time.Second, "break after 30 s without input", func(s State) bool { return s.Break() })
		waited := time.Since(last)
		t.Check(waited >= 28*time.Second, "break came after %.1fs of silence", waited.Seconds())
		t.Check(brk.ResumesFocus, "break does not offer to continue the pomodoro")
		b, ok := app.SessionByID(brk.Session())
		if t.Check(ok, "break session missing") {
			at, err := time.Parse(time.RFC3339Nano, b.StartedAt)
			t.Check(err == nil && absDur(at.Sub(last)) <= 5*time.Second, "break starts at %s, last input at %s", b.StartedAt, last.Format(time.RFC3339Nano))
		}
		f, _ := app.SessionByID(focus.Session())
		t.Check(f.EndedAt == nil, "interrupted pomodoro was closed")
		resumed := app.WaitAutoFocus(code, 30*time.Second)
		t.Check(resumed.Session() == focus.Session(), "input in the break started another pomodoro: %s -> %s", focus.Session(), resumed.Session())
		code.WorkFor(3 * time.Second)
		t.quiet(0)
		again := app.WaitState(50*time.Second, "second break", func(s State) bool { return s.Break() })
		t.Check(again.Session() == brk.Session(), "second absence opened a new break: %s -> %s", brk.Session(), again.Session())
		breaks := 0
		for _, s := range app.Sessions() {
			if s.Kind == "break" {
				breaks++
			}
		}
		t.Check(breaks == 1, "%d break sessions, want 1", breaks)
	})

	register("activity.work-through-break", "Work going on when the break starts undoes the break: no break stays and the next pomodoro starts where the break did", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: combine(withActivity(true, true, true), shortDay(60), func(s Settings) { s["auto_start_break"] = true })})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		first := app.WaitAutoFocus(code, autoFocusWait)
		var next State
		sawBreak := false
		ok := code.WorkUntil(150*time.Second, func() bool {
			s, err := app.REST.State()
			if err != nil {
				return false
			}
			if s.Break() {
				sawBreak = true
			}
			if s.Phase == "focus" && s.Session() != first.Session() {
				next = s
				return true
			}
			return false
		})
		if !t.Check(ok, "no next pomodoro while the work went on (break seen %v)", sawBreak) {
			return
		}
		f, _ := app.SessionByID(first.Session())
		n, _ := app.SessionByID(next.Session())
		if t.Check(f.EndedAt != nil, "the first pomodoro did not end") {
			end, err1 := time.Parse(time.RFC3339Nano, *f.EndedAt)
			start, err2 := time.Parse(time.RFC3339Nano, n.StartedAt)
			t.Check(err1 == nil && err2 == nil && absDur(start.Sub(end)) <= 3*time.Second,
				"the next pomodoro starts at %s, the first ended at %s", n.StartedAt, *f.EndedAt)
		}
		breaks := 0
		for _, s := range app.Sessions() {
			if s.Kind == "break" {
				breaks++
			}
		}
		t.Check(breaks == 0, "%d break sessions stay after the work went through the break", breaks)
	})

	register("activity.technical-input-ignored", "Lone technical mouse signals without a human do not hold the pomodoro: the idle break starts and they do not end it", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		rdp := t.Spawn("mstsc", "pc - Подключение к удалённому рабочему столу", workArea, "-class", "TscShellContainerClass")
		rdp.Focus()
		focus := app.WaitAutoFocus(rdp, autoFocusWait)
		rdp.WorkFor(3 * time.Second)
		last := t.quiet(0)
		x, y := workArea.X+workArea.W/2, workArea.Y+workArea.H/2
		nudges := 0
		nextNudge := time.Now().Add(8 * time.Second)
		nudge := func() {
			if time.Now().Before(nextNudge) {
				return
			}
			nudges++
			_ = t.b.Agent.Move(x+int32(nudges%2), y, 1, 0)
			nextNudge = time.Now().Add(12 * time.Second)
		}
		brk := app.WaitState(60*time.Second, "break while only technical nudges arrive", func(s State) bool {
			nudge()
			return s.Break()
		})
		waited := time.Since(last)
		t.Check(waited >= 28*time.Second, "break came %.1fs after the last human input, nudges %d", waited.Seconds(), nudges)
		t.Check(brk.ResumesFocus, "break does not offer to continue the pomodoro")
		end := time.Now().Add(45 * time.Second)
		for time.Now().Before(end) {
			nudge()
			s, err := app.REST.State()
			if err == nil && !s.Break() {
				t.Errorf("a technical nudge ended the break: phase=%s session=%s", s.Phase, s.Session())
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Metric("technical_nudges", float64(nudges))
		resumed := app.WaitAutoFocus(rdp, 30*time.Second)
		t.Check(resumed.Session() == focus.Session(), "real work after the break started another pomodoro: %s -> %s", focus.Session(), resumed.Session())
	})

	register("activity.rest-pill", "Rest pauses focus and shows the rest pill without stealing focus; useful work resumes", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		steam := t.Spawn("steam", "Steam", workArea)
		steam.Focus()
		st := t.StartedFocus(app, "Работа")
		app.WaitState(40*time.Second, "focus paused by rest", func(s State) bool {
			steam.Type(2)
			return s.Paused
		})
		app.WaitMode("rest", 8*time.Second)
		t.Eventually(5*time.Second, "rest pill window", func() (bool, string) {
			w, ok := app.Window()
			wantW, wantH := t.b.px(164), t.b.px(24)
			x := t.b.Screen.X + (t.b.Screen.W-wantW)/2
			return ok && w.Visible && w.Topmost && w.W == wantW && w.H == wantH && abs32(w.X-x) <= 1 && w.Y == t.b.Screen.Y, fmt.Sprintf("%+v", w)
		})
		name := app.Text("rest-name")
		t.Check(name != "", "rest pill without a name")
		t.Logf("rest pill %q %q", name, app.Text("rest-digits"))
		t.KeepsForeground(steam.Pid, 2*time.Second, "game keeps the focus under the rest pill")
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		steam.Close()
		code.Focus()
		res := app.WaitAutoFocus(code, 30*time.Second)
		t.Check(res.Session() == st.Session(), "useful work started another pomodoro instead of resuming")
		app.WaitMode("overlay", 8*time.Second)
	})

	register("activity.manual-pause-kept", "A manual pause is not lifted by the tracker", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		t.StartedFocus(app, "ИИ")
		if _, err := app.REST.Pause(); err != nil {
			t.Fatalf("pause: %v", err)
		}
		code.WorkFor(20 * time.Second)
		st := app.State()
		t.Check(st.Paused && st.Phase == "focus", "manual pause lifted by the tracker: %+v", st)
	})

	register("activity.manual-stop-blocks", "A manual stop blocks auto-start until the activity changes", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.WaitAutoFocus(code, autoFocusWait)
		if _, err := app.REST.Stop(""); err != nil {
			t.Fatalf("stop: %v", err)
		}
		end := time.Now().Add(75 * time.Second)
		for time.Now().Before(end) {
			code.Type(2)
			time.Sleep(800 * time.Millisecond)
			if st, err := app.REST.State(); err == nil && st.SessionID != nil {
				t.Errorf("auto-start %ds after a manual stop on the same activity", int(75-time.Until(end).Seconds()))
				break
			}
		}
		eng := t.Spawn("chrome", "Duolingo — английский — Google Chrome", workArea)
		code.Close()
		eng.Focus()
		st := app.WaitAutoFocus(eng, autoFocusWait)
		t.Check(st.Title() == "Английский", "new activity title %q", st.Title())
	})

	register("activity.utility-continues", "System utilities continue the current work and do not pause the pomodoro", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		st := app.WaitAutoFocus(code, autoFocusWait)
		exp := t.Spawn("explorer", "Проводник", workArea)
		exp.Focus()
		end := time.Now().Add(16 * time.Second)
		for time.Now().Before(end) {
			exp.Type(2)
			time.Sleep(800 * time.Millisecond)
			s, err := app.REST.State()
			if err == nil && (s.Session() != st.Session() || s.Paused || s.Phase != "focus") {
				t.Errorf("explorer interrupted the pomodoro: %+v", s)
				break
			}
		}
		a := app.Status()
		t.Check(a.Kind == "useful", "explorer changed the activity to %s/%s", a.Kind, a.Category)
		t.Check(app.Mode() == "overlay", "mode %s", app.Mode())
	})

	register("activity.unplanned-pill", "Useful work without a tree node shows a pill with its time, starts no pomodoro, is not rest and adds no node; the report keeps its subtype and detail", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		w := t.Spawn("chrome", "Monkeytype — typing test — Google Chrome", workArea)
		w.Focus()
		st := app.WaitActivity(30*time.Second, "unplanned verdict", w, func(a ActivityStatus) bool {
			return a.Kind == "unplanned" && a.Activity == "Слепая печать"
		})
		t.Check(st.Detail == "Тренировка слепой печати: Monkeytype — typing test", "detail %q", st.Detail)
		app.WaitMode("rest", 20*time.Second)
		t.Eventually(5*time.Second, "unplanned pill", func() (bool, string) {
			kind, _ := app.CDP.Attr(tid("rest-pill"), "data-kind")
			name := app.Text("rest-name")
			return kind == "unplanned" && name == "Слепая печать" && app.Text("rest-digits") != "", fmt.Sprintf("kind %q name %q", kind, name)
		})
		t.KeepsForeground(w.Pid, 2*time.Second, "the window keeps the focus under the pill")
		w.WorkFor(40 * time.Second)
		s, err := app.REST.State()
		t.Check(err == nil && s.SessionID == nil, "unplanned work started a session: %+v %v", s, err)
		for _, l := range t.b.Tasks.Log() {
			t.Check(l.Kind != "topic", "a node was created: %+v", l)
		}
		t.Eventually(70*time.Second, "report keeps unplanned time apart from rest", func() (bool, string) {
			r, err := app.REST.Report()
			if err != nil {
				return false, err.Error()
			}
			var entry TimelineEntry
			for _, e := range r.Timeline {
				if e.Kind == "unplanned" {
					entry = e
				}
			}
			ok := r.Totals.Unplanned >= 30 && r.Totals.Rest == 0 && entry.Category == "typing" && len(entry.Details) > 0
			return ok, fmt.Sprintf("totals %+v entry %+v", r.Totals, entry)
		})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		w.Close()
		code.Focus()
		app.WaitAutoFocus(code, autoFocusWait)
		app.WaitMode("overlay", 8*time.Second)
	})

	register("activity.overlay-card", "Circle card: time of this pomodoro and of the day by activity, the Now line, plan advice", func(t *T) {
		app := t.Launch(AppOpts{Tasks: true, Closed: true, Settings: withActivity(true, true, true)})
		code := t.Spawn("code", "main.go — pomodoro — Visual Studio Code", workArea)
		code.Focus()
		app.WaitAutoFocus(code, autoFocusWait)
		code.WorkFor(20 * time.Second)
		x, y := t.b.circleCentre(180)
		_ = t.b.Agent.Move(x, y, 8, 300)
		t.Eventually(6*time.Second, "card content", func() (bool, string) {
			total := app.Text("pomodoro-total")
			items, _ := app.CDP.Count(tid("pomodoro-item"))
			now := app.Text("overlay-now")
			today := app.Text("today-total")
			plan := app.Text("overlay-plan")
			return items >= 1 && total != "" && strings.HasPrefix(now, "Сейчас:") && today != "" && plan != "", fmt.Sprintf("total %q items %d now %q today %q plan %q", total, items, now, today, plan)
		})
		item := app.Text("pomodoro-item")
		t.Check(strings.Contains(item, "ИИ"), "pomodoro item %q", item)
		plan := app.Text("overlay-plan")
		t.Logf("card: item %q plan %q", item, plan)
		t.Check(plan != "", "no plan line in the card")
	})
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
