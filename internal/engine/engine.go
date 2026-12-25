package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/store"
)

var (
	ErrSessionActive   = errors.New("session already active")
	ErrNoActiveSession = errors.New("no active session")
	ErrAlreadyPaused   = errors.New("session already paused")
	ErrNotPaused       = errors.New("session is not paused")
	ErrNotFound        = errors.New("session not found")
	ErrNotActive       = errors.New("session is not active")
	ErrNotFocus        = errors.New("only focus sessions carry a binding")
	ErrInvalidInput    = errors.New("invalid input")
	ErrNothingToBreak  = errors.New("no focus to take a break from")
	ErrNoBreakToUndo   = errors.New("no fresh running break to undo")
	ErrRunsElsewhere   = errors.New("the session is running on another device")
)

const (
	tickInterval    = 300 * time.Millisecond
	recountInterval = time.Minute
)

type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().Round(0) }

func SystemClock() Clock { return systemClock{} }

type Phase string

const (
	PhaseIdle       Phase = "idle"
	PhaseFocus      Phase = "focus"
	PhaseShortBreak Phase = "short_break"
	PhaseLongBreak  Phase = "long_break"
)

type Binding struct {
	Label *string         `json:"label"`
	Task  *models.TaskRef `json:"task"`
}

func (b Binding) validate() error {
	if b.Label != nil && b.Task != nil {
		return fmt.Errorf("%w: label and task are mutually exclusive", ErrInvalidInput)
	}
	if b.Label != nil && *b.Label == "" {
		return fmt.Errorf("%w: label must not be empty", ErrInvalidInput)
	}
	if b.Task != nil && (b.Task.Source == "" || b.Task.ExternalID == "") {
		return fmt.Errorf("%w: task requires source and external_id", ErrInvalidInput)
	}
	return nil
}

type State struct {
	Phase              Phase           `json:"phase"`
	NextPhase          Phase           `json:"next_phase"`
	Paused             bool            `json:"paused"`
	SessionID          *uuid.UUID      `json:"session_id"`
	StartedAt          *time.Time      `json:"started_at"`
	PausedAt           *time.Time      `json:"paused_at"`
	PausedTotal        int             `json:"paused_total_seconds"`
	PlannedSeconds     int             `json:"planned_seconds"`
	RemainingSeconds   int             `json:"remaining_seconds"`
	Label              *string         `json:"label"`
	Task               *models.TaskRef `json:"task"`
	NextPlannedSeconds int             `json:"next_planned_seconds"`
	CompletedToday     int             `json:"completed_today"`
	CreditToday        float64         `json:"credit_today"`
	DayBlocks          []int           `json:"day_blocks"`
	BlockIndex         int             `json:"block_index"`
	PosInBlock         int             `json:"pos_in_block"`
	BlockSize          int             `json:"block_size"`
	DayTotal           int             `json:"day_total"`
	DayComplete        bool            `json:"day_complete"`
	SoundEnabled       bool            `json:"sound_enabled"`
	SettingsStamp      string          `json:"settings_stamp"`
	ResumesFocus       bool            `json:"resumes_focus"`
	AwaitsReturn       bool            `json:"awaits_return"`
	Elsewhere          *Elsewhere      `json:"elsewhere,omitempty"`
	ByItself           bool            `json:"-"`
	PausedAway         bool            `json:"-"`
}

type Notifier func(state State, reason string)

type DurationProvider func(pomodoroIdx, focusLimit int) (focusSeconds, breakSeconds *int)

type BlocksProvider func() []int

type DayTotalProvider func() int

type Engine struct {
	mu             sync.Mutex
	store          store.Store
	clock          Clock
	notify         Notifier
	durations      DurationProvider
	blocks         BlocksProvider
	dayTotal       DayTotalProvider
	settings       models.Settings
	shown          atomic.Pointer[models.Settings]
	active         *models.Session
	nextPhase      Phase
	completedToday int
	creditToday    int
	dayKey         string
	lastBinding    Binding
	runningSince   time.Time
	freeSince      time.Time
	cycleStart     time.Time
	interrupted    uuid.UUID
	workSince      time.Time
	device         string
	elsewhere      *models.Session
	byItself       bool
	pausesAway     func(models.Settings) bool
	tickedAt       time.Time
	pausedAway     uuid.UUID
	days           days.Source
	nobody         func() bool
	awaiting       bool
	chained        bool
}

type Elsewhere struct {
	Device           string          `json:"device"`
	Kind             string          `json:"kind"`
	Label            *string         `json:"label"`
	Task             *models.TaskRef `json:"task"`
	RemainingSeconds int             `json:"remaining_seconds"`
	PlannedSeconds   int             `json:"planned_seconds"`
}

const (
	maxBreakUndo = 2 * time.Minute
	sleepGap     = 2 * time.Minute
)

func New(st store.Store, clock Clock) *Engine {
	return &Engine{
		store:     st,
		clock:     clock,
		notify:    func(State, string) {},
		nextPhase: PhaseFocus,
		settings:  models.DefaultSettings(),
		days:      days.Midnight{},
	}
}

func (e *Engine) SetDays(source days.Source) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if source != nil {
		e.days = source
	}
}

func (e *Engine) SetPresence(nobody func() bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nobody = nobody
}

func (e *Engine) SetNotifier(n Notifier) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if n != nil {
		e.notify = n
	}
}

func (e *Engine) SetDevice(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.device = name
}

func (e *Engine) SetDurationProvider(p DurationProvider) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.durations = p
}

func (e *Engine) SetAwayPolicy(pauses func(models.Settings) bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pausesAway = pauses
}

func (e *Engine) SetBlocksProvider(p BlocksProvider) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.blocks = p
}

func (e *Engine) SetDayTotalProvider(p DayTotalProvider) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.dayTotal = p
}

func (e *Engine) Init(ctx context.Context) error {
	return e.init(ctx, false, time.Time{})
}

func (e *Engine) InitAfterRestart(ctx context.Context) error {
	return e.init(ctx, true, time.Time{})
}

func (e *Engine) InitAfterAbsence(ctx context.Context, lastSeen time.Time) error {
	return e.init(ctx, false, lastSeen)
}

func (e *Engine) init(ctx context.Context, adoptRunning bool, lastSeen time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	running, err := e.runningTodayLocked(ctx, e.clock.Now())
	if err != nil {
		return err
	}
	cutOff := uuid.Nil
	if !adoptRunning {
		if running != nil && running.Kind == models.KindFocus && lastSeen.After(running.StartedAt) {
			if err := e.parkCutOffLocked(ctx, running, lastSeen); err != nil {
				return err
			}
			cutOff = running.ID
		}
		running = nil
	}
	parked := e.parkedTodayLocked(e.clock.Now())
	keep := func(s models.Session) bool { return parked(s) || (running != nil && s.ID == running.ID) }
	if err := e.interruptHangingLocked(ctx, keep); err != nil {
		return err
	}

	settings, err := e.store.Settings().Get(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	e.useLocked(settings)

	now := e.clock.Now()
	if err := e.recountDayLocked(ctx, now); err != nil {
		return err
	}
	if e.elsewhere, err = e.runningElsewhereLocked(ctx); err != nil {
		return err
	}

	last, err := e.store.Sessions().LastStarted(ctx)
	if err != nil {
		return err
	}
	e.nextPhase = PhaseFocus
	if last != nil && last.Kind == models.KindFocus &&
		last.Outcome != nil && *last.Outcome == models.OutcomeCompleted &&
		e.sameDayLocked(last.StartedAt, now) && e.completedToday > 0 {
		e.nextPhase = e.breakPhaseForLocked(e.completedToday)
	}
	if e.interrupted, err = e.interruptedBeforeLocked(ctx, now); err != nil {
		return err
	}
	if cutOff != uuid.Nil {
		e.interrupted = cutOff
	}
	if running != nil {
		e.adoptRunningLocked(running, now)
	}
	return nil
}

func (e *Engine) parkCutOffLocked(ctx context.Context, s *models.Session, lastSeen time.Time) error {
	e.active, e.runningSince = s, s.StartedAt
	err := e.applyPauseLocked(ctx, lastSeen)
	e.active, e.runningSince = nil, time.Time{}
	return err
}

func (e *Engine) interruptedBeforeLocked(ctx context.Context, now time.Time) (uuid.UUID, error) {
	sessions, err := e.store.Sessions().ListRange(ctx, e.days.Of(now).From, now.Add(time.Second))
	if err != nil {
		return uuid.Nil, fmt.Errorf("sessions before the start: %w", err)
	}
	ranUntil := func(s models.Session) time.Time {
		switch {
		case s.EndedAt != nil:
			return *s.EndedAt
		case s.PausedAt != nil:
			return *s.PausedAt
		default:
			return now.Add(time.Second)
		}
	}
	var focus, rest *models.Session
	for i := range sessions {
		s := &sessions[i]
		if s.Device != e.device {
			continue
		}
		latest := &rest
		if s.Kind == models.KindFocus {
			latest = &focus
		}
		if *latest == nil || ranUntil(*s).After(ranUntil(**latest)) {
			*latest = s
		}
	}
	if focus == nil || rest == nil || !focus.IsOpenFocus() || focus.PausedAt == nil || !ranUntil(*rest).After(*focus.PausedAt) {
		return uuid.Nil, nil
	}
	return focus.ID, nil
}

func (e *Engine) runningTodayLocked(ctx context.Context, now time.Time) (*models.Session, error) {
	hanging, err := e.ownHangingLocked(ctx)
	if err != nil {
		return nil, err
	}
	var latest *models.Session
	for i := range hanging {
		s := hanging[i]
		if s.PausedAt != nil || !e.sameDayLocked(s.StartedAt, now) || (s.Kind != models.KindFocus && s.Kind != models.KindBreak) {
			continue
		}
		if latest == nil || s.StartedAt.After(latest.StartedAt) {
			latest = &s
		}
	}
	return latest, nil
}

func (e *Engine) adoptRunningLocked(s *models.Session, now time.Time) {
	e.active = s
	e.runningSince = now
	if s.Kind == models.KindBreak {
		e.nextPhase = e.breakPhaseOfLocked(s)
		return
	}
	e.interrupted = uuid.Nil
	e.cycleStart = s.StartedAt
	e.nextPhase = PhaseFocus
	e.lastBinding = Binding{Label: s.Label, Task: s.TaskRef()}
}

func (e *Engine) breakPhaseForLocked(completed int) Phase {
	if e.durations != nil && completed > 0 {
		if _, br := e.durations(completed-1, e.settings.FocusDurationSeconds); br != nil && *br > 0 && e.settings.LongBreakSeconds > 0 {
			if *br >= e.settings.LongBreakSeconds {
				return PhaseLongBreak
			}
			return PhaseShortBreak
		}
	}
	return breakPhaseAfter(e.dayBlocksLocked(), completed)
}

func (e *Engine) dayBlocksLocked() []int {
	if e.blocks != nil {
		if b := e.blocks(); len(b) > 0 {
			return b
		}
	}
	return e.settings.DayBlocks
}

func (e *Engine) dayTotalLocked(blocks []int) int {
	total := sum(blocks)
	if e.dayTotal != nil {
		total = max(total, e.dayTotal())
	}
	return total
}

func (e *Engine) refreshNextBreakLocked() {
	if e.active == nil && (e.nextPhase == PhaseShortBreak || e.nextPhase == PhaseLongBreak) && e.completedToday > 0 {
		e.nextPhase = e.breakPhaseForLocked(e.completedToday)
	}
}

func (e *Engine) plannedFocusLocked() int {
	if e.durations != nil {
		if f, _ := e.durations(e.completedToday, e.settings.FocusDurationSeconds); f != nil && *f > 0 {
			return *f
		}
	}
	return e.settings.FocusDurationSeconds
}

func (e *Engine) plannedBreakLocked(phase Phase) int {
	planned := e.settings.ShortBreakSeconds
	if phase == PhaseLongBreak {
		planned = e.settings.LongBreakSeconds
	}
	if e.durations != nil && e.completedToday > 0 {
		if _, br := e.durations(e.completedToday-1, e.settings.FocusDurationSeconds); br != nil && *br > 0 {
			planned = *br
		}
	}
	return planned
}

func settleFocus(s *models.Session, endAt time.Time) {
	if s.PausedAt != nil {
		s.PausedTotalSeconds += int(endAt.Sub(*s.PausedAt) / time.Second)
		s.PausedAt = nil
	}
	if endAt.Before(s.StartedAt) {
		endAt = s.StartedAt
	}
	s.EndedAt = &endAt
	if s.Kind != models.KindFocus {
		return
	}
	focus := int(endAt.Sub(s.StartedAt)/time.Second) - s.PausedTotalSeconds
	if focus < 0 {
		focus = 0
	}
	if focus > s.PlannedDurationSeconds && s.PlannedDurationSeconds > 0 {
		focus = s.PlannedDurationSeconds
	}
	s.FocusSeconds = &focus
}

func withCredit(s *models.Session, twelfths int) {
	if s.Kind != models.KindFocus {
		return
	}
	s.CreditTwelfths = &twelfths
}

func (e *Engine) parkedTodayLocked(now time.Time) func(models.Session) bool {
	today := e.days.Of(now)
	return func(s models.Session) bool {
		return (s.Kind == models.KindFocus || s.Kind == models.KindBreak) && s.PausedAt != nil && today.Has(s.StartedAt)
	}
}

func (e *Engine) ownHangingLocked(ctx context.Context) ([]models.Session, error) {
	hanging, err := e.store.Sessions().ListHanging(ctx)
	if err != nil {
		return nil, err
	}
	own := hanging[:0]
	for _, s := range hanging {
		if s.Device == e.device {
			own = append(own, s)
		}
	}
	return own, nil
}

func (e *Engine) runningElsewhereLocked(ctx context.Context) (*models.Session, error) {
	hanging, err := e.store.Sessions().ListHanging(ctx)
	if err != nil {
		return nil, err
	}
	for i := range hanging {
		if hanging[i].Device != e.device && hanging[i].PausedAt == nil {
			return &hanging[i], nil
		}
	}
	return nil, nil
}

func sameRun(a, b *models.Session) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.UpdatedAt.Equal(b.UpdatedAt)
}

func (e *Engine) elsewhereLocked(now time.Time) *Elsewhere {
	s := e.elsewhere
	if s == nil {
		return nil
	}
	left := s.RemainingSeconds(now)
	if left <= 0 {
		return nil
	}
	return &Elsewhere{
		Device:           s.Device,
		Kind:             s.Kind,
		Label:            s.Label,
		Task:             s.TaskRef(),
		RemainingSeconds: left,
		PlannedSeconds:   s.PlannedDurationSeconds,
	}
}

func (e *Engine) interruptHangingLocked(ctx context.Context, keep func(models.Session) bool) error {
	hanging, err := e.ownHangingLocked(ctx)
	if err != nil {
		return err
	}
	now := e.clock.Now()
	for i := range hanging {
		s := hanging[i]
		if e.isActiveLocked(s.ID) || keep(s) {
			continue
		}
		settleFocus(&s, now)
		withCredit(&s, 0)
		outcome := models.OutcomeInterrupted
		s.Outcome = &outcome
		err := e.store.InTx(ctx, func(r store.Repos) error {
			if err := r.Sessions().Save(ctx, &s); err != nil {
				return err
			}
			if s.Kind == models.KindFocus {
				return r.Outbox().Insert(ctx, finishedEvent("pomodoro.interrupted", &s))
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("mark session interrupted: %w", err)
		}
	}
	return nil
}

func (e *Engine) Run(ctx context.Context) {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	counters := time.NewTicker(recountInterval)
	defer counters.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = e.Tick(ctx)
		case <-counters.C:
			_ = e.RefreshDay(ctx)
		}
	}
}

func (e *Engine) RefreshDay(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.clock.Now()
	if e.dayKey != e.days.Of(now).Key {
		return nil
	}
	if err := e.interruptHangingLocked(ctx, e.parkedTodayLocked(now)); err != nil {
		return err
	}
	completed, credit, err := e.countDayLocked(ctx, now)
	if err != nil {
		return err
	}
	elsewhere, err := e.runningElsewhereLocked(ctx)
	if err != nil {
		return err
	}
	same := completed == e.completedToday && credit == e.creditToday && sameRun(elsewhere, e.elsewhere)
	e.completedToday, e.creditToday, e.elsewhere = completed, credit, elsewhere
	if !same {
		e.notifyLocked("recounted")
	}
	return nil
}

func (e *Engine) Tick(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.clock.Now()
	last := e.tickedAt
	e.tickedAt = now
	if !last.IsZero() && now.Sub(last) > sleepGap && e.runsFocusLocked() && e.pausesAway != nil && e.pausesAway(e.settings) {
		id := e.active.ID
		if _, err := e.pauseAtLocked(ctx, last); err != nil {
			return err
		}
		e.pausedAway = id
	}
	if e.dayKey != e.days.Of(now).Key {
		if err := e.interruptHangingLocked(ctx, e.parkedTodayLocked(now)); err != nil {
			return err
		}
		e.awaiting = false
		if err := e.recountDayLocked(ctx, now); err != nil {
			return err
		}
		e.notifyLocked("day_rolled")
	}
	if e.active == nil || e.active.PausedAt != nil {
		return nil
	}
	if e.active.RemainingSeconds(now) > 0 {
		return nil
	}
	endAt := e.active.StartedAt.Add(
		time.Duration(e.active.PlannedDurationSeconds+e.active.PausedTotalSeconds) * time.Second)
	return e.completeLocked(ctx, endAt)
}

func (e *Engine) runsFocusLocked() bool {
	return e.active != nil && e.active.Kind == models.KindFocus && e.active.PausedAt == nil
}

func (e *Engine) CreditWork(since time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active != nil || !e.workSince.IsZero() && !since.IsZero() {
		return
	}
	if !since.IsZero() && since.Before(e.freeSince) {
		since = e.freeSince
	}
	e.workSince = since
}

func (e *Engine) Now() time.Time {
	return e.clock.Now()
}

func (e *Engine) Snapshot() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked()
}

func (e *Engine) StartNext(ctx context.Context, b Binding) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active != nil {
		return e.snapshotLocked(), ErrSessionActive
	}
	e.refreshNextBreakLocked()
	if e.nextPhase == PhaseShortBreak || e.nextPhase == PhaseLongBreak {
		return e.startBreakLocked(ctx)
	}
	return e.startFocusLocked(ctx, b)
}

func (e *Engine) StartFocus(ctx context.Context, b Binding) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.startFocusLocked(ctx, b)
}

func (e *Engine) StartBreak(ctx context.Context) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.startBreakLocked(ctx)
}

func (e *Engine) startFocusLocked(ctx context.Context, b Binding) (State, error) {
	return e.startFocusForLocked(ctx, b, 0)
}

func (e *Engine) startFocusForLocked(ctx context.Context, b Binding, plannedSeconds int) (State, error) {
	if e.active != nil {
		return e.snapshotLocked(), ErrSessionActive
	}
	if err := b.validate(); err != nil {
		return e.snapshotLocked(), err
	}
	if plannedSeconds <= 0 {
		plannedSeconds = e.plannedFocusLocked()
	}
	now := e.clock.Now()
	start := e.takeWorkCreditLocked(now)
	s := &models.Session{
		ID:                     uuid.New(),
		Kind:                   models.KindFocus,
		StartedAt:              start,
		PlannedDurationSeconds: plannedSeconds,
		Label:                  b.Label,
		Device:                 e.device,
	}
	if b.Task != nil {
		s.TaskSource = &b.Task.Source
		s.TaskExternalID = &b.Task.ExternalID
		if b.Task.TitleSnapshot != "" {
			title := b.Task.TitleSnapshot
			s.TaskTitleSnapshot = &title
		}
	}
	err := e.store.InTx(ctx, func(r store.Repos) error {
		if err := r.Sessions().Create(ctx, s); err != nil {
			return err
		}
		return r.Outbox().Insert(ctx, startedEvent(s))
	})
	if err != nil {
		return e.snapshotLocked(), fmt.Errorf("start focus: %w", err)
	}
	e.active = s
	e.runningSince = start
	e.cycleStart = s.StartedAt
	e.interrupted = uuid.Nil
	e.nextPhase = PhaseFocus
	e.lastBinding = b
	e.awaiting, e.chained = false, false
	e.notifyLocked("started")
	return e.snapshotLocked(), nil
}

func (e *Engine) takeWorkCreditLocked(now time.Time) time.Time {
	since := e.workSince
	e.workSince = time.Time{}
	if since.IsZero() || since.After(now) || now.Sub(since) > 2*maxBreakUndo {
		return now
	}
	return since
}

func (e *Engine) UndoBreak(ctx context.Context) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.active
	now := e.clock.Now()
	if s == nil || s.Kind != models.KindBreak || s.PausedAt != nil || s.PausedTotalSeconds > 0 ||
		s.StartedAt.After(now) || now.Sub(s.StartedAt) > maxBreakUndo {
		return e.snapshotLocked(), ErrNoBreakToUndo
	}
	if err := e.store.Sessions().Delete(ctx, s.ID); err != nil {
		return e.snapshotLocked(), fmt.Errorf("undo break: %w", err)
	}
	e.active = nil
	e.freeSince = s.StartedAt
	e.workSince = s.StartedAt
	e.nextPhase = PhaseFocus
	e.notifyLocked("stopped")
	return e.snapshotLocked(), nil
}

func (e *Engine) startBreakLocked(ctx context.Context) (State, error) {
	if e.active != nil {
		return e.snapshotLocked(), ErrSessionActive
	}
	if err := e.beginBreakLocked(ctx, e.clock.Now(), false); err != nil {
		return e.snapshotLocked(), err
	}
	e.notifyLocked("started")
	return e.snapshotLocked(), nil
}

func (e *Engine) beginBreakLocked(ctx context.Context, at time.Time, anyParked bool) error {
	e.awaiting, e.chained = false, false
	e.workSince = time.Time{}
	parked, err := e.parkedBreakLocked(ctx, at)
	if err != nil {
		return err
	}
	if parked != nil && (anyParked || !parked.StartedAt.Before(e.cycleStart)) {
		return e.continueBreakLocked(ctx, parked, at)
	}
	if parked != nil {
		if err := e.closeParkedBreakLocked(ctx, parked); err != nil {
			return err
		}
	}
	e.refreshNextBreakLocked()
	phase := e.nextPhase
	if phase != PhaseShortBreak && phase != PhaseLongBreak {
		phase = PhaseShortBreak
		if e.completedToday > 0 {
			phase = e.breakPhaseForLocked(e.completedToday)
		}
	}
	s := &models.Session{
		ID:                     uuid.New(),
		Kind:                   models.KindBreak,
		StartedAt:              at,
		PlannedDurationSeconds: e.plannedBreakLocked(phase),
		Device:                 e.device,
	}
	if err := e.store.Sessions().Create(ctx, s); err != nil {
		return fmt.Errorf("start break: %w", err)
	}
	e.active = s
	e.runningSince = at
	e.nextPhase = phase
	return nil
}

func (e *Engine) continueBreakLocked(ctx context.Context, s *models.Session, at time.Time) error {
	pausedAt := s.PausedAt
	pausedTotal := s.PausedTotalSeconds
	if pausedAt != nil {
		if at.After(*pausedAt) {
			s.PausedTotalSeconds += int(at.Sub(*pausedAt) / time.Second)
		}
		s.PausedAt = nil
	}
	if err := e.store.Sessions().Save(ctx, s); err != nil {
		s.PausedAt, s.PausedTotalSeconds = pausedAt, pausedTotal
		return fmt.Errorf("continue break: %w", err)
	}
	e.active = s
	e.runningSince = at
	e.nextPhase = e.breakPhaseOfLocked(s)
	return nil
}

func (e *Engine) breakPhaseOfLocked(s *models.Session) Phase {
	if e.settings.LongBreakSeconds > e.settings.ShortBreakSeconds && s.PlannedDurationSeconds >= e.settings.LongBreakSeconds {
		return PhaseLongBreak
	}
	return PhaseShortBreak
}

func (e *Engine) parkedBreakLocked(ctx context.Context, now time.Time) (*models.Session, error) {
	hanging, err := e.ownHangingLocked(ctx)
	if err != nil {
		return nil, fmt.Errorf("load parked breaks: %w", err)
	}
	var latest *models.Session
	for i := range hanging {
		s := &hanging[i]
		if s.Kind != models.KindBreak || s.PausedAt == nil || e.isActiveLocked(s.ID) || !e.sameDayLocked(s.StartedAt, now) {
			continue
		}
		if latest == nil || s.StartedAt.After(latest.StartedAt) {
			latest = s
		}
	}
	return latest, nil
}

func (e *Engine) closeParkedBreakLocked(ctx context.Context, s *models.Session) error {
	end := e.clock.Now()
	if s.PausedAt != nil {
		end = *s.PausedAt
	}
	settleFocus(s, end)
	oc := models.OutcomeAbandoned
	s.Outcome = &oc
	if err := e.store.Sessions().Save(ctx, s); err != nil {
		return fmt.Errorf("close parked break: %w", err)
	}
	return nil
}

func (e *Engine) TakeBreak(ctx context.Context, at time.Time) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.clock.Now()
	if at.After(now) {
		at = now
	}
	if e.active != nil && e.active.Kind != models.KindFocus {
		return e.snapshotLocked(), nil
	}
	if e.chained && e.runsFocusLocked() && !at.After(e.runningSince) {
		return e.unchainLocked(ctx)
	}
	if e.active == nil {
		if e.nextPhase != PhaseShortBreak && e.nextPhase != PhaseLongBreak {
			return e.snapshotLocked(), ErrNothingToBreak
		}
		if at.Before(e.freeSince) {
			at = e.freeSince
		}
	} else {
		if e.active.PausedAt == nil {
			if err := e.applyPauseLocked(ctx, at); err != nil {
				return e.snapshotLocked(), err
			}
		}
		if e.active.PausedAt.After(at) {
			at = *e.active.PausedAt
		}
		e.interrupted = e.active.ID
		e.active = nil
		e.freeSince = at
	}
	if err := e.beginBreakLocked(ctx, at, true); err != nil {
		return e.snapshotLocked(), err
	}
	e.notifyLocked("started")
	return e.snapshotLocked(), nil
}

func (e *Engine) DropBreak(ctx context.Context, id uuid.UUID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.isActiveLocked(id) {
		return nil
	}
	s, err := e.store.Sessions().Get(ctx, id)
	if err != nil {
		return err
	}
	if s == nil || s.Kind != models.KindBreak || s.EndedAt != nil {
		return nil
	}
	return e.closeParkedBreakLocked(ctx, s)
}

func (e *Engine) InterruptedFocus(ctx context.Context) *uuid.UUID {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.interrupted == uuid.Nil || e.isActiveLocked(e.interrupted) {
		return nil
	}
	s, err := e.store.Sessions().Get(ctx, e.interrupted)
	if err != nil || s == nil || !s.IsOpenFocus() || !e.sameDayLocked(s.StartedAt, e.clock.Now()) {
		return nil
	}
	id := s.ID
	return &id
}

func (e *Engine) ActiveSession() *models.Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active == nil {
		return nil
	}
	dup := *e.active
	return &dup
}

func (e *Engine) isActiveLocked(id uuid.UUID) bool {
	return e.active != nil && e.active.ID == id
}

func (e *Engine) SwitchFocus(ctx context.Context, resume *uuid.UUID, task *models.TaskRef, label *string, plannedSeconds int) (*uuid.UUID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := Binding{Label: label, Task: task}
	if err := b.validate(); err != nil {
		return nil, err
	}
	if resume != nil && e.isActiveLocked(*resume) {
		if e.active.PausedAt != nil {
			if _, err := e.resumeLocked(ctx); err != nil {
				return nil, err
			}
		}
		return resume, nil
	}
	now := e.clock.Now()
	parked, err := e.parkedFocusLocked(ctx, resume, now)
	if err != nil {
		return nil, err
	}
	if err := e.setAsideActiveLocked(ctx, now); err != nil {
		return nil, err
	}
	if parked == nil {
		st, err := e.startFocusForLocked(ctx, b, plannedSeconds)
		if err != nil {
			return nil, err
		}
		return st.SessionID, nil
	}
	if err := e.resumeParkedLocked(ctx, parked, now); err != nil {
		return nil, err
	}
	id := parked.ID
	return &id, nil
}

func (e *Engine) resumeParkedLocked(ctx context.Context, parked *models.Session, now time.Time) error {
	from := e.takeWorkCreditLocked(now)
	if parked.PausedAt != nil {
		if from.Before(*parked.PausedAt) {
			from = *parked.PausedAt
		}
		parked.PausedTotalSeconds += int(from.Sub(*parked.PausedAt) / time.Second)
		parked.PausedAt = nil
	}
	if err := e.store.Sessions().Save(ctx, parked); err != nil {
		return fmt.Errorf("resume parked session: %w", err)
	}
	e.active = parked
	e.runningSince = from
	e.cycleStart = parked.StartedAt
	e.interrupted = uuid.Nil
	e.nextPhase = PhaseFocus
	e.lastBinding = Binding{Label: parked.Label, Task: parked.TaskRef()}
	e.awaiting, e.chained = false, false
	e.notifyLocked("started")
	return nil
}

func (e *Engine) parkedFocusLocked(ctx context.Context, id *uuid.UUID, now time.Time) (*models.Session, error) {
	if id == nil {
		return nil, nil
	}
	s, err := e.store.Sessions().Get(ctx, *id)
	if err != nil {
		return nil, fmt.Errorf("load parked session: %w", err)
	}
	if s == nil || !s.IsOpenFocus() || !e.sameDayLocked(s.StartedAt, now) {
		return nil, nil
	}
	if s.Device != e.device {
		if s.PausedAt == nil {
			return nil, ErrRunsElsewhere
		}
		s.Device = e.device
	}
	return s, nil
}

func (e *Engine) setAsideActiveLocked(ctx context.Context, now time.Time) error {
	s := e.active
	if s == nil {
		return nil
	}
	if s.PausedAt == nil {
		s.PausedAt = &now
		if err := e.store.Sessions().Save(ctx, s); err != nil {
			s.PausedAt = nil
			return fmt.Errorf("park session: %w", err)
		}
	}
	e.active = nil
	e.freeSince = now
	e.nextPhase = PhaseFocus
	return nil
}

func (e *Engine) Pause(ctx context.Context) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pauseLocked(ctx)
}

func (e *Engine) PauseSession(ctx context.Context, id uuid.UUID) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.requireActiveLocked(ctx, id); err != nil {
		return e.snapshotLocked(), err
	}
	return e.pauseLocked(ctx)
}

func (e *Engine) PauseAt(ctx context.Context, id uuid.UUID, at time.Time) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.requireActiveLocked(ctx, id); err != nil {
		return e.snapshotLocked(), err
	}
	return e.pauseAtLocked(ctx, at)
}

func (e *Engine) pauseLocked(ctx context.Context) (State, error) {
	return e.pauseAtLocked(ctx, e.clock.Now())
}

func (e *Engine) pauseAtLocked(ctx context.Context, at time.Time) (State, error) {
	if e.active == nil {
		return e.snapshotLocked(), ErrNoActiveSession
	}
	if e.active.PausedAt != nil {
		return e.snapshotLocked(), ErrAlreadyPaused
	}
	if err := e.applyPauseLocked(ctx, at); err != nil {
		return e.snapshotLocked(), err
	}
	e.notifyLocked("paused")
	return e.snapshotLocked(), nil
}

func (e *Engine) applyPauseLocked(ctx context.Context, at time.Time) error {
	now := e.clock.Now()
	if at.After(now) {
		at = now
	}
	if at.Before(e.active.StartedAt) {
		at = e.active.StartedAt
	}
	if at.Before(e.runningSince) {
		at = e.runningSince
	}
	if e.active.Kind == models.KindFocus {
		if limit := e.active.StartedAt.Add(time.Duration(e.active.PlannedDurationSeconds+e.active.PausedTotalSeconds) * time.Second); at.After(limit) {
			at = limit
		}
	}
	e.active.PausedAt = &at
	if err := e.store.Sessions().Save(ctx, e.active); err != nil {
		e.active.PausedAt = nil
		return fmt.Errorf("pause session: %w", err)
	}
	return nil
}

func (e *Engine) Resume(ctx context.Context) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.resumeLocked(ctx)
}

func (e *Engine) ResumeSession(ctx context.Context, id uuid.UUID) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.requireActiveLocked(ctx, id); err != nil {
		return e.snapshotLocked(), err
	}
	return e.resumeLocked(ctx)
}

func (e *Engine) resumeLocked(ctx context.Context) (State, error) {
	if e.active == nil {
		return e.snapshotLocked(), ErrNoActiveSession
	}
	if e.active.PausedAt == nil {
		return e.snapshotLocked(), ErrNotPaused
	}
	now := e.clock.Now()
	pausedAt := *e.active.PausedAt
	delta := int(now.Sub(pausedAt) / time.Second)
	e.active.PausedTotalSeconds += delta
	e.active.PausedAt = nil
	if err := e.store.Sessions().Save(ctx, e.active); err != nil {
		e.active.PausedTotalSeconds -= delta
		e.active.PausedAt = &pausedAt
		return e.snapshotLocked(), fmt.Errorf("resume session: %w", err)
	}
	e.runningSince = now
	e.pausedAway = uuid.Nil
	e.notifyLocked("resumed")
	return e.snapshotLocked(), nil
}

func (e *Engine) Stop(ctx context.Context, outcome string) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stopLocked(ctx, outcome)
}

func (e *Engine) StopSession(ctx context.Context, id uuid.UUID, outcome string) (State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.requireActiveLocked(ctx, id); err != nil {
		return e.snapshotLocked(), err
	}
	return e.stopLocked(ctx, outcome)
}

func (e *Engine) requireActiveLocked(ctx context.Context, id uuid.UUID) error {
	if e.active != nil && e.active.ID == id {
		return nil
	}
	s, err := e.store.Sessions().Get(ctx, id)
	if err != nil {
		return err
	}
	if s == nil {
		return ErrNotFound
	}
	return ErrNotActive
}

func (e *Engine) stopLocked(ctx context.Context, outcome string) (State, error) {
	if e.active == nil {
		return e.snapshotLocked(), ErrNoActiveSession
	}
	now := e.clock.Now()
	if outcome != "" && outcome != models.OutcomeAbandoned && outcome != models.OutcomeCompleted {
		return e.snapshotLocked(), fmt.Errorf("%w: outcome must be abandoned or completed", ErrInvalidInput)
	}
	if outcome == models.OutcomeCompleted && !e.earnsNothingLocked(now) {
		if err := e.completeLocked(ctx, now); err != nil {
			return e.snapshotLocked(), err
		}
		return e.snapshotLocked(), nil
	}
	s := e.active
	settleFocus(s, now)
	withCredit(s, 0)
	oc := models.OutcomeAbandoned
	s.Outcome = &oc
	err := e.store.InTx(ctx, func(r store.Repos) error {
		if err := r.Sessions().Save(ctx, s); err != nil {
			return err
		}
		if s.Kind == models.KindFocus {
			return r.Outbox().Insert(ctx, finishedEvent("pomodoro.abandoned", s))
		}
		return nil
	})
	if err != nil {
		return e.snapshotLocked(), fmt.Errorf("stop session: %w", err)
	}
	if s.ID == e.interrupted {
		e.interrupted = uuid.Nil
	}
	e.active = nil
	e.freeSince = now
	e.nextPhase = PhaseFocus
	e.awaiting = false
	e.notifyLocked("stopped")
	return e.snapshotLocked(), nil
}

func (e *Engine) earnsNothingLocked(now time.Time) bool {
	s := e.active
	if s == nil || s.Kind != models.KindFocus {
		return false
	}
	probe := *s
	settleFocus(&probe, now)
	return models.CreditTwelfthsFor(probe.ElapsedFocusSeconds(), probe.PlannedDurationSeconds) == 0
}

func (e *Engine) completeLocked(ctx context.Context, endAt time.Time) error {
	s := e.active
	if s == nil {
		return ErrNoActiveSession
	}
	settleFocus(s, endAt)
	withCredit(s, models.CreditTwelfthsFor(s.ElapsedFocusSeconds(), s.PlannedDurationSeconds))
	oc := models.OutcomeCompleted
	s.Outcome = &oc
	err := e.store.InTx(ctx, func(r store.Repos) error {
		if err := r.Sessions().Save(ctx, s); err != nil {
			return err
		}
		if s.Kind == models.KindFocus {
			return r.Outbox().Insert(ctx, finishedEvent("pomodoro.completed", s))
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("complete session: %w", err)
	}
	wasFocus := s.Kind == models.KindFocus
	if s.ID == e.interrupted {
		e.interrupted = uuid.Nil
	}
	e.active = nil
	e.freeSince = endAt
	e.awaiting = !wasFocus && e.settings.AutoStartFocus && e.nobody != nil && e.nobody()
	if wasFocus {
		if e.days.Of(s.StartedAt).Key == e.dayKey {
			e.completedToday++
			e.creditToday += s.Credit()
		}
		e.nextPhase = e.breakPhaseForLocked(e.completedToday)
	} else {
		e.nextPhase = PhaseFocus
	}
	e.notifyLocked("completed")

	e.byItself = true
	defer func() { e.byItself = false }()
	if wasFocus && e.settings.AutoStartBreak {
		if _, err := e.startBreakLocked(ctx); err != nil {
			return err
		}
	} else if !wasFocus && e.settings.AutoStartFocus && !e.awaiting {
		return e.chainFocusLocked(ctx, endAt)
	}
	return nil
}

func (e *Engine) chainFocusLocked(ctx context.Context, endAt time.Time) error {
	parked, err := e.parkedFocusLocked(ctx, interruptedRef(e.interrupted), endAt)
	if err != nil {
		return err
	}
	if parked != nil {
		err = e.resumeParkedLocked(ctx, parked, endAt)
	} else {
		_, err = e.startFocusLocked(ctx, e.lastBinding)
	}
	if err != nil {
		return err
	}
	e.chained = true
	return nil
}

func interruptedRef(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func (e *Engine) unchainLocked(ctx context.Context) (State, error) {
	s := e.active
	began := e.runningSince
	if s.StartedAt.Before(began) {
		if err := e.applyPauseLocked(ctx, began); err != nil {
			return e.snapshotLocked(), err
		}
		e.interrupted = s.ID
	} else {
		settleFocus(s, began)
		withCredit(s, 0)
		oc := models.OutcomeAbandoned
		s.Outcome = &oc
		err := e.store.InTx(ctx, func(r store.Repos) error {
			if err := r.Outbox().Insert(ctx, finishedEvent("pomodoro.abandoned", s)); err != nil {
				return err
			}
			return r.Sessions().Delete(ctx, s.ID)
		})
		if err != nil {
			s.Outcome, s.EndedAt = nil, nil
			return e.snapshotLocked(), fmt.Errorf("withdraw the pomodoro nobody came to: %w", err)
		}
	}
	e.active = nil
	e.freeSince = began
	e.nextPhase = PhaseFocus
	e.awaiting, e.chained = true, false
	e.notifyLocked("withdrawn")
	return e.snapshotLocked(), nil
}

func (e *Engine) Relabel(ctx context.Context, id uuid.UUID, b Binding) (*models.Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := b.validate(); err != nil {
		return nil, err
	}
	var s *models.Session
	if e.active != nil && e.active.ID == id {
		copied := *e.active
		s = &copied
	} else {
		found, err := e.store.Sessions().Get(ctx, id)
		if err != nil {
			return nil, err
		}
		s = found
	}
	if s == nil {
		return nil, ErrNotFound
	}
	if s.Kind != models.KindFocus {
		return nil, ErrNotFocus
	}
	var err error
	old := bindingPayload(s)
	s.Label = b.Label
	s.TaskSource = nil
	s.TaskExternalID = nil
	s.TaskTitleSnapshot = nil
	if b.Task != nil {
		s.TaskSource = &b.Task.Source
		s.TaskExternalID = &b.Task.ExternalID
		if b.Task.TitleSnapshot != "" {
			title := b.Task.TitleSnapshot
			s.TaskTitleSnapshot = &title
		}
	}
	if s.EndedAt != nil {
		now := e.clock.Now()
		s.RelabeledAt = &now
		err = e.store.InTx(ctx, func(r store.Repos) error {
			if err := r.Sessions().Save(ctx, s); err != nil {
				return err
			}
			return r.Outbox().Insert(ctx, relabeledEvent(s, old))
		})
	} else {
		err = e.store.Sessions().Save(ctx, s)
	}
	if err != nil {
		return nil, fmt.Errorf("relabel session: %w", err)
	}
	if e.active != nil && e.active.ID == s.ID {
		e.active = s
		e.lastBinding = b
	}
	e.notifyLocked("relabeled")
	return s, nil
}

func (e *Engine) PlanChanged() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshNextBreakLocked()
	e.notifyLocked("plan")
}

func (e *Engine) Settings() models.Settings {
	if s := e.shown.Load(); s != nil {
		return *s
	}
	return models.DefaultSettings()
}

func (e *Engine) useLocked(s models.Settings) {
	e.settings = s
	e.shown.Store(&s)
}

func (e *Engine) ReloadSettings(ctx context.Context) (bool, error) {
	stored, err := e.store.Settings().Get(ctx)
	if err != nil {
		return false, fmt.Errorf("load settings: %w", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if stored.UpdatedAt.Equal(e.settings.UpdatedAt) {
		return false, nil
	}
	e.useLocked(stored)
	e.refreshNextBreakLocked()
	e.notifyLocked("settings")
	return true, nil
}

func (e *Engine) UpdateSettings(ctx context.Context, s models.Settings) (models.Settings, error) {
	s.Overlay.Normalize()
	if err := ValidateSettings(s); err != nil {
		return models.Settings{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s.ID = 1
	if err := e.store.Settings().Save(ctx, &s); err != nil {
		return models.Settings{}, err
	}
	e.useLocked(s)
	e.refreshNextBreakLocked()
	e.notifyLocked("settings")
	return e.settings, nil
}

func ValidateSettings(s models.Settings) error {
	if s.FocusDurationSeconds <= 0 || s.ShortBreakSeconds <= 0 || s.LongBreakSeconds <= 0 {
		return fmt.Errorf("%w: durations must be positive", ErrInvalidInput)
	}
	if len(s.DayBlocks) == 0 {
		return fmt.Errorf("%w: day_blocks must not be empty", ErrInvalidInput)
	}
	for _, b := range s.DayBlocks {
		if b < 1 || b > 16 {
			return fmt.Errorf("%w: each day block must contain 1..16 pomodoros", ErrInvalidInput)
		}
	}
	if len(s.DayBlocks) > 24 {
		return fmt.Errorf("%w: at most 24 day blocks", ErrInvalidInput)
	}
	if s.DayStartMin < 0 || s.DayEndMin > 24*60 || s.DayEndMin-s.DayStartMin < 30 {
		return fmt.Errorf("%w: active day must be within 00:00..24:00 and last at least 30 minutes", ErrInvalidInput)
	}
	if s.Overlay.Size < 60 || s.Overlay.Size > 600 {
		return fmt.Errorf("%w: overlay size must be 60..600", ErrInvalidInput)
	}
	if s.Overlay.DigitsSize < 8 || s.Overlay.DigitsSize > 240 {
		return fmt.Errorf("%w: overlay digits size must be 8..240", ErrInvalidInput)
	}
	if s.Overlay.ButtonsSize < 16 || s.Overlay.ButtonsSize > 96 {
		return fmt.Errorf("%w: overlay buttons size must be 16..96", ErrInvalidInput)
	}
	for name, v := range map[string]float64{
		"circle_opacity":  s.Overlay.CircleOpacity,
		"digits_opacity":  s.Overlay.DigitsOpacity,
		"buttons_opacity": s.Overlay.ButtonsOpacity,
	} {
		if v < 0.05 || v > 1 {
			return fmt.Errorf("%w: overlay %s must be 0.05..1", ErrInvalidInput, name)
		}
	}
	return nil
}

func (e *Engine) snapshotLocked() State {
	now := e.clock.Now()
	e.refreshNextBreakLocked()
	blocks := e.dayBlocksLocked()
	st := State{
		Phase:          PhaseIdle,
		NextPhase:      e.nextPhase,
		CompletedToday: e.completedToday,
		CreditToday:    float64(e.creditToday*100/models.FullCreditTwelfths) / 100,
		DayBlocks:      append([]int{}, blocks...),
		DayTotal:       e.dayTotalLocked(blocks),
		SoundEnabled:   e.settings.SoundEnabled,
		SettingsStamp:  e.settings.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Elsewhere:      e.elsewhereLocked(now),
		ByItself:       e.byItself,
	}
	block, pos := blockPos(blocks, e.completedToday)
	st.BlockIndex = block
	st.PosInBlock = pos
	st.BlockSize = blockSize(blocks, block)
	st.DayComplete = st.DayTotal > 0 && e.completedToday >= st.DayTotal

	if e.active != nil {
		if e.active.Kind == models.KindFocus {
			st.Phase = PhaseFocus
		} else {
			st.Phase = e.nextPhase
		}
		id := e.active.ID
		started := e.active.StartedAt
		st.SessionID = &id
		st.StartedAt = &started
		st.PausedAt = e.active.PausedAt
		st.Paused = e.active.PausedAt != nil
		st.PausedAway = st.Paused && e.pausedAway == id
		st.PausedTotal = e.active.PausedTotalSeconds
		st.PlannedSeconds = e.active.PlannedDurationSeconds
		st.NextPlannedSeconds = st.PlannedSeconds
		st.RemainingSeconds = e.active.RemainingSeconds(now)
		st.Label = e.active.Label
		st.Task = e.active.TaskRef()
		st.ResumesFocus = e.active.Kind != models.KindFocus && e.interrupted != uuid.Nil
	} else if e.nextPhase == PhaseFocus {
		st.NextPlannedSeconds = e.plannedFocusLocked()
		st.AwaitsReturn = e.awaiting
	} else {
		st.NextPlannedSeconds = e.plannedBreakLocked(e.nextPhase)
	}
	return st
}

func (e *Engine) notifyLocked(reason string) {
	e.notify(e.snapshotLocked(), reason)
}

func (e *Engine) countDayLocked(ctx context.Context, now time.Time) (completed, credit int, err error) {
	today := e.days.Of(now)
	completed, err = e.store.Sessions().CountCompletedFocusBetween(ctx, today.From, today.To)
	if err != nil {
		return 0, 0, err
	}
	sessions, err := e.store.Sessions().ListRange(ctx, today.From, today.To)
	if err != nil {
		return 0, 0, err
	}
	for _, s := range sessions {
		if s.Kind == models.KindFocus && s.EndedAt != nil {
			credit += s.Credit()
		}
	}
	return completed, credit, nil
}

func (e *Engine) recountDayLocked(ctx context.Context, now time.Time) error {
	completed, credit, err := e.countDayLocked(ctx, now)
	if err != nil {
		return err
	}
	e.completedToday = completed
	e.creditToday = credit
	e.dayKey = e.days.Of(now).Key
	if e.active == nil {
		e.nextPhase = PhaseFocus
	}
	return nil
}

func breakPhaseAfter(blocks []int, completed int) Phase {
	if completed <= 0 {
		return PhaseShortBreak
	}
	block, pos := blockPos(blocks, completed-1)
	if pos == blockSize(blocks, block)-1 {
		return PhaseLongBreak
	}
	return PhaseShortBreak
}

func blockPos(blocks []int, idx int) (int, int) {
	if len(blocks) == 0 {
		blocks = []int{4}
	}
	block := 0
	for {
		size := blockSize(blocks, block)
		if idx < size {
			return block, idx
		}
		idx -= size
		block++
	}
}

func blockSize(blocks []int, block int) int {
	if len(blocks) == 0 {
		return 4
	}
	if block >= len(blocks) {
		return blocks[len(blocks)-1]
	}
	return blocks[block]
}

func sum(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}

func (e *Engine) sameDayLocked(at, now time.Time) bool {
	return e.days.Of(now).Has(at)
}

func (e *Engine) Today() days.Day {
	return e.days.Of(e.clock.Now())
}

func (e *Engine) Days() days.Source {
	return e.days
}
