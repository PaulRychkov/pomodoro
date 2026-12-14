package engine

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func chained(t *testing.T, nobody *bool) (*Engine, func(time.Duration), State, *fakeClock) {
	t.Helper()
	e, _, clock := newTestEngine(t, func(s *models.Settings) { s.AutoStartFocus, s.AutoStartBreak = true, true })
	e.SetPresence(func() bool { return e.Settings().AutoStartFocus && *nobody })
	focus, err := e.StartFocus(context.Background(), Binding{Label: strPtr("работа")})
	if err != nil {
		t.Fatal(err)
	}
	pass := func(d time.Duration) {
		clock.Advance(d)
		if err := e.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return e, pass, focus, clock
}

func TestNoPomodoroStartsAfterABreakWhileNobodyIsThere(t *testing.T) {
	nobody := true
	e, pass, focus, clock := chained(t, &nobody)
	ctx := context.Background()
	pass(10 * time.Minute)
	if _, err := e.TakeBreak(ctx, clock.Now().Add(-30*time.Second)); err != nil {
		t.Fatal(err)
	}
	pass(5 * time.Minute)
	pass(3 * time.Hour)
	st := e.Snapshot()
	if st.SessionID != nil || !st.AwaitsReturn || st.CompletedToday != 0 {
		t.Fatalf("the pomodoro waits for the person: %+v", st)
	}
	id := e.InterruptedFocus(ctx)
	if id == nil || *id != *focus.SessionID {
		t.Fatalf("the interrupted pomodoro is remembered, got %v", id)
	}
	if _, err := e.SwitchFocus(ctx, id, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	if st := e.Snapshot(); st.Phase != PhaseFocus || st.AwaitsReturn || st.RemainingSeconds != 1500-570 {
		t.Fatalf("the same pomodoro goes on after the return: %+v", st)
	}
}

func TestNoNewPomodoroStartsAfterAFinishedOneWhileNobodyIsThere(t *testing.T) {
	nobody := true
	e, pass, _, _ := chained(t, &nobody)
	pass(25 * time.Minute)
	if st := e.Snapshot(); st.Phase != PhaseShortBreak || st.CompletedToday != 1 {
		t.Fatalf("the finished pomodoro is followed by its break: %+v", st)
	}
	pass(5 * time.Minute)
	if st := e.Snapshot(); st.SessionID != nil || !st.AwaitsReturn {
		t.Fatalf("the next pomodoro waits: %+v", st)
	}
	if _, err := e.Stop(context.Background(), ""); err == nil {
		t.Fatal("there is nothing to stop")
	}
	if _, err := e.StartFocus(context.Background(), Binding{}); err != nil {
		t.Fatal(err)
	}
	if st := e.Snapshot(); st.AwaitsReturn {
		t.Fatalf("a manual start ends the waiting: %+v", st)
	}
}

func TestAPomodoroNobodyCameToIsWithdrawn(t *testing.T) {
	nobody := false
	e, pass, _, clock := chained(t, &nobody)
	ctx := context.Background()
	pass(25 * time.Minute)
	lastInput := clock.Now().Add(4 * time.Minute)
	pass(5 * time.Minute)
	fresh := e.Snapshot()
	if fresh.Phase != PhaseFocus {
		t.Fatalf("the person was there, so the next pomodoro starts: %+v", fresh)
	}
	clock.Advance(10 * time.Second)
	st, err := e.TakeBreak(ctx, lastInput)
	if err != nil {
		t.Fatal(err)
	}
	if st.SessionID != nil || !st.AwaitsReturn {
		t.Fatalf("a pomodoro without a single input is withdrawn: %+v", st)
	}
	if s, err := e.store.Sessions().Get(ctx, *fresh.SessionID); err != nil || s != nil {
		t.Fatalf("the withdrawn pomodoro stays in the history: %+v %v", s, err)
	}
}

func TestAResumedPomodoroNobodyCameToWaitsWhereItStopped(t *testing.T) {
	nobody := false
	e, pass, focus, clock := chained(t, &nobody)
	ctx := context.Background()
	pass(10 * time.Minute)
	lastInput := clock.Now()
	if _, err := e.TakeBreak(ctx, lastInput); err != nil {
		t.Fatal(err)
	}
	pass(5 * time.Minute)
	if st := e.Snapshot(); st.Phase != PhaseFocus || *st.SessionID != *focus.SessionID {
		t.Fatalf("the interrupted pomodoro goes on: %+v", st)
	}
	clock.Advance(20 * time.Minute)
	if _, err := e.TakeBreak(ctx, lastInput); err != nil {
		t.Fatal(err)
	}
	if st := e.Snapshot(); st.SessionID != nil || !st.AwaitsReturn || st.CompletedToday != 0 {
		t.Fatalf("no time without a person is counted: %+v", st)
	}
	s, err := e.store.Sessions().Get(ctx, *focus.SessionID)
	if err != nil || s == nil || s.PausedAt == nil || s.FocusSecondsAt(clock.Now()) != 600 {
		t.Fatalf("only the ten minutes of work stay: %+v %v", s, err)
	}
}

func TestInputAfterAnAutomaticStartKeepsThePomodoro(t *testing.T) {
	nobody := false
	e, pass, _, clock := chained(t, &nobody)
	ctx := context.Background()
	pass(25 * time.Minute)
	pass(5 * time.Minute)
	fresh := e.Snapshot()
	clock.Advance(2 * time.Minute)
	st, err := e.TakeBreak(ctx, clock.Now().Add(-30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != PhaseShortBreak || !st.ResumesFocus {
		t.Fatalf("work after the start makes an ordinary break: %+v", st)
	}
	if id := e.InterruptedFocus(ctx); id == nil || *id != *fresh.SessionID {
		t.Fatalf("the worked pomodoro waits, got %v", id)
	}
}
