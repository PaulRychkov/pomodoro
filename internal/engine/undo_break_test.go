package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestUndoBreakGivesItsTimeToTheNextPomodoro(t *testing.T) {
	e, mem, clock := newTestEngine(t, func(s *models.Settings) {
		s.AutoStartBreak = true
		s.FocusDurationSeconds = 60
		s.ShortBreakSeconds = 300
	})
	ctx := context.Background()
	if _, err := e.StartFocus(ctx, Binding{Label: strPtr("работа")}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(60 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	brk := e.Snapshot()
	if brk.Phase != PhaseShortBreak || brk.SessionID == nil || brk.StartedAt == nil {
		t.Fatalf("the break must start on its own: %+v", brk)
	}
	breakStart := *brk.StartedAt
	clock.Advance(12 * time.Second)

	st, err := e.UndoBreak(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.SessionID != nil || st.NextPhase != PhaseFocus || st.CompletedToday != 1 {
		t.Fatalf("after the undo nothing runs and the finished pomodoro stays counted: %+v", st)
	}
	if _, ok := mem.SessionByID(*brk.SessionID); ok {
		t.Fatal("the undone break must not stay in the history")
	}

	if _, err := e.SwitchFocus(ctx, nil, nil, strPtr("работа"), 0); err != nil {
		t.Fatal(err)
	}
	focus := e.Snapshot()
	if focus.Phase != PhaseFocus || focus.StartedAt == nil || !focus.StartedAt.Equal(breakStart) || focus.RemainingSeconds != 48 {
		t.Fatalf("the 12 seconds of the undone break belong to the new pomodoro: %+v", focus)
	}
	clock.Advance(48 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if done := e.Snapshot(); done.CompletedToday != 2 || done.Phase != PhaseShortBreak {
		t.Fatalf("the credited pomodoro ends 12 seconds earlier: %+v", done)
	}
}

func TestUndoBreakGivesItsTimeToTheResumedPomodoro(t *testing.T) {
	e, mem, clock := newTestEngine(t, nil)
	ctx := context.Background()
	focus, _ := e.StartFocus(ctx, Binding{Label: strPtr("работа")})
	clock.Advance(10 * time.Minute)
	if _, err := e.TakeBreak(ctx, clock.Now()); err != nil {
		t.Fatal(err)
	}
	clock.Advance(15 * time.Second)
	if _, err := e.UndoBreak(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SwitchFocus(ctx, focus.SessionID, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	st := e.Snapshot()
	if st.Phase != PhaseFocus || *st.SessionID != *focus.SessionID || st.PausedTotal != 0 || st.RemainingSeconds != 1500-615 {
		t.Fatalf("the same pomodoro goes on and the 15 seconds count as work: %+v", st)
	}
	if len(mem.AllSessions()) != 1 {
		t.Fatalf("only the pomodoro stays: %+v", mem.AllSessions())
	}
}

func TestUndoBreakRefusesARealBreak(t *testing.T) {
	e, _, clock := newTestEngine(t, func(s *models.Settings) {
		s.AutoStartBreak = true
		s.FocusDurationSeconds = 60
	})
	ctx := context.Background()
	if _, err := e.UndoBreak(ctx); !errors.Is(err, ErrNoBreakToUndo) {
		t.Fatalf("nothing runs: %v", err)
	}
	focus, _ := e.StartFocus(ctx, Binding{Label: strPtr("работа")})
	if _, err := e.UndoBreak(ctx); !errors.Is(err, ErrNoBreakToUndo) {
		t.Fatalf("a running pomodoro is not a break: %v", err)
	}
	clock.Advance(60 * time.Second)
	_ = e.Tick(ctx)
	clock.Advance(maxBreakUndo + time.Second)
	if _, err := e.UndoBreak(ctx); !errors.Is(err, ErrNoBreakToUndo) {
		t.Fatalf("a break that has really been going on stays: %v", err)
	}
	if st := e.Snapshot(); st.Phase != PhaseShortBreak || st.SessionID == nil || *st.SessionID == *focus.SessionID {
		t.Fatalf("break must keep running: %+v", st)
	}
}

func TestStaleWorkCreditIsNotUsed(t *testing.T) {
	e, _, clock := newTestEngine(t, func(s *models.Settings) {
		s.AutoStartBreak = true
		s.FocusDurationSeconds = 60
	})
	ctx := context.Background()
	_, _ = e.StartFocus(ctx, Binding{Label: strPtr("работа")})
	clock.Advance(60 * time.Second)
	_ = e.Tick(ctx)
	clock.Advance(5 * time.Second)
	if _, err := e.UndoBreak(ctx); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if _, err := e.StartFocus(ctx, Binding{Label: strPtr("работа")}); err != nil {
		t.Fatal(err)
	}
	if st := e.Snapshot(); st.StartedAt == nil || !st.StartedAt.Equal(clock.Now()) {
		t.Fatalf("an hour later the pomodoro starts now: %+v", st)
	}
}
