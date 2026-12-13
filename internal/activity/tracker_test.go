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
	h.run(58*time.Second, true)
	if len(h.control.calls) != 0 {
		t.Fatalf("started too early: %v", h.control.names())
	}
	h.run(4*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Task == nil || start.binding.Task.ExternalID != "task-ai" {
		t.Fatalf("expected focus bound to the AI topic task, got %+v (%v)", start.binding, h.control.names())
	}
	if !start.since.Equal(t0.Add(2 * time.Second)) {
		t.Fatalf("the pomodoro counts the work from its start, got %v", start.since)
	}

	h.run(2*time.Second, true)
	focusID := *h.control.state.SessionID
	lastInput := h.now
	h.run(28*time.Second, false)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatal("break before thirty seconds without input")
	}
	h.run(4*time.Second, false)
	brk, ok := h.control.find("take_break")
	if !ok {
		t.Fatalf("thirty seconds without input start the break, got %v", h.control.names())
	}
	if !brk.at.Equal(lastInput) {
		t.Fatalf("the break must be backdated to the last input %v, got %v", lastInput, brk.at)
	}
	if h.control.state.Phase != engine.PhaseShortBreak || h.control.parked == nil || *h.control.parked.SessionID != focusID {
		t.Fatalf("the pomodoro waits while the break runs: %+v", h.control.state)
	}
	idle := h.store.byKind(models.ActivityIdle)
	if len(idle) != 1 || !idle[0].PausedSession || idle[0].SessionID == nil || *idle[0].SessionID != focusID {
		t.Fatalf("idle segment must record the paused session: %+v", idle)
	}
	if !idle[0].StartedAt.Equal(lastInput.UTC()) || idle[0].Activity != "Работа с ИИ и другое" {
		t.Fatalf("idle segment must start at the last input and keep the activity: %+v", idle[0])
	}
	h.run(2*time.Minute, false)
	if h.control.count("take_break") != 1 {
		t.Fatalf("one break per absence, got %v", h.control.names())
	}

	h.run(8*time.Second, true)
	if h.control.count("start") != 2 || h.control.state.Phase != engine.PhaseFocus || *h.control.state.SessionID != focusID {
		t.Fatalf("work during the break pauses it and continues the same pomodoro, got %v state %+v", h.control.names(), h.control.state)
	}
	if h.control.parkedBreak == nil {
		t.Fatal("the break waits for the next absence")
	}
	breakID := *h.control.parkedBreak.SessionID
	h.run(40*time.Second, false)
	if h.control.count("take_break") != 2 || h.control.state.SessionID == nil || *h.control.state.SessionID != breakID {
		t.Fatalf("the next absence continues the same break, got %v state %+v", h.control.names(), h.control.state)
	}
}

func TestAutoFocusStartsUnderTheActivityNameWithoutATaskTree(t *testing.T) {
	h := newHarness(nil)
	h.catalog.tree = nil
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	start, ok := h.control.find("start")
	if !ok || start.binding.Task != nil || start.binding.Label == nil || *start.binding.Label != "Программирование" {
		t.Fatalf("expected a focus under the activity name, got %+v (%v)", start.binding, h.control.names())
	}
}

func TestNoAutoFocusOnRestWithoutATaskTree(t *testing.T) {
	h := newHarness(nil)
	h.catalog.tree = nil
	h.window("steam", "Steam")
	h.run(2*time.Minute, true)
	if _, ok := h.control.find("start"); ok {
		t.Fatalf("rest must not start a focus: %v", h.control.names())
	}
}

func TestIdleWithoutAutoBreakOnlyPauses(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoBreak = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	lastInput := h.now
	h.run(32*time.Second, false)
	pause, ok := h.control.find("pause")
	if !ok || !pause.at.Equal(lastInput) || h.control.count("take_break") != 0 {
		t.Fatalf("without auto breaks the pomodoro is only paused at the last input, got %+v (%v)", pause, h.control.names())
	}
	h.run(8*time.Second, true)
	if _, ok := h.control.find("resume"); !ok {
		t.Fatalf("expected resume when input returns, got %v", h.control.names())
	}
}

func TestIdleWithoutPomodoroStartsNoBreak(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(4*time.Second, true)
	h.run(5*time.Minute, false)
	if len(h.control.calls) != 0 {
		t.Fatalf("nothing to break from, got %v", h.control.names())
	}
}

func TestPomodoroStartedWhileNobodyIsThereGoesOnABreak(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(4*time.Second, true)
	lastInput := h.now
	h.run(time.Minute, false)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus}
	h.run(4*time.Second, false)
	brk, ok := h.control.find("take_break")
	if !ok || !brk.at.Equal(lastInput) {
		t.Fatalf("a pomodoro resumed while the laptop is untouched goes on a break, got %+v (%v)", brk, h.control.names())
	}
}

func TestIdleStartsTheDueBreak(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	completeFocus(h)
	h.run(4*time.Second, true)
	lastInput := h.now
	h.run(34*time.Second, false)
	brk, ok := h.control.find("take_break")
	if !ok || !brk.at.Equal(lastInput) || h.control.count("take_break") != 1 {
		t.Fatalf("a due break starts from the last input, got %+v (%v)", brk, h.control.names())
	}
}

func completeFocus(h *harness) {
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus}
	h.run(4*time.Second, true)
	h.control.state = engine.State{Phase: engine.PhaseIdle, NextPhase: engine.PhaseShortBreak, NextPlannedSeconds: 300, CompletedToday: 1}
	h.run(2*time.Second, true)
}

func TestAnOldDueBreakNeverStartsByItself(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	completeFocus(h)
	h.run(6*time.Minute, true)
	h.run(2*time.Minute, false)
	h.window("steam", "Steam")
	h.run(2*time.Minute, true)
	if h.control.count("take_break")+h.control.count("break") != 0 {
		t.Fatalf("a break nobody took in its time is over, got %v", h.control.names())
	}
	restarted := newHarness(nil)
	restarted.control.state = engine.State{Phase: engine.PhaseIdle, NextPhase: engine.PhaseShortBreak, NextPlannedSeconds: 300, CompletedToday: 5}
	restarted.window("code", "main.go - pomodoro - Visual Studio Code")
	restarted.cfg.AutoFocus = false
	restarted.run(20*time.Second, true)
	restarted.run(10*time.Minute, false)
	if len(restarted.control.calls) != 0 {
		t.Fatalf("nothing starts after a restart in an empty room, got %v", restarted.control.names())
	}
}

func changingScreen(h *harness, ticks int, typing bool) {
	for i := 0; i < ticks; i++ {
		frame := h.now.Unix()
		thumb := make([]byte, thumbWidth*thumbHeight)
		for j := range thumb {
			thumb[j] = byte((int64(j) + frame*37) % 251)
		}
		h.sampler.thumb = thumb
		h.now = h.now.Add(2 * time.Second)
		if typing {
			h.typing()
		}
		h.tracker.Tick(context.Background())
	}
}

func TestOnlyAPlayingVideoExtendsTheIdleLimit(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryEducation, Media: true, NodeID: "topic-job", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.cfg.AutoFocus = false
	h.window("chrome", "Go concurrency patterns - YouTube - Google Chrome")
	h.run(10*time.Second, true)
	changingScreen(h, 120, false)
	if h.control.published.Kind == models.ActivityIdle || h.control.published.IdleLimit != int(DefaultThresholds().Media/time.Second) {
		t.Fatalf("a playing lecture keeps the ten minute limit, status %+v", h.control.published)
	}
	h.run(40*time.Second, false)
	if h.control.published.Kind != models.ActivityIdle {
		t.Fatalf("a stopped video is idle after thirty seconds, got %+v", h.control.published)
	}

	reading := newHarness(nil)
	reading.cfg.AutoFocus = false
	reading.window("chrome", "context package - pkg.go.dev - Google Chrome")
	reading.run(4*time.Second, true)
	changingScreen(reading, 16, false)
	if reading.control.published.Kind != models.ActivityIdle || reading.control.published.IdleLimit != int(DefaultThresholds().Idle/time.Second) {
		t.Fatalf("anything else is idle after thirty seconds without input, got %+v", reading.control.published)
	}
}

func TestAgentOutputWithoutInputIsABreakFromTheLastInput(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "Помидор и оверлей таймера - Projects - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(62*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("expected the AI pomodoro, got %v", h.control.names())
	}
	lastInput := h.now
	changingScreen(h, 14, false)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatalf("less than thirty seconds without input is not idle yet, got %v", h.control.names())
	}
	changingScreen(h, 2, false)
	brk, ok := h.control.find("take_break")
	if !ok {
		t.Fatalf("thirty seconds without input start the break even while the agent keeps printing, got %v", h.control.names())
	}
	if !brk.at.Equal(lastInput) {
		t.Fatalf("break at %v, want the last input %v", brk.at, lastInput)
	}
}

func TestAgentWorkingAloneStartsNothing(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "Помидор и оверлей таймера - Projects - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.sampler.sample.LastInput = h.now.Add(-10 * time.Minute)
	changingScreen(h, 60, false)
	if len(h.control.calls) != 0 {
		t.Fatalf("an agent working on its own while nobody touches the laptop must not start a pomodoro, got %v", h.control.names())
	}
	h.run(62*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("a minute of work in front of the agent starts the pomodoro, got %v", h.control.names())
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

func TestUnplannedUsefulVideoShowsAPillWithoutAPomodoro(t *testing.T) {
	h := newHarness(nil)
	h.window("chrome", "Golang concurrency lecture: channels explained - YouTube - Google Chrome")
	h.run(2*time.Minute+4*time.Second, true)
	if _, ok := h.control.find("start"); ok {
		t.Fatalf("useful work outside the plan must not start a pomodoro, got %v", h.control.names())
	}
	if _, ok := h.control.find("break"); ok {
		t.Fatalf("useful work outside the plan is not a break, got %v", h.control.names())
	}
	st := h.control.published
	if st.Kind != models.ActivityUnplanned || st.Activity != "Обучение" || st.Category != CategoryEducation {
		t.Fatalf("status %+v", st)
	}
	if st.Detail != "Просмотр на YouTube полезного видео: Golang concurrency lecture: channels explained" {
		t.Fatalf("detail %q", st.Detail)
	}
	if !h.control.restShown || !h.control.restSince.Equal(t0.Add(2*time.Second)) {
		t.Fatalf("the pill must count the unplanned stretch from its start: %+v", h.control)
	}
	segs := h.store.byKind(models.ActivityUnplanned)
	if len(segs) != 1 || segs[0].Detail != st.Detail {
		t.Fatalf("unplanned segment: %+v", segs)
	}
}

func TestUnplannedWorkPausesThePlannedPomodoroWithoutRest(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(62*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("planned work starts the pomodoro, got %v", h.control.names())
	}
	h.window("outlook", "Входящие - pavel@example.com - Outlook")
	mailStart := h.now.Add(2 * time.Second)
	h.run(14*time.Second, true)
	pause, ok := h.control.find("pause")
	if !ok || !pause.at.Equal(mailStart) {
		t.Fatalf("unplanned mail pauses the planned pomodoro from its start, got %+v (%v)", pause, h.control.names())
	}
	st := h.control.published
	if st.Kind != models.ActivityUnplanned || st.Category != CategoryMail || st.Activity != "Почта" {
		t.Fatalf("status %+v", st)
	}
	if !h.control.restShown || !h.control.restSince.Equal(mailStart) {
		t.Fatalf("the pill shows the mail time: %+v", h.control)
	}
	h.run(3*time.Minute, true)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatalf("unplanned work never turns into a break, got %v", h.control.names())
	}
	if len(h.store.byKind(models.ActivityRest)) != 0 {
		t.Fatal("unplanned work is not rest")
	}
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(10*time.Second, true)
	if _, ok := h.control.find("resume"); !ok || h.control.restShown {
		t.Fatalf("planned work resumes the pomodoro and hides the pill, got %v shown=%v", h.control.names(), h.control.restShown)
	}
}

func TestMessengerIsUnplannedNotRest(t *testing.T) {
	h := newHarness(nil)
	h.window("telegram", "Telegram")
	h.run(3*time.Minute, true)
	st := h.control.published
	if st.Kind != models.ActivityUnplanned || st.Category != CategoryMessaging || st.Activity != "Переписка" {
		t.Fatalf("status %+v", st)
	}
	if len(h.control.calls) != 1 || h.control.calls[0].name != "show_rest" {
		t.Fatalf("a messenger only shows the pill, got %v", h.control.names())
	}
}

func TestCallOnRemoteDesktopIsNeverIdle(t *testing.T) {
	h := newHarness(&fakeAgent{})
	h.sampler.sample.Window = Window{Handle: 7, PID: 300, App: "msrdc", Title: "Desktop (Personal)", Class: "TscShellContainerClass"}
	h.run(62*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("remote work starts the pomodoro, got %v", h.control.names())
	}
	h.sampler.sample.Call = "msrdc"
	h.run(10*time.Minute, false)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatalf("a call without input is not idle, got %v", h.control.names())
	}
	st := h.control.published
	if st.Kind != models.ActivityRemote || st.Category != CategoryCall || st.Call != "msrdc" || st.Detail != "Созвон на удалённом рабочем столе" {
		t.Fatalf("status %+v", st)
	}
	if len(h.store.byKind(models.ActivityIdle)) != 0 {
		t.Fatal("no inactive screen during a call")
	}
	callEnd := h.now
	h.sampler.sample.Call, h.sampler.sample.CallSeen = "", callEnd
	h.run(40*time.Second, false)
	brk, ok := h.control.find("take_break")
	if !ok || !brk.at.Equal(callEnd) {
		t.Fatalf("after the call the break starts at its end, got %+v (%v)", brk, h.control.names())
	}
}

func TestCallSurvivesTheOwnWindowAndUtilities(t *testing.T) {
	h := newHarness(&fakeAgent{})
	h.sampler.sample.Window = Window{Handle: 7, PID: 300, App: "msrdc", Title: "Desktop (Personal)", Class: "TscShellContainerClass"}
	h.sampler.sample.Call = "msteamsvdi"
	h.run(time.Minute, true)
	for _, w := range []Window{{Handle: 9, PID: 4242, App: "pomodoro", Title: "Pomodoro"}, {Handle: 10, PID: 500, App: "explorer", Title: "Загрузки"}} {
		h.sampler.sample.Window = w
		h.run(10*time.Second, false)
		st := h.control.published
		if st.Kind != models.ActivityRemote || st.Category != CategoryCall || st.Detail != "Созвон в Teams" {
			t.Fatalf("%s in front keeps the call on the remote desktop, got %+v", w.App, st)
		}
	}
	callEnd := h.now
	h.sampler.sample.Call, h.sampler.sample.CallSeen = "", callEnd
	h.run(5*time.Second, false)
	if st := h.control.published; st.Category != CategoryWork || st.Detail != "Работа на удалённом рабочем столе" {
		t.Fatalf("after the call the held window is remote work again, got %+v", st)
	}
	h.tracker.stop(context.Background(), h.now)
	calls := 0
	for _, seg := range h.store.byKind(models.ActivityRemote) {
		switch {
		case seg.Category == CategoryCall:
			calls++
		case seg.StartedAt.Before(callEnd):
			t.Fatalf("the call never turns into plain work, got %+v", seg)
		}
	}
	if calls == 0 {
		t.Fatal("the call is recorded")
	}
}

func TestLocalCallIsUnplannedPresence(t *testing.T) {
	h := newHarness(nil)
	h.window("telegram", "Telegram")
	h.sampler.sample.Call = "telegram"
	h.run(5*time.Minute, false)
	st := h.control.published
	if st.Kind != models.ActivityUnplanned || st.Category != CategoryCall || st.Activity != "Созвон" || st.Detail != "Созвон в Telegram" {
		t.Fatalf("status %+v", st)
	}
	if len(h.store.byKind(models.ActivityIdle)) != 0 || h.control.count("take_break") != 0 {
		t.Fatalf("a call is presence, got %v", h.control.names())
	}
}

func TestCallInBackgroundKeepsTheWindowVerdict(t *testing.T) {
	h := newHarness(nil)
	h.window("chrome", "Смешные видео - YouTube - Google Chrome")
	h.sampler.sample.Call = "chrome"
	h.run(time.Minute, false)
	st := h.control.published
	if st.Kind != models.ActivityRest || st.Category != CategoryVideo {
		t.Fatalf("entertainment stays rest during a call in another tab, got %+v", st)
	}
	if len(h.store.byKind(models.ActivityIdle)) != 0 {
		t.Fatal("a call still counts as presence")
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
	h.run(28*time.Second, false)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatal("remote work went on a break before thirty seconds without input")
	}
	h.run(4*time.Second, false)
	if _, ok := h.control.find("take_break"); !ok {
		t.Fatalf("remote work goes on a break after thirty seconds without input, got %v", h.control.names())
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
	if h.control.count("start") != 1 {
		t.Fatalf("one pomodoro counts all useful work, got %v", h.control.names())
	}
	got, err := (&Service{Store: h.store, Tracker: h.tracker}).Session(context.Background(), *h.control.state.SessionID)
	if err != nil || len(got.Activities) != 2 || got.Activities[0].Activity != "Работа" || got.Activities[1].Activity != "Работа с ИИ и другое" {
		t.Fatalf("the pomodoro must hold both activities, largest first: %+v %v", got, err)
	}
	if task := h.control.state.Task; task == nil || task.ExternalID != "task-work" {
		t.Fatalf("the pomodoro takes the name of the work it mostly holds, got %+v (%v)", task, h.control.names())
	}
}

func TestPomodoroKeepsItsNameUntilAnotherActivityOutweighsIt(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(3*time.Minute, true)
	remoteWindow(h)
	h.run(2*time.Minute, true)
	if _, ok := h.control.find("retitle"); ok {
		t.Fatalf("two minutes of other work must not rename a pomodoro of three minutes of AI work, got %v", h.control.names())
	}
	h.run(2*time.Minute, true)
	retitle, ok := h.control.find("retitle")
	if !ok || retitle.binding.Task == nil || retitle.binding.Task.ExternalID != "task-work" {
		t.Fatalf("once remote work outweighs AI work the pomodoro is named after it, got %+v (%v)", retitle, h.control.names())
	}
	if h.control.count("retitle") != 1 {
		t.Fatalf("the name changes once, got %v", h.control.names())
	}
}

func TestResumedPomodoroOfAnotherTopicIsRenamedToTheWorkDone(t *testing.T) {
	h := newHarness(nil)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus, Task: &models.TaskRef{Source: "tasks", ExternalID: "task-job", TitleSnapshot: "Поиск работы"}}
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.sampler.sample.Window.AIAgent = "claude"
	h.run(30*time.Second, true)
	retitle, ok := h.control.find("retitle")
	if !ok || retitle.binding.Task == nil || retitle.binding.Task.ExternalID != "task-ai" {
		t.Fatalf("a pomodoro named after a topic nobody works on takes the name of the real work, got %+v (%v)", retitle, h.control.names())
	}
}

func TestAgentNodeMustFitItsCategory(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-typing", Summary: "Отладка помидора через Claude Code", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("code", "Помидор и оверлей таймера - Projects - Visual Studio Code")
	h.run(20*time.Second, true)
	if h.control.published.Activity != "Работа с ИИ и другое" {
		t.Fatalf("an AI verdict must not land on the typing node, got %+v", h.control.published)
	}
	agent.verdict = Verdict{Kind: models.ActivityUseful, Category: CategoryTyping, NodeID: "topic-typing", Detector: DetectorAgent}
	h.window("chrome", "Typing practice - keybr.com - Google Chrome")
	h.run(20*time.Second, true)
	if h.control.published.Activity != "Слепая печать" {
		t.Fatalf("a typing verdict keeps the typing node, got %+v", h.control.published)
	}
	agent.verdict = Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NewActivity: "Отладка таймера", Detector: DetectorAgent}
	h.window("code", "b.go - other - Visual Studio Code")
	h.run(60*time.Second, true)
	if h.control.published.Activity != "Работа с ИИ и другое" {
		t.Fatalf("an AI verdict uses the AI node instead of inventing a new activity, got %+v", h.control.published)
	}
}

func TestManuallyStartedPomodoroKeepsCountingOnOtherWork(t *testing.T) {
	h := newHarness(nil)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus, Task: &models.TaskRef{Source: "tasks", ExternalID: "task-ai"}}
	remoteWindow(h)
	h.run(3*time.Minute, true)
	if h.control.count("start") != 0 || h.control.count("pause") != 0 {
		t.Fatalf("other useful work must not start another pomodoro, got %v", h.control.names())
	}
	if task := h.control.state.Task; task == nil || task.ExternalID != "task-work" {
		t.Fatalf("the pomodoro is named after the work done in it, got %+v", task)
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
	h.run(62*time.Second, true)
	focusID := *h.control.state.SessionID
	h.run(3*time.Minute, false)
	if _, ok := h.control.find("take_break"); !ok {
		t.Fatalf("expected an idle break, got %v", h.control.names())
	}
	remoteWindow(h)
	h.run(10*time.Second, true)
	if got := h.control.names(); len(got) != 3 || got[2] != "start" || *h.control.state.SessionID != focusID {
		t.Fatalf("other useful work continues the same pomodoro, got %v", got)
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
	if h.control.count("start") != 1 || h.control.count("pause") != 0 {
		t.Fatalf("switching between useful activities must keep one pomodoro, got %v", h.control.names())
	}
	if task := h.control.state.Task; task == nil || task.ExternalID != "task-ai" {
		t.Fatalf("the pomodoro ends named after the work it mostly holds, got %+v (%v)", task, h.control.names())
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
	h.run(20*time.Second, true)
	if h.control.published.Activity != "Работа с ИИ и другое" {
		t.Fatalf("a short visit keeps the current activity, got %+v", h.control.published)
	}
	for _, s := range h.store.rows {
		if s.App == "powermode" {
			t.Fatalf("a short visit belongs to the current segment, got %+v", s)
		}
	}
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
	if st := h.control.published; st.Kind != models.ActivityUnknown || st.Category != CategorySystem || st.Activity != "" {
		t.Fatalf("a long stay in a system window is neither work nor rest, got %+v", st)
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
		{"Входящие (3 172) - Gmail - Google Chrome", "Входящие (3 171) - Gmail - Google Chrome"},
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

func TestMomentWithoutForegroundWindowIsNotIdle(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("expected auto start, got %v", h.control.names())
	}
	h.sampler.sample.Window = Window{}
	h.run(2*time.Second, true)
	if h.control.published.Kind != models.ActivityUseful {
		t.Fatalf("a moment without a foreground window keeps the current work, got %+v", h.control.published)
	}
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(10*time.Second, true)
	if _, ok := h.control.find("pause"); ok {
		t.Fatalf("switching windows must not pause the pomodoro, got %v", h.control.names())
	}
	if idle := h.store.byKind(models.ActivityIdle); len(idle) != 0 {
		t.Fatalf("no idle segment, got %+v", idle)
	}
	for _, s := range h.store.rows {
		if s.App != "code" {
			t.Fatalf("the moment without a window belongs to the current segment, got %+v", s)
		}
	}
}

func TestLockedScreenIsIdleAfterGrace(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(62*time.Second, true)
	lastInput := h.now
	h.sampler.sample.Window = Window{}
	h.sampler.sample.SecureDesktop = true
	h.run(6*time.Second, false)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatalf("a short secure desktop moment must not start a break, got %v", h.control.names())
	}
	h.run(6*time.Second, false)
	brk, ok := h.control.find("take_break")
	if !ok || !brk.at.Equal(lastInput) {
		t.Fatalf("a locked screen starts the break from the last input %v, got %+v (%v)", lastInput, brk, h.control.names())
	}
	if h.control.published.Kind != models.ActivityIdle {
		t.Fatalf("locked screen is idle, got %+v", h.control.published)
	}
}

func TestFocusMovingWithoutInputKeepsTheIdleThreshold(t *testing.T) {
	h := newHarness(nil)
	remoteWindow(h)
	h.run(62*time.Second, true)
	if _, ok := h.control.find("start"); !ok {
		t.Fatalf("expected the work pomodoro, got %v", h.control.names())
	}
	lastInput := h.now
	h.run(20*time.Second, false)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(8*time.Second, false)
	if _, ok := h.control.find("take_break"); ok {
		t.Fatalf("a window taking focus without input is not input, got %v", h.control.names())
	}
	h.run(4*time.Second, false)
	brk, ok := h.control.find("take_break")
	if !ok || !brk.at.Equal(lastInput) {
		t.Fatalf("thirty seconds after the last input the break starts, got %+v (%v)", brk, h.control.names())
	}
}

func TestEveryWindowIsAskedSeparately(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Summary: "андервольт ноутбука", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("code", "Разгон и андервольт ноут… - game-development - Visual Studio Code")
	h.run(10*time.Second, true)
	agent.verdict.Summary = "чат о помидоре"
	h.window("code", "Помидор и оверлей таймера - Projects - Visual Studio Code")
	h.run(10*time.Second, true)
	if agent.calls != 2 || h.control.published.Summary != "чат о помидоре" {
		t.Fatalf("another window of the same app is judged on its own, calls=%d status %+v", agent.calls, h.control.published)
	}
	h.window("code", "Разгон и андервольт ноут… - game-development - Visual Studio Code")
	h.run(10*time.Second, true)
	if agent.calls != 2 || h.control.published.Summary != "андервольт ноутбука" {
		t.Fatalf("a window seen a moment ago keeps its own verdict, calls=%d status %+v", agent.calls, h.control.published)
	}
}

func TestChangedWindowContentIsRechecked(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Summary: "первый вопрос", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("code", "Помидор и оверлей таймера - Projects - Visual Studio Code")
	h.run(10*time.Second, true)
	agent.verdict.Summary = "другая тема"
	frame := 0
	step := func(n int) {
		for i := 0; i < n; i++ {
			frame++
			thumb := make([]byte, thumbWidth*thumbHeight)
			for j := range thumb[:len(thumb)/10] {
				thumb[j] = byte(frame * 40)
			}
			h.sampler.thumb = thumb
			h.now = h.now.Add(2 * time.Second)
			h.typing()
			h.tracker.Tick(context.Background())
		}
	}
	step(50)
	if agent.calls != 1 {
		t.Fatalf("content is rechecked no sooner than two minutes, calls=%d", agent.calls)
	}
	step(20)
	if agent.calls != 2 || h.control.published.Summary != "другая тема" {
		t.Fatalf("changed content must be shown to the agent again, calls=%d status %+v", agent.calls, h.control.published)
	}
}

func TestUnknownWindowKeepsTheCurrentWorkUntilTheAgentAnswers(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryAI, NodeID: "topic-ai", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("code", "a.go - pomodoro - Visual Studio Code")
	h.run(20*time.Second, true)
	agent.verdict = Verdict{Kind: models.ActivityRest, Category: CategorySocial, Summary: "листает ленту", Detector: DetectorAgent}
	h.window("chrome", "Подборка (3 170) - Google Chrome")
	h.run(4*time.Second, true)
	if h.control.published.Kind != models.ActivityUseful || h.control.published.Activity != "Работа с ИИ и другое" {
		t.Fatalf("until the agent answers an unknown window keeps the current work, got %+v", h.control.published)
	}
	h.run(4*time.Second, true)
	if h.control.published.Kind != models.ActivityRest || h.control.published.Summary != "листает ленту" {
		t.Fatalf("the agent verdict replaces the carried one, got %+v", h.control.published)
	}
}

func TestUnfamiliarVideoIsNotRestUntilTheAgentSaysSo(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryScience, NewActivity: "Научпоп", Detector: DetectorAgent}}
	h := newHarness(agent)
	h.window("chrome", "Почему чёрные дыры испаряются - YouTube - Google Chrome")
	h.run(4*time.Second, true)
	if h.control.published.Kind != models.ActivityUnknown {
		t.Fatalf("nothing is decided before the answer, got %+v", h.control.published)
	}
	h.run(4*time.Second, true)
	if h.control.published.Kind != models.ActivityUnplanned {
		t.Fatalf("the agent decides, got %+v", h.control.published)
	}

	h = newHarness(nil)
	h.window("chrome", "Подборка приколов - YouTube - Google Chrome")
	h.run(4*time.Second, true)
	if h.control.published.Kind != models.ActivityRest {
		t.Fatalf("without the agent the rules decide, got %+v", h.control.published)
	}
}

func TestAutoBreakStartsOnRestWhenBreakIsDue(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	completeFocus(h)
	h.window("chrome", "Лента новостей — РБК - Google Chrome")
	h.run(32*time.Second, true)
	if _, ok := h.control.find("break"); !ok {
		t.Fatalf("expected auto break, got %v", h.control.names())
	}
}

func TestNoAutoBreakWhenDisabled(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoBreak = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	completeFocus(h)
	h.window("chrome", "Лента новостей — РБК - Google Chrome")
	h.run(40*time.Second, true)
	if _, ok := h.control.find("break"); ok {
		t.Fatal("break started with the checkbox off")
	}
	if !h.control.restShown {
		t.Fatal("the plaque is shown while the pomodoros are managed")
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

func TestAgentVerdictOutsideThePlan(t *testing.T) {
	agent := &fakeAgent{verdict: Verdict{
		Kind: models.ActivityUseful, Category: CategoryScience, NewActivity: "Научпоп",
		Summary: "смотрит лекцию", Topic: "Спортивная медицина / Реабилитация плеча",
		Detail: "Просмотр на YouTube полезного видео: Реабилитация после травмы плеча", Detector: DetectorAgent,
	}}
	h := newHarness(agent)
	h.window("chrome", "Реабилитация после травмы плеча - YouTube - Google Chrome")
	h.run(10*time.Second, true)
	if agent.calls != 1 || len(agent.last.Shot) == 0 || len(agent.last.Nodes) == 0 {
		t.Fatalf("agent must be called once with a screenshot and the tree: calls=%d", agent.calls)
	}
	h.run(2*time.Minute, true)
	if _, ok := h.control.find("start"); ok {
		t.Fatalf("an activity outside the plan starts no pomodoro, got %v", h.control.names())
	}
	st := h.control.published
	if st.Kind != models.ActivityUnplanned || st.Activity != "Научпоп" || st.Topic != "Спортивная медицина / Реабилитация плеча" ||
		st.Detail != "Просмотр на YouTube полезного видео: Реабилитация после травмы плеча" {
		t.Fatalf("status %+v", st)
	}
	segs := h.store.byKind(models.ActivityUnplanned)
	if len(segs) != 1 || segs[0].Topic != st.Topic || segs[0].Detail != st.Detail || segs[0].Category != CategoryScience {
		t.Fatalf("segment %+v", segs)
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
	if st := h.control.published; st.Kind != models.ActivityUseful || st.Topic != "Работа с ИИ и другое" {
		t.Fatalf("a matched node is planned work with its tree path as the topic, got %+v", st)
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
