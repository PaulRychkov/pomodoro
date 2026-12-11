package plan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

type fixtureClock struct{ f *serviceFixture }

func (c fixtureClock) Now() time.Time { return c.f.now }

func withEngine(t *testing.T, f *serviceFixture) *engine.Engine {
	t.Helper()
	s, _ := f.st.Settings().Get(context.Background())
	s.AutoStartBreak = false
	if err := f.st.Settings().Save(context.Background(), &s); err != nil {
		t.Fatal(err)
	}
	eng := engine.New(f.st, fixtureClock{f})
	if err := eng.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	eng.SetDurationProvider(f.svc.SlotDurations)
	eng.SetBlocksProvider(f.svc.Blocks)
	f.svc.Focus = eng
	f.svc.Completed = func() int { return eng.Snapshot().CompletedToday }
	return eng
}

func (f *serviceFixture) advance(d time.Duration) { f.now = f.now.Add(d) }

func slotTitle(v SlotView) string {
	if v.Task != nil {
		return v.Task.ExternalID
	}
	if v.Label != nil {
		return *v.Label
	}
	return ""
}

func startSlot(t *testing.T, f *serviceFixture, idx int) {
	t.Helper()
	if err := f.svc.StartSlot(context.Background(), idx); err != nil {
		t.Fatalf("start slot %d: %v", idx, err)
	}
}

func elapsedOf(v SlotView) int {
	if v.ElapsedSeconds == nil {
		return -1
	}
	return *v.ElapsedSeconds
}

func TestStartSlotParksCurrentAndPullsChosenToNow(t *testing.T) {
	f := newFixture(t, "08:00")
	eng := withEngine(t, f)
	before := f.day(t, false)
	if len(before) < 5 {
		t.Fatalf("plan is too short: %d", len(before))
	}
	for _, v := range before {
		if v.ElapsedSeconds != nil || v.SessionState != "" {
			t.Fatalf("never started slot %d must show no time, got %+v", v.Idx, v)
		}
	}
	first, chosen := slotTitle(before[0]), slotTitle(before[3])

	startSlot(t, f, 0)
	f.advance(10 * time.Minute)
	views := f.day(t, false)
	if views[0].SessionState != SessionRunning || elapsedOf(views[0]) != 600 {
		t.Fatalf("slot 0 must run for 10 minutes: %+v", views[0])
	}

	startSlot(t, f, 3)
	views = f.day(t, false)
	if slotTitle(views[0]) != chosen || views[0].SessionState != SessionRunning || elapsedOf(views[0]) != 0 {
		t.Fatalf("chosen slot must move to the current position and run: %+v", views[0])
	}
	if slotTitle(views[1]) != first || views[1].SessionState != SessionPaused || elapsedOf(views[1]) != 600 {
		t.Fatalf("previous slot must wait right after it, paused at 10 minutes: %+v", views[1])
	}
	if views[1].RemainingSeconds == nil || *views[1].RemainingSeconds <= 0 {
		t.Fatalf("paused slot must report remaining time: %+v", views[1])
	}
	for _, v := range views[2:] {
		if v.ElapsedSeconds != nil {
			t.Fatalf("slot %d never started but shows time %d", v.Idx, *v.ElapsedSeconds)
		}
	}
	st := eng.Snapshot()
	if st.Phase != engine.PhaseFocus || st.Task == nil || st.Task.ExternalID != chosen {
		t.Fatalf("engine must run the chosen task: %+v", st)
	}

	f.advance(4 * time.Minute)
	startSlot(t, f, 1)
	views = f.day(t, false)
	if slotTitle(views[0]) != first || views[0].SessionState != SessionRunning || elapsedOf(views[0]) != 600 {
		t.Fatalf("parked slot must come back and continue from 10 minutes: %+v", views[0])
	}
	if slotTitle(views[1]) != chosen || views[1].SessionState != SessionPaused || elapsedOf(views[1]) != 240 {
		t.Fatalf("interrupted slot must wait paused at 4 minutes: %+v", views[1])
	}

	remaining := eng.Snapshot().RemainingSeconds
	f.advance(time.Duration(remaining) * time.Second)
	if err := eng.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	views = f.day(t, false)
	if !views[0].Done || views[0].SessionState != SessionDone || elapsedOf(views[0]) <= 600 {
		t.Fatalf("completed slot must be done with its focus time: %+v", views[0])
	}
	if views[1].SessionState != SessionPaused || elapsedOf(views[1]) != 240 {
		t.Fatalf("parked slot must stay parked after another completes: %+v", views[1])
	}

	startSlot(t, f, 1)
	if st := eng.Snapshot(); st.Phase != engine.PhaseFocus || st.Paused || st.Task == nil || st.Task.ExternalID != chosen {
		t.Fatalf("starting the next slot must resume its parked focus: %+v", st)
	}
	if views = f.day(t, false); elapsedOf(views[1]) != 240 || views[1].SessionState != SessionRunning {
		t.Fatalf("resumed slot must keep its time: %+v", views[1])
	}
}

func TestSkipBreakStartsTheTopicJustFinished(t *testing.T) {
	f := newFixture(t, "08:00")
	eng := withEngine(t, f)
	ctx := context.Background()
	if err := f.svc.SkipBreak(ctx); !errors.Is(err, ErrNoBreak) {
		t.Fatalf("nothing to skip while idle, got %v", err)
	}
	before := f.day(t, false)
	k := -1
	for i := 1; i < len(before); i++ {
		if slotTitle(before[i]) != slotTitle(before[0]) {
			k = i
			break
		}
	}
	if k < 0 {
		t.Fatal("the plan needs two different topics")
	}
	chosen := slotTitle(before[k])
	startSlot(t, f, k)
	if err := f.svc.SkipBreak(ctx); !errors.Is(err, ErrNoBreak) {
		t.Fatalf("nothing to skip during a focus, got %v", err)
	}
	f.advance(15 * time.Minute)
	if _, err := eng.Stop(ctx, models.OutcomeCompleted); err != nil {
		t.Fatal(err)
	}
	if st := eng.Snapshot(); st.Phase == engine.PhaseIdle {
		if _, err := eng.StartBreak(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if st := eng.Snapshot(); st.Phase != engine.PhaseShortBreak {
		t.Fatalf("a break must run after the partial finish: %+v", st)
	}
	views := f.day(t, false)
	if slotTitle(views[1]) == chosen {
		t.Fatalf("the next slot must hold another topic for this test: %s", chosen)
	}
	f.advance(time.Minute)
	if err := f.svc.SkipBreak(ctx); err != nil {
		t.Fatal(err)
	}
	st := eng.Snapshot()
	if st.Phase != engine.PhaseFocus || st.Task == nil || st.Task.ExternalID != chosen {
		t.Fatalf("skipping the break must start the same topic %s, got %+v", chosen, st)
	}
	if st.CompletedToday != 1 {
		t.Fatalf("the finished pomodoro stays counted: %+v", st)
	}
	views = f.day(t, false)
	if slotTitle(views[1]) != chosen || views[1].SessionState != SessionRunning {
		t.Fatalf("the slot of that topic is pulled to now and runs: %+v", views[1])
	}
}
func TestSkippingAnIdleBreakContinuesTheInterruptedPomodoro(t *testing.T) {
	f := newFixture(t, "08:00")
	eng := withEngine(t, f)
	ctx := context.Background()
	f.day(t, false)
	startSlot(t, f, 0)
	focus := *eng.Snapshot().SessionID
	f.advance(10 * time.Minute)
	brk, err := eng.TakeBreak(ctx, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.advance(time.Minute)
	if err := f.svc.SkipBreak(ctx); err != nil {
		t.Fatal(err)
	}
	st := eng.Snapshot()
	if st.Phase != engine.PhaseFocus || *st.SessionID != focus || st.PausedTotal != 60 {
		t.Fatalf("skipping the break continues the same pomodoro: %+v", st)
	}
	dropped, _ := f.st.Sessions().Get(ctx, *brk.SessionID)
	if dropped == nil || dropped.EndedAt == nil {
		t.Fatalf("the skipped break is closed: %+v", dropped)
	}
	if v := f.day(t, false)[0]; v.SessionState != SessionRunning {
		t.Fatalf("the slot of the pomodoro runs again: %+v", v)
	}
}

func TestRefreshKeepsParkedSlot(t *testing.T) {
	f := newFixture(t, "08:00")
	withEngine(t, f)
	before := f.day(t, false)
	startSlot(t, f, 0)
	f.advance(3 * time.Minute)
	startSlot(t, f, 2)
	parkedTitle := slotTitle(before[0])

	views := f.day(t, true)
	if slotTitle(views[1]) != parkedTitle || views[1].SessionState != SessionPaused || elapsedOf(views[1]) != 180 {
		t.Fatalf("rebuild must keep the parked slot with its session: %+v", views[1])
	}
	if slotTitle(views[0]) != slotTitle(before[2]) || views[0].SessionState != SessionRunning {
		t.Fatalf("rebuild must keep the running slot: %+v", views[0])
	}
}

func TestStartSlotRejectsDoneAndMissing(t *testing.T) {
	f := newFixture(t, "09:00")
	f.focusDone(t, "08:00", 25)
	withEngine(t, f)
	views := f.day(t, false)
	if err := f.svc.StartSlot(context.Background(), 0); !errors.Is(err, ErrSlotDone) {
		t.Fatalf("done slot: err = %v, want ErrSlotDone", err)
	}
	if err := f.svc.StartSlot(context.Background(), len(views)+5); !errors.Is(err, ErrSlotNotFound) {
		t.Fatalf("missing slot: err = %v, want ErrSlotNotFound", err)
	}
	if !views[0].Done || views[0].SessionState != SessionDone || elapsedOf(views[0]) != 1500 {
		t.Fatalf("legacy done slot must show its focus time: %+v", views[0])
	}
}

func TestLinkActiveInsertsOutsideStartBeforeParkedSlot(t *testing.T) {
	f := newFixture(t, "08:00")
	eng := withEngine(t, f)
	before := f.day(t, false)
	parkedTitle := slotTitle(before[0])
	startSlot(t, f, 0)
	f.advance(5 * time.Minute)
	startSlot(t, f, 1)
	f.advance(time.Duration(eng.Snapshot().RemainingSeconds) * time.Second)
	if err := eng.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	views := f.day(t, false)
	if views[1].SessionState != SessionPaused || slotTitle(views[1]) != parkedTitle {
		t.Fatalf("parked slot must now be the current one: %+v", views[1])
	}

	st, err := eng.StartFocus(context.Background(), engine.Binding{Label: strPtr("из MCP")})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.LinkActive(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, _ := f.st.Plans().ListDay(context.Background(), "2026-10-05")
	if rows[1].SessionID == nil || *rows[1].SessionID != *st.SessionID {
		t.Fatalf("outside start must take the current slot, got %v", rows[1].SessionID)
	}
	views = f.day(t, false)
	if views[1].SessionState != SessionRunning || slotTitle(views[1]) != slotTitle(before[2]) {
		t.Fatalf("outside start must take the next fresh slot content: %+v", views[1])
	}
	if views[2].SessionState != SessionPaused || slotTitle(views[2]) != parkedTitle || elapsedOf(views[2]) != 300 {
		t.Fatalf("parked slot must wait right after the outside start: %+v", views[2])
	}
	if err := f.svc.LinkActive(context.Background()); err != nil {
		t.Fatal(err)
	}
	again, _ := f.st.Plans().ListDay(context.Background(), "2026-10-05")
	if *again[1].SessionID != *st.SessionID || *again[2].SessionID != *rows[2].SessionID {
		t.Fatalf("linking twice must not move anything")
	}
}

func TestMoveContentKeepsLayout(t *testing.T) {
	rows := make([]models.PlanSlot, 5)
	for i := range rows {
		start, label := 480+30*i, string(rune('a'+i))
		focus := (20 + i) * 60
		rows[i] = models.PlanSlot{Idx: i, StartMin: &start, Label: &label, FocusSeconds: &focus}
	}
	sid := uuid.New()
	rows[3].SessionID = &sid
	moveContent(rows, 3, 1)
	want := []string{"a", "d", "b", "c", "e"}
	for i, sl := range rows {
		if *sl.Label != want[i] || *sl.StartMin != 480+30*i || sl.Idx != i {
			t.Fatalf("row %d = %s at %d, want %s at %d", i, *sl.Label, *sl.StartMin, want[i], 480+30*i)
		}
	}
	if rows[1].SessionID == nil || *rows[1].SessionID != sid || rows[3].SessionID != nil {
		t.Fatalf("session link must travel with the content")
	}
	if *rows[1].FocusSeconds != 23*60 {
		t.Fatalf("focus length must travel with the content, got %d", *rows[1].FocusSeconds)
	}
	if shiftedPosition(2, 3, 1) != 3 || shiftedPosition(3, 3, 1) != 1 || shiftedPosition(4, 3, 1) != 4 || shiftedPosition(0, 3, 1) != 0 {
		t.Fatalf("shiftedPosition does not follow moveContent")
	}
}

func strPtr(s string) *string { return &s }

func TestStartSlotNeverRunsLongerThanTheSettingsFocus(t *testing.T) {
	f := newFixture(t, "05:30")
	eng := withEngine(t, f)
	f.day(t, false)
	f.settings.FocusDurationSeconds = 60
	startSlot(t, f, 0)
	if st := eng.Snapshot(); st.PlannedSeconds != 60 {
		t.Fatalf("slot started for %d s, the settings allow 60", st.PlannedSeconds)
	}
}
