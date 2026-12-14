package activity

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestOnlyObservingLeavesPomodorosAndTheScreenAlone(t *testing.T) {
	h := newHarness(nil)
	h.cfg = models.ActivityConfig{Track: true}
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus}
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(2*time.Minute, true)
	h.window("chrome", "Смешные коты - YouTube - Google Chrome")
	h.run(2*time.Minute, true)
	h.window("telegram", "Telegram")
	h.run(2*time.Minute, true)
	h.run(10*time.Minute, false)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(2*time.Minute, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("with both switches off the tracker only writes the activity down, got %v", h.control.names())
	}
	for _, kind := range []string{models.ActivityUseful, models.ActivityRest, models.ActivityUnplanned, models.ActivityIdle} {
		if len(h.store.byKind(kind)) == 0 {
			t.Fatalf("no %s in the day", kind)
		}
	}
}

func TestPlaqueHasItsOwnSwitch(t *testing.T) {
	on, off := true, false
	cases := []struct {
		name  string
		cfg   models.ActivityConfig
		shown bool
	}{
		{"managed pomodoros show it", models.ActivityConfig{Track: true, AutoFocus: true}, true},
		{"nothing is managed", models.ActivityConfig{Track: true}, false},
		{"asked for", models.ActivityConfig{Track: true, Plaque: &on}, true},
		{"refused", models.ActivityConfig{Track: true, AutoFocus: true, AutoBreak: true, Plaque: &off}, false},
		{"no tracking, no plaque", models.ActivityConfig{Plaque: &on}, false},
	}
	for _, c := range cases {
		h := newHarness(nil)
		h.cfg = c.cfg
		h.window("chrome", "Смешные коты - YouTube - Google Chrome")
		h.run(40*time.Second, true)
		if h.control.restShown != c.shown {
			t.Errorf("%s: shown=%v, calls %v", c.name, h.control.restShown, h.control.names())
		}
	}
}

func TestPlaqueLeavesTheScreenWhenSwitchedOff(t *testing.T) {
	h := newHarness(nil)
	h.window("chrome", "Смешные коты - YouTube - Google Chrome")
	h.run(40*time.Second, true)
	if !h.control.restShown {
		t.Fatal("the plaque is expected")
	}
	off := false
	h.cfg.Plaque = &off
	h.run(2*time.Second, true)
	if h.control.restShown {
		t.Fatal("the plaque stays after it was switched off")
	}
	h.run(5*time.Minute, true)
	if h.control.restShown || h.control.count("show_rest") != 1 {
		t.Fatalf("the plaque came back, got %v", h.control.names())
	}
	h.cfg.Plaque = nil
	h.run(2*time.Second, true)
	if !h.control.restShown || !h.control.restSince.Equal(t0.Add(2*time.Second)) {
		t.Fatalf("the plaque returns with the whole stretch, got %v", h.control.restSince)
	}
}

func TestNothingStartsOutsideTheActiveDay(t *testing.T) {
	h := newHarness(nil)
	h.tracker.deps.Active = func(time.Time) bool { return false }
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(10*time.Minute, true)
	h.run(5*time.Minute, false)
	h.run(5*time.Minute, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("nothing starts by itself at night, got %v", h.control.names())
	}
	if len(h.store.byKind(models.ActivityUseful)) == 0 {
		t.Fatal("the activity of the night is still written down")
	}
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus}
	h.run(time.Minute, false)
	if h.control.count("take_break") != 1 {
		t.Fatalf("a pomodoro started by hand at night is still managed, got %v", h.control.names())
	}
	h.control.state.ResumesFocus = true
	h.run(10*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("and continues when its owner returns, got %v", h.control.names())
	}
}

func TestAGlanceAtWorkStartsNothing(t *testing.T) {
	h := newHarness(nil)
	for i := 0; i < 20; i++ {
		h.window("code", "a.go - pomodoro - Visual Studio Code")
		h.run(20*time.Second, true)
		h.window("chrome", "Смешные коты - YouTube - Google Chrome")
		h.run(20*time.Second, true)
	}
	if h.control.count("start") != 0 {
		t.Fatalf("twenty seconds of work between videos start nothing, got %v", h.control.names())
	}
}

func TestOneTouchIsNotWork(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	for _, pause := range []time.Duration{26, 14, 20, 24} {
		h.run(2*time.Second, true)
		h.run(pause*time.Second, false)
	}
	if h.control.count("start") != 0 {
		t.Fatalf("a window nobody really works in starts nothing, got %v", h.control.names())
	}
	h.run(6*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("slow but real work starts the pomodoro, got %v", h.control.names())
	}
}

func TestWorkInterruptedByASystemWindowStillCounts(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(40*time.Second, true)
	h.window("explorer", "Загрузки")
	h.run(50*time.Second, true)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(10*time.Second, true)
	if h.control.count("start") != 0 {
		t.Fatalf("the file manager itself is not the work, got %v", h.control.names())
	}
	h.run(14*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("a minute in the file manager does not cancel the work before it, got %v", h.control.names())
	}
}

func TestSystemWindowsAreNeutral(t *testing.T) {
	for _, w := range []Window{
		{Handle: 1, PID: 10, App: "applicationframehost", Title: "Параметры"},
		{Handle: 1, PID: 10, App: "lively", Title: "Lively Wallpaper"},
		{Handle: 1, PID: 10, App: "livelywpf", Title: "Lively Wallpaper"},
		{Handle: 1, PID: 10, App: "explorer", Title: "Program Manager", Class: "Progman"},
		{Handle: 1, PID: 10, App: "systemsettings", Title: "Параметры"},
		{Handle: 1, PID: 4242, App: "pomodoro", Title: "Pomodoro"},
	} {
		agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Detector: DetectorAgent}}
		h := newHarness(agent)
		h.sampler.sample.Window = w
		h.run(10*time.Minute, true)
		if st := h.control.published; st.Kind != models.ActivityUnknown || st.Category != CategorySystem {
			t.Errorf("%s: %+v", w.App, st)
		}
		if len(h.control.calls) != 0 || agent.calls != 0 {
			t.Errorf("%s: calls %v, asked the agent %d times", w.App, h.control.names(), agent.calls)
		}
	}
}

func TestWorkBeforeTheSwitchStartsNothing(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(5*time.Minute, true)
	h.cfg.AutoFocus = true
	h.run(50*time.Second, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("the work done with the switch off must not start a pomodoro, got %v", h.control.names())
	}
	h.run(15*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("a minute of work after the switch starts it, got %v", h.control.names())
	}
}

func TestTimeInSystemWindowsIsNotTheMinuteOfWork(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(20*time.Second, true)
	h.window("winver", "Windows")
	h.run(80*time.Second, true)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(20*time.Second, false)
	if len(h.control.calls) != 0 {
		t.Fatalf("nobody works in the editor, got %v", h.control.names())
	}
	h.run(10*time.Second, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("less than a minute of work, got %v", h.control.names())
	}
	h.run(20*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("a minute of work starts a pomodoro, got %v", h.control.names())
	}
}

func TestReturnWithoutInputStartsNothing(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(54*time.Second, true)
	h.window("winver", "Windows")
	h.run(10*time.Second, true)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(24*time.Second, false)
	if len(h.control.calls) != 0 {
		t.Fatalf("the window came back by itself, got %v", h.control.names())
	}
}

func TestAgentMayCallAWindowSystem(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUnknown, Category: CategorySystem, Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("fancontrolpanel", "Fan Control")
	h.run(10*time.Minute, true)
	if st := h.control.published; st.Kind != models.ActivityUnknown || len(h.control.calls) != 0 {
		t.Fatalf("a window the agent calls system is neutral, got %+v (%v)", st, h.control.names())
	}
}

func TestAnUnclearActivityNeverTakesANode(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryOther, NodeID: "topic-ai", NewActivity: "Работа с ИИ и другое", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("someapp", "Something")
	h.run(5*time.Minute, true)
	if st := h.control.published; st.Kind != models.ActivityUnplanned {
		t.Fatalf("an activity without a category is outside the plan, got %+v", st)
	}
	if h.control.count("start") != 0 {
		t.Fatalf("and starts no pomodoro, got %v", h.control.names())
	}
	agent.verdict = Verdict{Kind: models.ActivityUseful, Category: CategoryOther, NodeID: "topic-ai", Detector: DetectorAgent}
	h.window("otherapp", "Nothing")
	h.run(2*time.Minute, true)
	if st := h.control.published; st.Kind != models.ActivityUnknown || h.control.restShown {
		t.Fatalf("a nameless unclear activity is neutral and shows no plaque, got %+v", st)
	}
}

func TestSleepIsNotActivity(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(40*time.Second, true)
	asleep := h.now
	h.now = h.now.Add(3 * time.Hour)
	h.run(20*time.Second, true)
	if h.control.count("start") != 0 {
		t.Fatalf("work before the sleep does not add up with the work after it, got %v", h.control.names())
	}
	h.tracker.stop(context.Background(), h.now)
	var total time.Duration
	for _, s := range h.store.rows {
		total += s.EndedAt.Sub(s.StartedAt)
		if s.StartedAt.Before(asleep) && s.EndedAt.After(asleep) {
			t.Fatalf("a segment runs through the sleep: %+v", s)
		}
	}
	if total > 70*time.Second {
		t.Fatalf("the sleep is counted as activity: %v", total)
	}
}

func TestRestBeforeTheSleepIsForgotten(t *testing.T) {
	h := newHarness(nil)
	h.window("chrome", "Смешные коты - YouTube - Google Chrome")
	h.run(40*time.Second, true)
	h.now = h.now.Add(8 * time.Hour)
	h.run(2*time.Second, true)
	if !h.control.restSince.Equal(h.now) {
		t.Fatalf("the plaque counts the night as rest, since %v", h.control.restSince)
	}
	h.run(20*time.Second, true)
	if !h.control.restShown || h.now.Sub(h.control.restSince) > time.Minute {
		t.Fatalf("the rest starts anew after the sleep, since %v now %v", h.control.restSince, h.now)
	}
}

func TestPomodoroPausedByTheSleepContinuesWithTheWork(t *testing.T) {
	h := newHarness(nil)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus}
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(time.Minute, true)
	h.now = h.now.Add(time.Hour)
	h.control.state.Paused, h.control.state.PausedAway = true, true
	h.run(10*time.Second, true)
	if h.control.count("resume") != 1 {
		t.Fatalf("got %v", h.control.names())
	}
}
