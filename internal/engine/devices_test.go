package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/store/memstore"
)

func phoneEngine(t *testing.T, mem *memstore.Mem, clock *fakeClock) *Engine {
	t.Helper()
	e := New(mem, clock)
	e.SetDevice(models.DevicePhone)
	if err := e.Init(context.Background()); err != nil {
		t.Fatalf("init: %v", err)
	}
	return e
}

func focusSession(t *testing.T, mem *memstore.Mem, clock *fakeClock, device string, pausedAt *time.Time) uuid.UUID {
	t.Helper()
	s := &models.Session{
		ID: uuid.New(), Kind: models.KindFocus, StartedAt: clock.Now().Add(-5 * time.Minute),
		PlannedDurationSeconds: 1500, Label: strPtr("Английский"), Device: device, PausedAt: pausedAt,
	}
	if err := mem.Sessions().Create(context.Background(), s); err != nil {
		t.Fatalf("create: %v", err)
	}
	return s.ID
}

func sessionOf(t *testing.T, mem *memstore.Mem, id uuid.UUID) models.Session {
	t.Helper()
	s, err := mem.Sessions().Get(context.Background(), id)
	if err != nil || s == nil {
		t.Fatalf("get %s: %v %v", id, s, err)
	}
	return *s
}

func TestSessionsOfAnotherDeviceSurviveStartAndMidnight(t *testing.T) {
	ctx := context.Background()
	mem, clock := memstore.New(), newFakeClock()
	laptop := focusSession(t, mem, clock, "", nil)
	e := phoneEngine(t, mem, clock)
	if s := sessionOf(t, mem, laptop); s.EndedAt != nil || s.Outcome != nil {
		t.Fatalf("start of the phone closed the laptop session: %+v", s)
	}
	clock.Advance(24 * time.Hour)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if s := sessionOf(t, mem, laptop); s.EndedAt != nil || s.Outcome != nil {
		t.Fatalf("midnight on the phone closed the laptop session: %+v", s)
	}
}

func TestOwnHangingSessionIsInterruptedAtStart(t *testing.T) {
	mem, clock := memstore.New(), newFakeClock()
	own := focusSession(t, mem, clock, models.DevicePhone, nil)
	phoneEngine(t, mem, clock)
	if s := sessionOf(t, mem, own); s.Outcome == nil || *s.Outcome != models.OutcomeInterrupted {
		t.Fatalf("%+v", s)
	}
}

func TestStartedSessionsCarryTheDevice(t *testing.T) {
	ctx := context.Background()
	mem, clock := memstore.New(), newFakeClock()
	e := phoneEngine(t, mem, clock)
	st, err := e.StartFocus(ctx, Binding{Label: strPtr("Английский")})
	if err != nil {
		t.Fatal(err)
	}
	if s := sessionOf(t, mem, *st.SessionID); s.Device != models.DevicePhone {
		t.Fatalf("focus: %+v", s)
	}
	clock.Advance(10 * time.Minute)
	if st, err = e.TakeBreak(ctx, clock.Now()); err != nil {
		t.Fatal(err)
	}
	if s := sessionOf(t, mem, *st.SessionID); s.Device != models.DevicePhone {
		t.Fatalf("break: %+v", s)
	}
}

func TestContinuingASessionOfAnotherDevice(t *testing.T) {
	ctx := context.Background()
	mem, clock := memstore.New(), newFakeClock()
	pausedAt := clock.Now().Add(-time.Minute)
	parked := focusSession(t, mem, clock, "", &pausedAt)
	e := phoneEngine(t, mem, clock)
	id, err := e.SwitchFocus(ctx, &parked, nil, strPtr("Английский"), 0)
	if err != nil || id == nil || *id != parked {
		t.Fatalf("continue the parked one: %v %v", id, err)
	}
	if s := sessionOf(t, mem, parked); s.Device != models.DevicePhone || s.PausedAt != nil {
		t.Fatalf("the phone must own it now: %+v", s)
	}

	mem = memstore.New()
	running := focusSession(t, mem, clock, "", nil)
	e = phoneEngine(t, mem, clock)
	if _, err := e.SwitchFocus(ctx, &running, nil, strPtr("Английский"), 0); !errors.Is(err, ErrRunsElsewhere) {
		t.Fatalf("a session running on the laptop: %v", err)
	}
}

func TestRefreshDaySeesOtherDevices(t *testing.T) {
	ctx := context.Background()
	mem, clock := memstore.New(), newFakeClock()
	e := phoneEngine(t, mem, clock)
	var reasons []string
	e.SetNotifier(func(_ State, reason string) { reasons = append(reasons, reason) })
	focusSession(t, mem, clock, "", nil)
	if err := e.RefreshDay(ctx); err != nil {
		t.Fatal(err)
	}
	st := e.Snapshot()
	if st.Elsewhere == nil || st.Elsewhere.Device != "" || st.Elsewhere.RemainingSeconds != 1200 || st.SessionID != nil {
		t.Fatalf("%+v", st.Elsewhere)
	}
	done := focusSession(t, mem, clock, "", nil)
	s := sessionOf(t, mem, done)
	end, outcome := clock.Now(), models.OutcomeCompleted
	s.EndedAt, s.Outcome = &end, &outcome
	if err := mem.Sessions().Save(ctx, &s); err != nil {
		t.Fatal(err)
	}
	if err := e.RefreshDay(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.RefreshDay(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.Snapshot().CompletedToday; got != 1 {
		t.Fatalf("completed today %d", got)
	}
	if len(reasons) != 2 {
		t.Fatalf("reasons %v, want one notice per change", reasons)
	}
	clock.Advance(30 * time.Minute)
	if e.Snapshot().Elsewhere != nil {
		t.Fatal("a session past its end is not shown")
	}
}
