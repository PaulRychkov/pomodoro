package activity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

var ErrBadDate = errors.New("date must be YYYY-MM-DD")

type Service struct {
	Store   SegmentStore
	Tracker *Tracker
	Now     func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) Report(ctx context.Context, date string) (Report, error) {
	if date == "" {
		date = s.now().Local().Format("2006-01-02")
	}
	from, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return Report{}, ErrBadDate
	}
	to := from.AddDate(0, 0, 1)
	var segs []models.ActivitySegment
	if s.Store != nil {
		segs, err = s.Store.ListSegments(ctx, from, to)
		if err != nil {
			return Report{}, err
		}
	}
	if s.Tracker != nil {
		if cur, ok := s.Tracker.Current(); ok && cur.StartedAt.Before(to) && cur.EndedAt.After(from) {
			segs = withCurrent(segs, cur)
		}
	}
	return BuildReport(date, from, to, segs), nil
}

func (s *Service) Session(ctx context.Context, sessionID uuid.UUID) (SessionActivity, error) {
	var segs []models.ActivitySegment
	if s.Store != nil {
		var err error
		segs, err = s.Store.ListSessionSegments(ctx, sessionID)
		if err != nil {
			return SessionActivity{}, err
		}
	}
	if s.Tracker != nil {
		if cur, ok := s.Tracker.Current(); ok {
			segs = withCurrent(segs, cur)
		}
	}
	return SessionTotals(sessionID, segs), nil
}

func withCurrent(segs []models.ActivitySegment, cur models.ActivitySegment) []models.ActivitySegment {
	for i := range segs {
		if segs[i].ID == cur.ID {
			segs[i] = cur
			return segs
		}
	}
	return append(segs, cur)
}

func (s *Service) Status() Status {
	if s.Tracker == nil {
		return Status{}
	}
	return s.Tracker.Status()
}
