package plan

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

var (
	ErrSlotNotFound = errors.New("plan slot not found")
	ErrSlotDone     = errors.New("plan slot is already done")
	ErrNoBreak      = errors.New("no break is running")
)

type Focuser interface {
	ActiveSession() *models.Session
	SwitchFocus(ctx context.Context, resume *uuid.UUID, task *models.TaskRef, label *string, plannedSeconds int) (*uuid.UUID, error)
	DropBreak(ctx context.Context, id uuid.UUID) error
	InterruptedFocus(ctx context.Context) *uuid.UUID
}

const (
	SessionRunning = "running"
	SessionPaused  = "paused"
	SessionDone    = "done"
	SessionStopped = "stopped"
)

type daySessions struct {
	at      time.Time
	byID    map[uuid.UUID]models.Session
	done    []*models.Session
	current *models.Session
	linked  map[uuid.UUID]bool
}

func collectDaySessions(at time.Time, sessions []models.Session, rows []models.PlanSlot, completed int, current *models.Session) daySessions {
	ds := daySessions{at: at, byID: map[uuid.UUID]models.Session{}, current: current, linked: map[uuid.UUID]bool{}}
	var finished []models.Session
	for _, s := range sessions {
		ds.byID[s.ID] = s
		if isCompletedFocus(s) {
			finished = append(finished, s)
		}
	}
	sort.SliceStable(finished, func(i, j int) bool { return finished[i].EndedAt.Before(*finished[j].EndedAt) })
	for _, sl := range rows {
		if sl.SessionID != nil {
			ds.linked[*sl.SessionID] = true
		}
	}

	ds.done = make([]*models.Session, max(completed, 0))
	used := map[uuid.UUID]bool{}
	for i := range ds.done {
		if i >= len(rows) || rows[i].SessionID == nil {
			continue
		}
		if s, ok := ds.byID[*rows[i].SessionID]; ok && isCompletedFocus(s) {
			ds.done[i] = &s
			used[s.ID] = true
		}
	}
	next := 0
	for i := range ds.done {
		if ds.done[i] != nil {
			continue
		}
		for next < len(finished) && used[finished[next].ID] {
			next++
		}
		if next < len(finished) {
			s := finished[next]
			ds.done[i] = &s
			used[s.ID] = true
			next++
		}
	}
	return ds
}

func isCompletedFocus(s models.Session) bool {
	return s.Kind == models.KindFocus && s.EndedAt != nil && s.Outcome != nil && *s.Outcome == models.OutcomeCompleted
}

func (ds daySessions) doneStarts() []int {
	starts := make([]int, len(ds.done))
	for i, s := range ds.done {
		starts[i] = -1
		if s != nil {
			starts[i] = minuteOfDay(s.StartedAt.Local())
		}
	}
	return starts
}

func (ds daySessions) sessionOf(sl models.PlanSlot, completed int) *models.Session {
	if sl.Idx < completed {
		if sl.Idx < len(ds.done) {
			return ds.done[sl.Idx]
		}
		return nil
	}
	cur := ds.current
	if cur != nil && cur.Kind == models.KindFocus {
		if sl.SessionID != nil && *sl.SessionID == cur.ID {
			return cur
		}
		if sl.Idx == completed && !ds.linked[cur.ID] {
			return cur
		}
	}
	if sl.SessionID == nil {
		return nil
	}
	if s, ok := ds.byID[*sl.SessionID]; ok {
		return &s
	}
	return nil
}

func (ds daySessions) describe(view *SlotView, sl models.PlanSlot, completed int) {
	s := ds.sessionOf(sl, completed)
	if s == nil {
		if sl.Idx < completed {
			view.SessionState = SessionDone
		}
		return
	}
	elapsed := s.FocusSecondsAt(ds.at)
	view.ElapsedSeconds = &elapsed
	switch {
	case s.EndedAt != nil && isCompletedFocus(*s):
		view.SessionState = SessionDone
	case s.EndedAt != nil:
		view.SessionState = SessionStopped
	default:
		remaining := s.RemainingSeconds(ds.at)
		view.RemainingSeconds = &remaining
		view.SessionState = SessionRunning
		if s.PausedAt != nil {
			view.SessionState = SessionPaused
		}
	}
}

func (s *Service) activeSession(ctx context.Context) *models.Session {
	if s.Focus != nil {
		return s.Focus.ActiveSession()
	}
	a, err := s.Store.Sessions().FindActive(ctx)
	if err != nil {
		return nil
	}
	return a
}

func (s *Service) openFocusSessions(ctx context.Context) (map[uuid.UUID]bool, error) {
	hanging, err := s.Store.Sessions().ListHanging(ctx)
	if err != nil {
		return nil, err
	}
	open := map[uuid.UUID]bool{}
	for _, h := range hanging {
		if h.IsOpenFocus() {
			open[h.ID] = true
		}
	}
	return open, nil
}

func (s *Service) StartSlot(ctx context.Context, idx int) error {
	if s.Focus == nil {
		return errors.New("start plan slot: focus engine is not configured")
	}
	s.building.Lock()
	defer s.building.Unlock()

	date := s.today()
	rows, err := s.Store.Plans().ListDay(ctx, date)
	if err != nil {
		return err
	}
	pos := positionOf(rows, idx)
	if pos < 0 {
		return fmt.Errorf("%w: %d", ErrSlotNotFound, idx)
	}
	completed := s.Completed()
	cur := positionOf(rows, completed)
	if idx < completed || cur < 0 {
		return fmt.Errorf("%w: %d", ErrSlotDone, idx)
	}
	open, err := s.openFocusSessions(ctx)
	if err != nil {
		return err
	}
	if active := s.Focus.ActiveSession(); active != nil && active.Kind == models.KindFocus {
		if _, from := claimSlot(rows, cur, active.ID, open); from >= 0 {
			pos = shiftedPosition(pos, from, cur)
		}
		open[active.ID] = true
	}

	moveContent(rows, pos, cur)
	target := rows[cur]
	var resume *uuid.UUID
	if target.SessionID != nil && open[*target.SessionID] {
		resume = target.SessionID
	}
	settings := s.Settings()
	planned := settings.FocusDurationSeconds
	if focus := cappedFocus(target, settings.FocusDurationSeconds); focus != nil && *focus > 0 {
		planned = *focus
	}
	id, err := s.Focus.SwitchFocus(ctx, resume, target.Task(), target.Label, planned)
	if err != nil {
		return err
	}
	rows[cur].SessionID = id
	if err := s.Store.Plans().ReplaceDay(ctx, date, rows); err != nil {
		return err
	}
	s.remember(date, rows, planBlocks(rows, durationsOf(settings)))
	return nil
}

func (s *Service) SkipBreak(ctx context.Context) error {
	if s.Focus == nil {
		return errors.New("skip break: focus engine is not configured")
	}
	active := s.Focus.ActiveSession()
	if active == nil || active.Kind == models.KindFocus {
		return ErrNoBreak
	}
	if err := s.startTopic(ctx); err != nil {
		return err
	}
	if err := s.Focus.DropBreak(ctx, active.ID); err != nil {
		return fmt.Errorf("skip break: %w", err)
	}
	return nil
}

func (s *Service) ResumeInterrupted(ctx context.Context) (bool, error) {
	if s.Focus == nil {
		return false, nil
	}
	id := s.Focus.InterruptedFocus(ctx)
	if id == nil {
		return false, nil
	}
	if rows, err := s.Store.Plans().ListDay(ctx, s.today()); err == nil {
		for _, sl := range rows {
			if sl.SessionID != nil && *sl.SessionID == *id && sl.Idx >= s.Completed() {
				return true, s.StartSlot(ctx, sl.Idx)
			}
		}
	}
	if _, err := s.Focus.SwitchFocus(ctx, id, nil, nil, 0); err != nil {
		return true, fmt.Errorf("resume interrupted focus: %w", err)
	}
	return true, nil
}

func (s *Service) startTopic(ctx context.Context) error {
	if ok, err := s.ResumeInterrupted(ctx); ok {
		return err
	}
	task, label := s.lastFocusTopic(ctx)
	if views, err := s.Day(ctx, false); err == nil {
		if idx, ok := slotOfTopic(views, s.Completed(), task, label); ok {
			return s.StartSlot(ctx, idx)
		}
	}
	if _, err := s.Focus.SwitchFocus(ctx, nil, task, label, 0); err != nil {
		return fmt.Errorf("skip break: %w", err)
	}
	return nil
}

func (s *Service) lastFocusTopic(ctx context.Context) (*models.TaskRef, *string) {
	now := s.now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	sessions, err := s.Store.Sessions().ListRange(ctx, dayStart, now.Add(time.Second))
	if err != nil {
		return nil, nil
	}
	var last *models.Session
	for i := range sessions {
		ses := &sessions[i]
		if ses.Kind != models.KindFocus || ses.EndedAt == nil {
			continue
		}
		if last == nil || ses.EndedAt.After(*last.EndedAt) {
			last = ses
		}
	}
	if last == nil {
		return nil, nil
	}
	return last.TaskRef(), last.Label
}

func slotOfTopic(views []SlotView, completed int, task *models.TaskRef, label *string) (int, bool) {
	for _, v := range views {
		if v.Idx < completed || v.Done || v.Overflow || v.SessionState == SessionDone || v.SessionState == SessionStopped {
			continue
		}
		switch {
		case task != nil:
			if v.Task != nil && v.Task.ExternalID == task.ExternalID {
				return v.Idx, true
			}
		case label != nil:
			if v.Task == nil && v.Label != nil && strings.EqualFold(*v.Label, *label) {
				return v.Idx, true
			}
		default:
			return v.Idx, true
		}
	}
	return 0, false
}

func (s *Service) LinkActive(ctx context.Context) error {
	if s.Focus == nil {
		return nil
	}
	s.building.Lock()
	defer s.building.Unlock()

	active := s.Focus.ActiveSession()
	if active == nil || active.Kind != models.KindFocus {
		return nil
	}
	date := s.today()
	rows, err := s.Store.Plans().ListDay(ctx, date)
	if err != nil {
		return err
	}
	cur := positionOf(rows, s.Completed())
	if cur < 0 {
		return nil
	}
	open, err := s.openFocusSessions(ctx)
	if err != nil {
		return err
	}
	changed, _ := claimSlot(rows, cur, active.ID, open)
	if !changed {
		return nil
	}
	if err := s.Store.Plans().ReplaceDay(ctx, date, rows); err != nil {
		return err
	}
	s.remember(date, rows, planBlocks(rows, durationsOf(s.Settings())))
	return nil
}

func claimSlot(rows []models.PlanSlot, cur int, id uuid.UUID, open map[uuid.UUID]bool) (bool, int) {
	for _, sl := range rows {
		if sl.SessionID != nil && *sl.SessionID == id {
			return false, -1
		}
	}
	if cur < 0 || cur >= len(rows) {
		return false, -1
	}
	holdsOpen := func(i int) bool { return rows[i].SessionID != nil && open[*rows[i].SessionID] }
	if !holdsOpen(cur) {
		rows[cur].SessionID = &id
		return true, -1
	}
	free := cur + 1
	for free < len(rows) && holdsOpen(free) {
		free++
	}
	if free >= len(rows) {
		return false, -1
	}
	moveContent(rows, free, cur)
	rows[cur].SessionID = &id
	return true, free
}

func shiftedPosition(pos, from, to int) int {
	switch {
	case pos == from:
		return to
	case from > to && pos >= to && pos < from:
		return pos + 1
	case from < to && pos > from && pos <= to:
		return pos - 1
	}
	return pos
}

func positionOf(rows []models.PlanSlot, idx int) int {
	for i, sl := range rows {
		if sl.Idx == idx {
			return i
		}
	}
	return -1
}

func moveContent(rows []models.PlanSlot, from, to int) {
	if from == to {
		return
	}
	moving := rows[from]
	if from > to {
		for i := from; i > to; i-- {
			copyContent(&rows[i], rows[i-1])
		}
	} else {
		for i := from; i < to; i++ {
			copyContent(&rows[i], rows[i+1])
		}
	}
	copyContent(&rows[to], moving)
}

func copyContent(dst *models.PlanSlot, src models.PlanSlot) {
	dst.TaskSource, dst.TaskExternalID, dst.TaskTitle, dst.Label = src.TaskSource, src.TaskExternalID, src.TaskTitle, src.Label
	dst.Pinned, dst.PinnedFocus, dst.PinnedBreak = src.Pinned, src.PinnedFocus, src.PinnedBreak
	if src.FocusSeconds != nil {
		dst.FocusSeconds = src.FocusSeconds
	}
	if src.BreakSeconds != nil {
		dst.BreakSeconds = src.BreakSeconds
	}
	dst.SessionID = src.SessionID
}
