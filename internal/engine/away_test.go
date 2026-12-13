package engine

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestSleepDuringAFocus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pauses bool
		paused bool
		phase  Phase
	}{
		{"the tracker manages the pomodoros", true, true, PhaseFocus},
		{"a manual timer runs by the clock", false, false, PhaseIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, clock := newTestEngine(t, nil)
			e.SetAwayPolicy(func(models.Settings) bool { return tc.pauses })
			ctx := context.Background()
			if _, err := e.StartFocus(ctx, Binding{}); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 60; i++ {
				clock.Advance(time.Second)
				if err := e.Tick(ctx); err != nil {
					t.Fatal(err)
				}
			}
			clock.Advance(3 * time.Hour)
			if err := e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			st := e.Snapshot()
			if st.Phase != tc.phase || st.Paused != tc.paused || st.PausedAway != tc.paused {
				t.Fatalf("after the sleep: phase %s paused %v away %v", st.Phase, st.Paused, st.PausedAway)
			}
			if tc.paused && st.RemainingSeconds != 1500-60 {
				t.Fatalf("remaining %d, want the minute before the sleep only", st.RemainingSeconds)
			}
		})
	}
}

func TestShortGapBetweenTicksIsNotASleep(t *testing.T) {
	e, _, clock := newTestEngine(t, nil)
	e.SetAwayPolicy(func(models.Settings) bool { return true })
	ctx := context.Background()
	if _, err := e.StartFocus(ctx, Binding{}); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.Advance(90 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if st := e.Snapshot(); st.Paused || st.PausedAway {
		t.Fatalf("paused after 90 s: %+v", st)
	}
}

func TestWorkBeforeTheStartIsCredited(t *testing.T) {
	ctx := context.Background()
	t.Run("the start is moved back", func(t *testing.T) {
		e, _, clock := newTestEngine(t, nil)
		began := clock.Now()
		clock.Advance(time.Minute)
		e.CreditWork(began)
		st, err := e.StartFocus(ctx, Binding{})
		if err != nil {
			t.Fatal(err)
		}
		if st.RemainingSeconds != 1500-60 {
			t.Fatalf("remaining %d, want 1440", st.RemainingSeconds)
		}
	})
	t.Run("not into the previous pomodoro", func(t *testing.T) {
		e, _, clock := newTestEngine(t, nil)
		if _, err := e.StartFocus(ctx, Binding{}); err != nil {
			t.Fatal(err)
		}
		began := clock.Now()
		clock.Advance(50 * time.Second)
		if _, err := e.Stop(ctx, ""); err != nil {
			t.Fatal(err)
		}
		clock.Advance(10 * time.Second)
		e.CreditWork(began)
		st, err := e.StartFocus(ctx, Binding{})
		if err != nil {
			t.Fatal(err)
		}
		if st.RemainingSeconds != 1500-10 {
			t.Fatalf("remaining %d, want 1490", st.RemainingSeconds)
		}
	})
	t.Run("used once", func(t *testing.T) {
		e, _, clock := newTestEngine(t, nil)
		e.CreditWork(clock.Now().Add(-time.Minute))
		if _, err := e.StartFocus(ctx, Binding{}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Stop(ctx, ""); err != nil {
			t.Fatal(err)
		}
		st, err := e.StartFocus(ctx, Binding{})
		if err != nil {
			t.Fatal(err)
		}
		if st.RemainingSeconds != 1500 {
			t.Fatalf("remaining %d, want 1500", st.RemainingSeconds)
		}
	})
}
