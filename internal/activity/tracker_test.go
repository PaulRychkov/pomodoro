package activity

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestAutoFocusStartsOnUsefulActivityAndPausesOnIdle(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(6*time.Second, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("started too early: %v", h.control.names())
	}
	h.run(6*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Task == nil || start.binding.Task.ExternalID != "task-ai" {
		t.Fatalf("expected focus bound to the AI topic task, got %+v (%v)", start.binding, h.control.names())
	}

	h.run(2*time.Second, true)
	lastInput := h.now
	h.run(118*time.Second, false)
	if _, ok := h.control.find("pause"); ok {
		t.Fatal("paused before the interactive threshold")
	}
	h.run(4*time.Second, false)
	pause, ok := h.control.find("pause")
	if !ok {
		t.Fatalf("expected idle pause, got %v", h.control.names())
	}
	if !pause.at.Equal(lastInput) {
		t.Fatalf("pause must be backdated to the last input %v, got %v", lastInput, pause.at)
	}
	idle := h.store.byKind(models.ActivityIdle)
	if len(idle) != 1 || !idle[0].PausedSession || idle[0].SessionID == nil {
		t.Fatalf("idle segment must record the paused session: %+v", idle)
	}
	if !idle[0].StartedAt.Equal(lastInput.UTC()) || idle[0].Activity != "Работа с ИИ и другое" {
		t.Fatalf("idle segment must start at the last input and keep the activity: %+v", idle[0])
	}

	h.run(8*time.Second, true)
	if _, ok := h.control.find("resume"); !ok {
		t.Fatalf("expected resume when input returns, got %v", h.control.names())
	}
}

func TestScreenChangesExtendIdleThreshold(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	h.window("windowsterminal", "Claude Code")
	h.run(4*time.Second, true)
	frame := 0
	for i := 0; i < 120; i++ {
		frame++
		thumb := make([]byte, thumbWidth*thumbHeight)
		for j := range thumb {
			thumb[j] = byte((j + frame*37) % 251)
		}
		h.sampler.thumb = thumb
		h.now = h.now.Add(2 * time.Second)
		h.tracker.Tick(context.Background())
	}
	if h.control.published.Kind == models.ActivityIdle {
		t.Fatalf("a changing screen must count as watching for up to five minutes, status %+v", h.control.published)
	}
	if h.control.published.IdleLimit != int(DefaultThresholds().Watching/time.Second) {
		t.Fatalf("expected watching threshold, got %d", h.control.published.IdleLimit)
	}
	h.run(64*time.Second, false)
	if h.control.published.Kind != models.ActivityIdle {
		t.Fatalf("expected idle once the screen stops changing, got %+v", h.control.published)
	}
}

func TestRestActivityPausesFocusAndShowsRestTimer(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "plan.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("expected auto start, got %v", h.control.names())
	}
	h.window("chrome", "Смешные коты 2026 - YouTube - Google Chrome")
	restStart := h.now.Add(2 * time.Second)
	h.run(8*time.Second, true)
	if _, ok := h.control.find("pause"); ok {
		t.Fatal("rest grace period ignored")
	}
	h.run(4*time.Second, true)
	pause, ok := h.control.find("pause")
	if !ok || !pause.at.Equal(restStart) {
		t.Fatalf("expected pause backdated to %v, got %+v (%v)", restStart, pause, h.control.names())
	}
	if !h.control.restShown || !h.control.restSince.Equal(restStart) {
		t.Fatalf("rest timer must be shown from the start of the rest stretch: %+v", h.control)
	}
	rest := h.store.byKind(models.ActivityRest)
	if len(rest) != 1 || !rest[0].PausedSession || rest[0].Category != CategoryVideo {
		t.Fatalf("rest segment: %+v", rest)
	}

	h.window("code", "plan.go - pomodoro - Visual Studio Code")
	h.run(8*time.Second, true)
	if h.control.restShown {
		t.Fatal("rest timer must hide when useful work resumes")
	}
	if _, ok := h.control.find("resume"); !ok {
		t.Fatalf("expected resume, got %v", h.control.names())
	}
}

func TestEducationalVideoIsUseful(t *testing.T) {
	h := newHarness(nil)
	h.window("chrome", "Golang concurrency lecture: channels explained - YouTube - Google Chrome")
	h.run(2*time.Minute+4*time.Second, true)
	if h.control.restShown {
		t.Fatal("educational video must not show the rest timer")
	}
	if len(h.catalog.created) != 1 || h.catalog.created[0] != "Обучение" {
		t.Fatalf("an unmatched useful activity is added to the tree, got %v", h.catalog.created)
	}
	h.run(4*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Label == nil || *start.binding.Label != "Обучение" {
		t.Fatalf("educational video must auto start focus on the new activity, got %+v (%v)", start, h.control.names())
	}
	if h.control.published.Kind != models.ActivityUseful {
		t.Fatalf("kind %q", h.control.published.Kind)
	}
}

func TestRemoteDesktopIsWorkAndNeverCaptured(t *testing.T) {
	h := newHarness(&fakeAgent{})
	h.sampler.sample.Window = Window{Handle: 7, PID: 300, App: "msrdc", Title: "Desktop (Personal)", Class: "TscShellContainerClass"}
	h.run(62*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Task == nil || start.binding.Task.ExternalID != "task-work" {
		t.Fatalf("remote desktop must start the work pomodoro, got %+v (%v)", start, h.control.names())
	}
	if h.sampler.shots != 0 || h.agent.calls != 0 {
		t.Fatalf("remote desktop must never be captured or sent to the agent: shots=%d agent=%d", h.sampler.shots, h.agent.calls)
	}
	if h.control.published.Kind != models.ActivityRemote || h.control.published.Title != "" {
		t.Fatalf("status %+v", h.control.published)
	}
	h.run(9*time.Minute, false)
	if _, ok := h.control.find("pause"); ok {
		t.Fatal("remote work paused before ten minutes without input")
	}
	h.run(62*time.Second, false)
	if _, ok := h.control.find("pause"); !ok {
		t.Fatalf("remote work must pause after ten minutes without input, got %v", h.control.names())
	}
}

func remoteWindow(h *harness) {
	h.sampler.sample.Window = Window{Handle: 7, PID: 300, App: "msrdc", Title: "Desktop (Personal)", Class: "TscShellContainerClass"}
}

func TestRemoteDesktopContinuesTheSamePomodoro(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "Разгон и андервольт ноут… - game-development - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(62*time.Second, true)
	first, ok := h.control.find("start")
	if !ok || first.binding.Task == nil || first.binding.Task.ExternalID != "task-ai" {
		t.Fatalf("expected the AI pomodoro, got %+v (%v)", first, h.control.names())
	}
	remoteWindow(h)
	h.run(3*time.Minute, true)
	if len(h.control.calls) != 1 {
		t.Fatalf("one pomodoro counts all useful work, got %v", h.control.names())
	}
	got, err := (&Service{Store: h.store, Tracker: h.tracker}).Session(context.Background(), *h.control.state.SessionID)
	if err != nil || len(got.Activities) != 2 || got.Activities[0].Activity != "Работа" || got.Activities[1].Activity != "Работа с ИИ и другое" {
		t.Fatalf("the pomodoro must hold both activities, largest first: %+v %v", got, err)
	}
}

func TestManuallyStartedPomodoroKeepsCountingOnOtherWork(t *testing.T) {
	h := newHarness(nil)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus, Task: &models.TaskRef{Source: "tasks", ExternalID: "task-ai"}}
	remoteWindow(h)
	h.run(3*time.Minute, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("other useful work must not start another pomodoro, got %v", h.control.names())
	}
}

func TestManualPauseIsKeptOnAnyWork(t *testing.T) {
	h := newHarness(nil)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus, Paused: true, Task: &models.TaskRef{Source: "tasks", ExternalID: "task-ai"}}
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(3*time.Minute, true)
	remoteWindow(h)
	h.run(3*time.Minute, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("a pomodoro paused by hand stays paused and nothing else starts, got %v", h.control.names())
	}
}

func TestAutoPausedPomodoroResumesOnAnyUsefulWork(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(12*time.Second, true)
	h.run(3*time.Minute, false)
	if _, ok := h.control.find("pause"); !ok {
		t.Fatalf("expected an idle pause, got %v", h.control.names())
	}
	remoteWindow(h)
	h.run(10*time.Second, true)
	if got := h.control.names(); len(got) != 3 || got[2] != "resume" {
		t.Fatalf("other useful work resumes the same pomodoro, got %v", got)
	}
}

func TestOtherUsefulActivityKeepsThePomodoro(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(62*time.Second, true)
	h.window("chrome", "Вакансии Go-разработчика — hh.ru - Google Chrome")
	h.run(2*time.Minute, true)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(2*time.Minute, true)
	if len(h.control.calls) != 1 {
		t.Fatalf("switching between useful activities must keep one pomodoro, got %v", h.control.names())
	}
}
func TestSystemUtilityContinuesTheCurrentActivity(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityRest, Category: CategoryOther, Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("code", "Разгон и андервольт ноут… - game-development - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	agent.verdict = Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Detector: DetectorAgent}
	h.run(62*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("expected the AI pomodoro, got %v", h.control.names())
	}
	calls := agent.calls
	agent.verdict = Verdict{Kind: models.ActivityRest, Category: CategoryOther, Detector: DetectorAgent}
	h.window("powermode", "PowerMode")
	h.run(3*time.Minute, true)
	if h.control.restShown {
		t.Fatal("a system utility used during the work must not show the rest timer")
	}
	if _, ok := h.control.find("pause"); ok {
		t.Fatalf("a system utility must not pause the pomodoro, got %v", h.control.names())
	}
	if agent.calls != calls {
		t.Fatalf("system utilities keep the current verdict without asking the agent, calls %d -> %d", calls, agent.calls)
	}
	if h.control.published.Activity != "Работа с ИИ и другое" {
		t.Fatalf("status must keep the current activity, got %+v", h.control.published)
	}
}

func TestAgentHearsThePreviousActivity(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(20*time.Second, true)
	h.window("someunknowntool", "Fan curve editor")
	h.run(20*time.Second, true)
	if agent.last.Window.App != "someunknowntool" || agent.last.Previous != "Работа с ИИ и другое" {
		t.Fatalf("the agent must be told what the user did before this window, got %+v", agent.last)
	}
}

func TestPomodoroCountsOnlyItsRunningUsefulTime(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus, Task: &models.TaskRef{Source: "tasks", ExternalID: "task-ai"}}
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(20*time.Second, true)
	h.control.state.Paused = true
	h.run(10*time.Second, true)
	h.control.state.Paused = false
	remoteWindow(h)
	h.run(30*time.Second, true)
	h.window("chrome", "Смешные коты 2026 - YouTube - Google Chrome")
	h.run(6*time.Second, true)

	svc := Service{Store: h.store, Tracker: h.tracker}
	got, err := svc.Session(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Useful != 50 || len(got.Activities) != 2 {
		t.Fatalf("expected 30 s of work and 20 s with AI, got %+v", got)
	}
	if got.Activities[0].Activity != "Работа" || got.Activities[0].Seconds != 30 {
		t.Fatalf("largest activity first: %+v", got.Activities)
	}
	if got.Activities[1].Activity != "Работа с ИИ и другое" || got.Activities[1].Seconds != 20 {
		t.Fatalf("time on pause must not count: %+v", got.Activities)
	}
	other, _ := svc.Session(context.Background(), uuid.New())
	if other.Useful != 0 || len(other.Activities) != 0 {
		t.Fatalf("another pomodoro has nothing: %+v", other)
	}
}

func TestTitleCountersAndSpinnersAreTheSameWindow(t *testing.T) {
	cases := [][2]string{
		{"(3) Telegram Web - Google Chrome", "(12) Telegram Web - Google Chrome"},
		{"✳ Claude Code", "⠋ Claude Code"},
		{"● app.go - pomodoro - Visual Studio Code", "app.go - pomodoro - Visual Studio Code"},
	}
	for _, c := range cases {
		a, b := cacheKey(Window{App: "x", Title: c[0]}), cacheKey(Window{App: "x", Title: c[1]})
		if a != b {
			t.Errorf("%q and %q must be one window: %q vs %q", c[0], c[1], a, b)
		}
	}
	if cacheKey(Window{App: "x", Title: "2026 plan"}) != "x\x002026 plan" {
		t.Error("leading digits of a real title must stay")
	}
}

func TestAutoBreakStartsOnRestWhenBreakIsDue(t *testing.T) {
	h := newHarness(nil)
	h.control.state.NextPhase = engine.PhaseShortBreak
	h.window("chrome", "Лента новостей — РБК - Google Chrome")
	h.run(32*time.Second, true)
	if _, ok := h.control.find("break"); !ok {
		t.Fatalf("expected auto break, got %v", h.control.names())
	}
}

func TestNoAutoBreakWhenDisabled(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoBreak = false
	h.control.state.NextPhase = engine.PhaseShortBreak
	h.window("chrome", "Лента новостей — РБК - Google Chrome")
	h.run(40*time.Second, true)
	if _, ok := h.control.find("break"); ok {
		t.Fatal("break started with the checkbox off")
	}
	if !h.control.restShown {
		t.Fatal("rest timer is shown whenever tracking is on")
	}
}

func TestManualStopIsRespected(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	if len(h.control.calls) != 1 {
		t.Fatalf("expected one start, got %v", h.control.names())
	}
	h.control.state.SessionID = nil
	h.control.state.Phase = engine.PhaseIdle
	h.run(5*time.Minute, true)
	if len(h.control.calls) != 1 {
		t.Fatalf("auto start must not override a manual stop, got %v", h.control.names())
	}
	h.window("chrome", "Duolingo - English lesson - Google Chrome")
	h.run(62*time.Second, true)
	start := h.control.calls[len(h.control.calls)-1]
	if start.name != "start" || start.binding.Task == nil || start.binding.Task.ExternalID != "task-en" {
		t.Fatalf("a new activity after the stop may start a pomodoro, got %+v", start)
	}
}

func TestBreakDueDelaysNextFocus(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	h.control.state.SessionID = nil
	h.control.state.Phase = engine.PhaseIdle
	h.control.state.CompletedToday = 1
	h.control.state.NextPhase = engine.PhaseShortBreak
	h.control.state.NextPlannedSeconds = 300
	h.run(4*time.Minute, true)
	if len(h.control.calls) != 1 {
		t.Fatalf("focus restarted during the break time, got %v", h.control.names())
	}
	h.run(70*time.Second, true)
	if len(h.control.calls) != 2 {
		t.Fatalf("focus must start once the skipped break time is over, got %v", h.control.names())
	}
}

func TestAgentVerdictAndNewActivity(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{
		Kind: models.ActivityUseful, Category: CategoryStudy, NewActivity: "Изучение Rust", NewParentID: "topic-job",
		Summary: "читает Rust book", Detector: DetectorAgent,
	}}
	h := newHarness(agent)
	h.window("chrome", "The Rust Programming Language - Google Chrome")
	h.run(10*time.Second, true)
	if agent.calls != 1 || len(agent.last.Shot) == 0 || len(agent.last.Nodes) == 0 {
		t.Fatalf("agent must be called once with a screenshot and the tree: calls=%d", agent.calls)
	}
	h.run(2*time.Minute, true)
	if len(h.catalog.created) != 1 || h.catalog.created[0] != "Изучение Rust" || h.catalog.parents[0] != "topic-job" {
		t.Fatalf("expected the new activity under the suggested topic, got %v %v", h.catalog.created, h.catalog.parents)
	}
	h.run(10*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Label == nil || *start.binding.Label != "Изучение Rust" {
		t.Fatalf("focus must bind to the new activity, got %+v (%v)", start, h.control.names())
	}
	if agent.calls != 1 {
		t.Fatalf("verdict must be cached, agent calls=%d", agent.calls)
	}
}

func TestAgentMatchesExistingNode(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("chrome", "New session - Claude - Google Chrome")
	h.run(64*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Task == nil || start.binding.Task.ExternalID != "task-ai" {
		t.Fatalf("expected the AI topic, got %+v", start)
	}
	if len(h.catalog.created) != 0 {
		t.Fatal("no new activity when a node matches")
	}
}

func TestTrackingOffDoesNothing(t *testing.T) {
	h := newHarness(nil)
	h.cfg.Track = false
	h.window("code", "a.go - Visual Studio Code")
	h.run(2*time.Minute, true)
	if h.sampler.samples != 0 || len(h.control.calls) != 0 || len(h.store.rows) != 0 {
		t.Fatalf("tracking off must not sample: samples=%d calls=%v", h.sampler.samples, h.control.names())
	}
}

func TestTrackingOffClosesSegmentAndHidesRest(t *testing.T) {
	h := newHarness(nil)
	h.window("chrome", "Смешные коты - YouTube - Google Chrome")
	h.run(40*time.Second, true)
	if !h.control.restShown {
		t.Fatal("rest timer expected")
	}
	h.cfg.Track = false
	h.run(2*time.Second, true)
	if h.control.restShown || h.control.published.Tracking {
		t.Fatal("turning tracking off must hide the rest timer")
	}
}

func TestReport(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	h.run(4*time.Minute, false)
	h.run(10*time.Second, true)
	h.window("chrome", "Смешные коты - YouTube - Google Chrome")
	h.run(60*time.Second, true)
	h.cfg.Track = false
	h.run(2*time.Second, false)
	segs, _ := h.store.ListSegments(context.Background(), t0, t0.Add(24*time.Hour))
	r := BuildReport("2026-12-09", t0, t0.Add(24*time.Hour), segs)
	if r.Totals.Useful < 60 || r.Totals.Rest < 50 || r.Totals.Idle < 200 {
		t.Fatalf("totals %+v", r.Totals)
	}
	if len(r.InactiveScreen) != 1 || !r.InactiveScreen[0].PausedSession || r.PausedByIdle != 1 {
		t.Fatalf("inactive screen section %+v", r.InactiveScreen)
	}
	if r.Activities[0].Activity == "" {
		t.Fatalf("activities %+v", r.Activities)
	}
}
