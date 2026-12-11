package activity

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type segmentList []models.ActivitySegment

func (l segmentList) SaveSegment(context.Context, *models.ActivitySegment) error { return nil }

func (l segmentList) ListSegments(_ context.Context, from, to time.Time) ([]models.ActivitySegment, error) {
	var out []models.ActivitySegment
	for _, s := range l {
		if s.StartedAt.Before(to) && s.EndedAt.After(from) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (l segmentList) ListSessionSegments(context.Context, uuid.UUID) ([]models.ActivitySegment, error) {
	return nil, nil
}

func (l segmentList) PruneSegments(context.Context, time.Time) error { return nil }

func seg(kind, activity string, from, to time.Time) models.ActivitySegment {
	return models.ActivitySegment{ID: uuid.New(), Kind: kind, Activity: activity, App: "chrome", Title: activity, StartedAt: from, EndedAt: to}
}

func TestLiveStatusFromStoredSegmentsJoinsTheRestRun(t *testing.T) {
	now := time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return now.Add(time.Duration(min) * time.Minute) }
	svc := &Service{Store: segmentList{
		seg(models.ActivityUseful, "Код", at(-90), at(-41)),
		seg(models.ActivityRest, "Игры", at(-40), at(-25)),
		seg(models.ActivityRest, "Развлекательное видео", at(-24), at(-1)),
	}, Now: func() time.Time { return now }}
	st, err := svc.LiveStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Tracking || st.Kind != models.ActivityRest || st.Activity != "Развлекательное видео" {
		t.Fatalf("status %+v", st)
	}
	if st.RestSince == nil || !st.RestSince.Equal(at(-40)) {
		t.Fatalf("rest must count from the first rest segment of the run: %v", st.RestSince)
	}
}

func TestLiveStatusBreaksTheRestRunOnWorkOrAGap(t *testing.T) {
	now := time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return now.Add(time.Duration(min) * time.Minute) }
	cases := []struct {
		name string
		segs segmentList
		want time.Time
	}{
		{"work in between", segmentList{
			seg(models.ActivityRest, "Игры", at(-60), at(-30)),
			seg(models.ActivityUseful, "Код", at(-30), at(-20)),
			seg(models.ActivityRest, "Игры", at(-20), at(0)),
		}, at(-20)},
		{"laptop away for ten minutes", segmentList{
			seg(models.ActivityRest, "Игры", at(-60), at(-30)),
			seg(models.ActivityRest, "Игры", at(-20), at(0)),
		}, at(-20)},
	}
	for _, c := range cases {
		st := statusFromSegments(c.segs, now)
		if st.RestSince == nil || !st.RestSince.Equal(c.want) {
			t.Errorf("%s: rest since %v, want %v", c.name, st.RestSince, c.want)
		}
	}
}

func TestLiveStatusIsEmptyWhenTheLaptopIsSilent(t *testing.T) {
	now := time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)
	st := statusFromSegments(segmentList{seg(models.ActivityRest, "Игры", now.Add(-time.Hour), now.Add(-10*time.Minute))}, now)
	if st.Tracking || st.RestSince != nil {
		t.Fatalf("a segment last written 10 minutes ago is not live: %+v", st)
	}
	useful := statusFromSegments(segmentList{seg(models.ActivityUseful, "Код", now.Add(-time.Hour), now)}, now)
	if !useful.Tracking || useful.Kind != models.ActivityUseful || useful.RestSince != nil {
		t.Fatalf("useful work has no rest start: %+v", useful)
	}
}
