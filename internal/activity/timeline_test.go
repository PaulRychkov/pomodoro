package activity

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

var timelineZone = time.FixedZone("UTC+5", 5*3600)

func timelineDay() (time.Time, time.Time) {
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, timelineZone)
	return from, from.AddDate(0, 0, 1)
}

func localSegment(start, end string, kind, activity string) models.ActivitySegment {
	parse := func(clock string) time.Time {
		at, err := time.ParseInLocation("2006-01-02 15:04:05", clock, timelineZone)
		if err != nil {
			panic(err)
		}
		return at.UTC()
	}
	return models.ActivitySegment{ID: uuid.New(), StartedAt: parse(start), EndedAt: parse(end), Kind: kind, Activity: activity}
}

func TestTimelineClipsSegmentsToTheDayInItsZone(t *testing.T) {
	from, to := timelineDay()
	segs := []models.ActivitySegment{
		localSegment("2026-12-09 23:50:00", "2026-12-10 00:20:00", models.ActivityRest, "Видео"),
		localSegment("2026-12-10 23:40:00", "2026-12-11 01:00:00", models.ActivityUseful, "Работа с ИИ и другое"),
		localSegment("2026-12-09 20:00:00", "2026-12-09 21:00:00", models.ActivityUseful, "Вчера"),
		localSegment("2026-12-11 00:00:00", "2026-12-11 00:30:00", models.ActivityUseful, "Завтра"),
		localSegment("2026-12-10 10:00:00", "2026-12-10 10:00:00", models.ActivityUseful, "Пусто"),
	}
	got := BuildTimeline(from, to, segs)
	if len(got) != 2 {
		t.Fatalf("only the parts inside the day are kept: %+v", got)
	}
	if got[0].Start != "2026-12-10T00:00:00+05:00" || got[0].End != "2026-12-10T00:20:00+05:00" || got[0].Kind != "rest" {
		t.Fatalf("segment from the previous evening: %+v", got[0])
	}
	if got[1].Start != "2026-12-10T23:40:00+05:00" || got[1].End != "2026-12-11T00:00:00+05:00" || got[1].Kind != "useful" {
		t.Fatalf("segment running past midnight: %+v", got[1])
	}
	if utc := BuildTimeline(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), segs[:1]); len(utc) != 0 {
		t.Fatalf("the same evening segment is outside the UTC day: %+v", utc)
	}
}

func TestTimelineMergesNeighboursOfTheSameActivity(t *testing.T) {
	from, to := timelineDay()
	session := uuid.New()
	first := localSegment("2026-12-10 09:00:00", "2026-12-10 09:05:00", models.ActivityUseful, "Работа с ИИ и другое")
	first.App, first.Title = "chrome", "Claude"
	second := localSegment("2026-12-10 09:05:30", "2026-12-10 09:30:00", models.ActivityUseful, "Работа с ИИ и другое")
	second.App, second.Title, second.SessionID = "code", "pomodoro - Visual Studio Code", &session
	third := localSegment("2026-12-10 09:30:59", "2026-12-10 09:31:30", models.ActivityUseful, "Работа с ИИ и другое")
	third.App = "WindowsTerminal"
	afterLongGap := localSegment("2026-12-10 09:32:30", "2026-12-10 09:40:00", models.ActivityUseful, "Работа с ИИ и другое")
	otherKind := localSegment("2026-12-10 09:40:10", "2026-12-10 09:41:00", models.ActivityIdle, "Работа с ИИ и другое")
	otherActivity := localSegment("2026-12-10 09:41:00", "2026-12-10 09:50:00", models.ActivityUseful, "Слепая печать")
	overlapping := localSegment("2026-12-10 09:45:00", "2026-12-10 09:55:00", models.ActivityUseful, "Слепая печать")
	exactlyMinuteLater := localSegment("2026-12-10 09:56:00", "2026-12-10 10:00:00", models.ActivityUseful, "Слепая печать")

	got := BuildTimeline(from, to, []models.ActivitySegment{exactlyMinuteLater, overlapping, third, otherActivity, first, otherKind, second, afterLongGap})
	want := []TimelineEntry{
		{Start: "2026-12-10T09:00:00+05:00", End: "2026-12-10T09:31:30+05:00", Kind: "useful", Activity: "Работа с ИИ и другое",
			App: "code", Title: "pomodoro - Visual Studio Code", SessionID: session.String()},
		{Start: "2026-12-10T09:32:30+05:00", End: "2026-12-10T09:40:00+05:00", Kind: "useful", Activity: "Работа с ИИ и другое"},
		{Start: "2026-12-10T09:40:10+05:00", End: "2026-12-10T09:41:00+05:00", Kind: "inactive_screen", Activity: "Работа с ИИ и другое"},
		{Start: "2026-12-10T09:41:00+05:00", End: "2026-12-10T09:55:00+05:00", Kind: "useful", Activity: "Слепая печать"},
		{Start: "2026-12-10T09:56:00+05:00", End: "2026-12-10T10:00:00+05:00", Kind: "useful", Activity: "Слепая печать"},
	}
	if len(got) != len(want) {
		t.Fatalf("timeline: %+v", got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("entry %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestTimelineKeepsSubtypesTopicsAndDetails(t *testing.T) {
	from, to := timelineDay()
	lecture := localSegment("2026-12-10 11:00:00", "2026-12-10 11:20:00", models.ActivityUnplanned, "Научпоп")
	lecture.Category, lecture.Topic, lecture.Detail = CategoryScience, "Спортивная медицина / Реабилитация плеча", "Просмотр на YouTube полезного видео: Плечо"
	second := localSegment("2026-12-10 11:20:00", "2026-12-10 11:35:00", models.ActivityUnplanned, "Научпоп")
	second.Category, second.Topic, second.Detail = CategoryScience, "Спортивная медицина / Колено", "Просмотр на YouTube полезного видео: Колено"
	again := localSegment("2026-12-10 11:35:00", "2026-12-10 11:40:00", models.ActivityUnplanned, "Научпоп")
	again.Category, again.Topic, again.Detail = CategoryScience, lecture.Topic, lecture.Detail
	call := localSegment("2026-12-10 11:40:00", "2026-12-10 12:10:00", models.ActivityRemote, "Работа")
	call.Category, call.Detail = CategoryCall, "Созвон на удалённом рабочем столе"
	work := localSegment("2026-12-10 12:10:00", "2026-12-10 12:30:00", models.ActivityRemote, "Работа")
	work.Category, work.Detail = CategoryWork, "Работа на удалённом рабочем столе"
	idle := localSegment("2026-12-10 12:30:00", "2026-12-10 12:31:00", models.ActivityIdle, "Работа")
	idle.Category, idle.Topic = CategoryWork, "Работа"

	got := BuildTimeline(from, to, []models.ActivitySegment{lecture, second, again, call, work, idle})
	want := []TimelineEntry{
		{Start: "2026-12-10T11:00:00+05:00", End: "2026-12-10T11:40:00+05:00", Kind: "unplanned", Category: CategoryScience, Activity: "Научпоп",
			Topics:  []string{"Спортивная медицина / Реабилитация плеча", "Спортивная медицина / Колено"},
			Details: []string{"Просмотр на YouTube полезного видео: Плечо", "Просмотр на YouTube полезного видео: Колено"}},
		{Start: "2026-12-10T11:40:00+05:00", End: "2026-12-10T12:10:00+05:00", Kind: "remote", Category: CategoryCall, Activity: "Работа",
			Details: []string{"Созвон на удалённом рабочем столе"}},
		{Start: "2026-12-10T12:10:00+05:00", End: "2026-12-10T12:30:00+05:00", Kind: "remote", Category: CategoryWork, Activity: "Работа",
			Details: []string{"Работа на удалённом рабочем столе"}},
		{Start: "2026-12-10T12:30:00+05:00", End: "2026-12-10T12:31:00+05:00", Kind: "inactive_screen", Activity: "Работа"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("timeline:\n got %+v\nwant %+v", got, want)
	}
}

func TestTimelineKindsAndNamesFollowTheTotals(t *testing.T) {
	cases := map[string]string{
		models.ActivityUseful:  "useful",
		models.ActivityRemote:  "remote",
		models.ActivityRest:    "rest",
		models.ActivityIdle:    "inactive_screen",
		models.ActivityUnknown: "unknown",
		"":                     "unknown",
		"something_new":        "unknown",
	}
	for in, want := range cases {
		if got := TimelineKind(in); got != want {
			t.Errorf("kind %q: got %q, want %q", in, got, want)
		}
	}

	from, to := timelineDay()
	unnamed := localSegment("2026-12-10 12:00:00", "2026-12-10 12:10:00", models.ActivityRest, "")
	unnamed.Category = CategoryNews
	idle := localSegment("2026-12-10 12:10:00", "2026-12-10 12:20:00", models.ActivityIdle, "")
	idle.Category = CategoryNews
	got := BuildTimeline(from, to, []models.ActivitySegment{unnamed, idle})
	r := BuildReport("2026-12-10", from, to, []models.ActivitySegment{unnamed, idle})
	if len(got) != 2 || len(r.Activities) != 1 || got[0].Activity != r.Activities[0].Activity || got[0].Activity == "" {
		t.Fatalf("an unnamed segment takes the name the activity list shows: %+v %+v", got, r.Activities)
	}
	if got[1].Activity != "" || got[1].Kind != "inactive_screen" {
		t.Fatalf("inactive screen keeps its stored activity like inactive_screen does: %+v", got[1])
	}
	if r.Totals.Rest != 600 || r.Totals.Idle != 600 {
		t.Fatalf("totals: %+v", r.Totals)
	}
}

func TestReportTimelineJSON(t *testing.T) {
	session := uuid.MustParse("6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11")
	seg := localSegment("2026-12-10 09:00:00", "2026-12-10 09:25:00", models.ActivityRemote, "Работа")
	seg.App, seg.Title, seg.SessionID = "msrdc", "work-pc", &session
	svc := Service{Store: &fixedSegments{segs: []models.ActivitySegment{seg}}}
	r, err := svc.ReportIn(context.Background(), "2026-12-10", timelineZone)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(r)
	want := `"segments":1,"timeline":[{"start":"2026-12-10T09:00:00+05:00","end":"2026-12-10T09:25:00+05:00","kind":"remote","category":"","activity":"Работа","app":"msrdc","title":"work-pc","session_id":"6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11"}],"browser":`
	if !strings.Contains(string(body), want) {
		t.Fatalf("timeline json:\n%s", body)
	}
	empty, _ := json.Marshal(BuildReport("2026-12-10", time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), nil))
	if !strings.Contains(string(empty), `"timeline":[]`) {
		t.Fatalf("an empty day has an empty timeline: %s", empty)
	}
}

type fixedSegments struct {
	segs []models.ActivitySegment
}

func (f *fixedSegments) SaveSegment(context.Context, *models.ActivitySegment) error { return nil }

func (f *fixedSegments) ListSegments(context.Context, time.Time, time.Time) ([]models.ActivitySegment, error) {
	return f.segs, nil
}

func (f *fixedSegments) ListSessionSegments(context.Context, uuid.UUID) ([]models.ActivitySegment, error) {
	return f.segs, nil
}

func (f *fixedSegments) PruneSegments(context.Context, time.Time) error { return nil }
