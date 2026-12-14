package activity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

var ErrBadDate = errors.New("date must be YYYY-MM-DD")

type VisitSource interface {
	ListVisits(ctx context.Context, from, to time.Time) ([]models.BrowserVisit, error)
}

type Service struct {
	Store   SegmentStore
	Visits  VisitSource
	Tracker *Tracker
	Now     func() time.Time
	Days    days.ZonedSource
}

func (s *Service) calendar() days.ZonedSource {
	if s.Days != nil {
		return s.Days
	}
	return days.Midnight{}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) Report(ctx context.Context, date string) (Report, error) {
	return s.ReportIn(ctx, date, time.Local)
}

func (s *Service) ReportIn(ctx context.Context, date string, loc *time.Location) (Report, error) {
	return s.reportOf(ctx, date, loc, nil)
}

func (s *Service) LaptopReportIn(ctx context.Context, date string, loc *time.Location) (Report, error) {
	return s.reportOf(ctx, date, loc, IsLaptopSegment)
}

func (s *Service) reportOf(ctx context.Context, date string, loc *time.Location, keep func(models.ActivitySegment) bool) (Report, error) {
	if loc == nil {
		loc = time.Local
	}
	if date == "" {
		date = s.calendar().OfIn(s.now(), loc).Key
	}
	day, err := s.calendar().OnIn(date, loc)
	if err != nil {
		return Report{}, ErrBadDate
	}
	from, to := day.From, day.To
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
	if keep != nil {
		kept := segs[:0:0]
		for _, seg := range segs {
			if keep(seg) {
				kept = append(kept, seg)
			}
		}
		segs = kept
	}
	r := BuildReport(date, from, to, segs)
	if r.LaptopUntil, err = s.laptopUntil(ctx); err != nil {
		return Report{}, err
	}
	if s.Visits != nil {
		visits, err := s.Visits.ListVisits(ctx, from, to)
		if err != nil {
			return Report{}, err
		}
		r.Browser = browserhistory.BuildReport(visits, loc)
	}
	return r, nil
}

type lastWriter interface {
	LastWritten(ctx context.Context) (time.Time, error)
}

func (s *Service) laptopUntil(ctx context.Context) (*time.Time, error) {
	written, ok := s.Store.(lastWriter)
	if !ok {
		return nil, nil
	}
	last, err := written.LastWritten(ctx)
	if err != nil || last.IsZero() {
		return nil, err
	}
	return &last, nil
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
