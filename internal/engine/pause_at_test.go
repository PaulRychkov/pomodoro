package engine

import (
	"context"
	"testing"
	"time"
)

func TestPauseAtBackdatesToLastInput(t *testing.T) {
	e, _, clock := newTestEngine(t, nil)
	ctx := context.Background()
	st, err := e.StartFocus(ctx, Binding{Label: strPtr("код")})
	if err != nil {
		t.Fatal(err)
	}
	start := clock.Now()
	clock.Advance(10 * time.Minute)
	lastInput := start.Add(7 * time.Minute)
	st, err = e.PauseAt(ctx, *st.SessionID, lastInput)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Paused || !st.PausedAt.Equal(lastInput) {
		t.Fatalf("pause must start at the last input: %+v", st.PausedAt)
	}
	if st.RemainingSeconds != 25*60-7*60 {
		t.Fatalf("idle minutes must not count as focus, remaining=%d", st.RemainingSeconds)
	}
	clock.Advance(time.Minute)
	st, err = e.Resume(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.PausedTotal != 4*60 || st.RemainingSeconds != 18*60 {
		t.Fatalf("paused total %d remaining %d", st.PausedTotal, st.RemainingSeconds)
	}
}

func TestPauseAtNeverReachesBeforeLastResume(t *testing.T) {
	e, _, clock := newTestEngine(t, nil)
	ctx := context.Background()
	st, _ := e.StartFocus(ctx, Binding{})
	id := *st.SessionID
	start := clock.Now()
	clock.Advance(2 * time.Minute)
	if _, err := e.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	clock.Advance(3 * time.Minute)
	if _, err := e.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	resumedAt := clock.Now()
	clock.Advance(4 * time.Minute)
	st, err := e.PauseAt(ctx, id, start.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !st.PausedAt.Equal(resumedAt) {
		t.Fatalf("pause must not overlap the previous pause: got %v want %v", st.PausedAt, resumedAt)
	}
	future := clock.Now().Add(time.Hour)
	e2, _, clock2 := newTestEngine(t, nil)
	st2, _ := e2.StartFocus(ctx, Binding{})
	clock2.Advance(time.Minute)
	st2, err = e2.PauseAt(ctx, *st2.SessionID, future)
	if err != nil || !st2.PausedAt.Equal(clock2.Now()) {
		t.Fatalf("future pause clamps to now: %v %v", st2.PausedAt, err)
	}
}

func TestPauseAtRejectsOtherSession(t *testing.T) {
	e, _, clock := newTestEngine(t, nil)
	ctx := context.Background()
	st, _ := e.StartFocus(ctx, Binding{})
	id := *st.SessionID
	if _, err := e.Stop(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PauseAt(ctx, id, clock.Now()); err != ErrNotActive {
		t.Fatalf("expected ErrNotActive, got %v", err)
	}
}
