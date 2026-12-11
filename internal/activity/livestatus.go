package activity

import (
	"context"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	statusLookback = 6 * time.Hour
	liveSegmentGap = 3 * time.Minute
	restRunGap     = 2 * time.Minute
)

func (s *Service) LiveStatus(ctx context.Context) (Status, error) {
	if s.Tracker != nil {
		return s.Tracker.Status(), nil
	}
	if s.Store == nil {
		return Status{}, nil
	}
	now := s.now()
	segs, err := s.Store.ListSegments(ctx, now.Add(-statusLookback), now.Add(time.Minute))
	if err != nil {
		return Status{}, err
	}
	return statusFromSegments(segs, now), nil
}

func statusFromSegments(all []models.ActivitySegment, now time.Time) Status {
	segs := make([]models.ActivitySegment, 0, len(all))
	for _, sg := range all {
		if IsLaptopSegment(sg) {
			segs = append(segs, sg)
		}
	}
	last := -1
	for i, sg := range segs {
		if last < 0 || sg.EndedAt.After(segs[last].EndedAt) {
			last = i
		}
	}
	if last < 0 || now.Sub(segs[last].EndedAt) > liveSegmentGap {
		return Status{}
	}
	cur := segs[last]
	since := cur.StartedAt
	st := Status{
		Tracking: true,
		Kind:     cur.Kind,
		Activity: cur.Activity,
		Category: cur.Category,
		App:      cur.App,
		Title:    cur.Title,
		Summary:  cur.Summary,
		Topic:    cur.Topic,
		Detail:   cur.Detail,
		Detector: cur.Detector,
		Since:    &since,
	}
	if cur.Kind != models.ActivityRest && cur.Kind != models.ActivityUnplanned {
		return st
	}
	start := cur.StartedAt
	for i := last - 1; i >= 0; i-- {
		prev := segs[i]
		if prev.Kind != cur.Kind || start.Sub(prev.EndedAt) > restRunGap {
			break
		}
		if prev.StartedAt.Before(start) {
			start = prev.StartedAt
		}
	}
	st.RestSince = &start
	return st
}
