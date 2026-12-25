package engine

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/store/memstore"
)

func interruptedByBreak(t *testing.T) (*memstore.Mem, *fakeClock, State) {
	t.Helper()
	e, mem, clock := newTestEngine(t, func(s *models.Settings) { s.AutoStartFocus, s.AutoStartBreak = true, true })
	focus, err := e.StartFocus(context.Background(), Binding{Label: strPtr("работа")})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(17 * time.Minute)
	if _, err := e.TakeBreak(context.Background(), clock.Now()); err != nil {
		t.Fatal(err)
	}
	return mem, clock, focus
}

func TestARestartDuringTheBreakKeepsTheInterruptedPomodoro(t *testing.T) {
	ctx := context.Background()
	mem, clock, focus := interruptedByBreak(t)
	clock.Advance(time.Minute)

	restarted := New(mem, clock)
	if err := restarted.InitAfterRestart(ctx); err != nil {
		t.Fatal(err)
	}
	if st := restarted.Snapshot(); st.Phase != PhaseShortBreak || !st.ResumesFocus {
		t.Fatalf("the break goes on and leads back to the pomodoro: %+v", st)
	}
	clock.Advance(4 * time.Minute)
	if err := restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if st := restarted.Snapshot(); st.Phase != PhaseFocus || *st.SessionID != *focus.SessionID || st.RemainingSeconds != 8*60 {
		t.Fatalf("the same pomodoro goes on after the break: %+v", st)
	}
}

func TestALongAbsenceDuringTheBreakKeepsTheInterruptedPomodoro(t *testing.T) {
	ctx := context.Background()
	mem, clock, focus := interruptedByBreak(t)
	lastSeen := clock.Now()
	clock.Advance(40 * time.Minute)

	restarted := New(mem, clock)
	if err := restarted.InitAfterAbsence(ctx, lastSeen); err != nil {
		t.Fatal(err)
	}
	if st := restarted.Snapshot(); st.SessionID != nil {
		t.Fatalf("nothing runs until the person is back: %+v", st)
	}
	id := restarted.InterruptedFocus(ctx)
	if id == nil || *id != *focus.SessionID {
		t.Fatalf("the interrupted pomodoro is remembered, got %v", id)
	}
}

func TestARunningPomodoroCutOffByALongAbsenceWaitsWhereItStopped(t *testing.T) {
	ctx := context.Background()
	e, mem, clock := newTestEngine(t, nil)
	focus, err := e.StartFocus(ctx, Binding{Label: strPtr("работа")})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(17 * time.Minute)
	lastSeen := clock.Now()
	clock.Advance(40 * time.Minute)

	restarted := New(mem, clock)
	if err := restarted.InitAfterAbsence(ctx, lastSeen); err != nil {
		t.Fatal(err)
	}
	id := restarted.InterruptedFocus(ctx)
	if st := restarted.Snapshot(); st.SessionID != nil || id == nil || *id != *focus.SessionID {
		t.Fatalf("the pomodoro waits for the person: %+v %v", st, id)
	}
	if _, err := restarted.SwitchFocus(ctx, id, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	if st := restarted.Snapshot(); *st.SessionID != *focus.SessionID || st.RemainingSeconds != 8*60 {
		t.Fatalf("the absence is not counted as work: %+v", st)
	}
	clock.Advance(8 * time.Minute)
	if err := restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	done, _ := mem.SessionByID(*focus.SessionID)
	if done.Outcome == nil || *done.Outcome != models.OutcomeCompleted || done.Credit() != models.FullCreditTwelfths {
		t.Fatalf("the finished pomodoro counts in full: %+v", done)
	}
}

func TestAPomodoroNobodyWasSeenInIsClosedAfterAnAbsence(t *testing.T) {
	ctx := context.Background()
	e, mem, clock := newTestEngine(t, nil)
	lastSeen := clock.Now().Add(-time.Hour)
	focus, err := e.StartFocus(ctx, Binding{})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(40 * time.Minute)
	restarted := New(mem, clock)
	if err := restarted.InitAfterAbsence(ctx, lastSeen); err != nil {
		t.Fatal(err)
	}
	s, _ := mem.SessionByID(*focus.SessionID)
	if s.Outcome == nil || *s.Outcome != models.OutcomeInterrupted || restarted.InterruptedFocus(ctx) != nil {
		t.Fatalf("there is no trace of work to keep: %+v", s)
	}
}

func TestOnlyThePomodoroABreakInterruptedIsTakenUpAfterARestart(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func(*testing.T, *Engine, *fakeClock){
		"paused by hand": func(t *testing.T, e *Engine, clock *fakeClock) {
			if _, err := e.Pause(ctx); err != nil {
				t.Fatal(err)
			}
		},
		"set aside for another one, which is finished": func(t *testing.T, e *Engine, clock *fakeClock) {
			if _, err := e.SwitchFocus(ctx, nil, nil, strPtr("второй"), 0); err != nil {
				t.Fatal(err)
			}
			clock.Advance(25 * time.Minute)
			if err := e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := e.StartBreak(ctx); err != nil {
				t.Fatal(err)
			}
		},
		"paused by hand after the work went through a break": func(t *testing.T, e *Engine, clock *fakeClock) {
			id := e.Snapshot().SessionID
			if _, err := e.TakeBreak(ctx, clock.Now()); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Minute)
			if _, err := e.SwitchFocus(ctx, id, nil, nil, 0); err != nil {
				t.Fatal(err)
			}
			clock.Advance(time.Minute)
			if _, err := e.Pause(ctx); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, before := range cases {
		t.Run(name, func(t *testing.T) {
			e, mem, clock := newTestEngine(t, nil)
			if _, err := e.StartFocus(ctx, Binding{Label: strPtr("первый")}); err != nil {
				t.Fatal(err)
			}
			clock.Advance(5 * time.Minute)
			before(t, e, clock)
			clock.Advance(time.Minute)
			restarted := New(mem, clock)
			if err := restarted.InitAfterRestart(ctx); err != nil {
				t.Fatal(err)
			}
			if id := restarted.InterruptedFocus(ctx); id != nil {
				t.Fatalf("no break interrupted it, got %v", id)
			}
		})
	}
}
