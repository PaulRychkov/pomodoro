package activity

import (
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

type KindTotals struct {
	Useful    int `json:"useful_seconds"`
	Unplanned int `json:"unplanned_seconds"`
	Remote    int `json:"remote_seconds"`
	Rest      int `json:"rest_seconds"`
	Idle      int `json:"inactive_screen_seconds"`
	Unknown   int `json:"unknown_seconds"`
}

type ActivityTotal struct {
	Activity string `json:"activity"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Seconds  int    `json:"seconds"`
}

type TopicTotal struct {
	Topic    string `json:"topic"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Seconds  int    `json:"seconds"`
}

type AppTotal struct {
	App     string `json:"app"`
	Kind    string `json:"kind"`
	Seconds int    `json:"seconds"`
}

type InactiveInterval struct {
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	Seconds       int       `json:"seconds"`
	Activity      string    `json:"activity"`
	App           string    `json:"app"`
	SessionID     string    `json:"session_id,omitempty"`
	PausedSession bool      `json:"paused_session"`
}

type Report struct {
	Date           string                `json:"date"`
	DayFrom        time.Time             `json:"day_from"`
	DayTo          time.Time             `json:"day_to"`
	LaptopUntil    *time.Time            `json:"laptop_until,omitempty"`
	Totals         KindTotals            `json:"totals"`
	Activities     []ActivityTotal       `json:"activities"`
	Topics         []TopicTotal          `json:"topics"`
	Apps           []AppTotal            `json:"apps"`
	InactiveScreen []InactiveInterval    `json:"inactive_screen"`
	PausedByIdle   int                   `json:"pomodoros_paused_by_inactivity"`
	PausedByRest   int                   `json:"pomodoros_paused_by_rest"`
	Segments       int                   `json:"segments"`
	Timeline       []TimelineEntry       `json:"timeline"`
	Browser        browserhistory.Report `json:"browser"`
}

type SessionActivity struct {
	SessionID  uuid.UUID       `json:"session_id"`
	Useful     int             `json:"useful_seconds"`
	Activities []ActivityTotal `json:"activities"`
}

const minInactiveListed = 60

func SessionTotals(sessionID uuid.UUID, segs []models.ActivitySegment) SessionActivity {
	out := SessionActivity{SessionID: sessionID, Activities: []ActivityTotal{}}
	byName := map[string]*ActivityTotal{}
	for _, s := range segs {
		if s.SessionID == nil || *s.SessionID != sessionID || s.PausedSession {
			continue
		}
		if s.Kind != models.ActivityUseful && s.Kind != models.ActivityRemote {
			continue
		}
		sec := s.Seconds()
		if sec == 0 {
			continue
		}
		name := s.Activity
		if name == "" {
			name = summaryFor(s.Category)
		}
		if byName[name] == nil {
			byName[name] = &ActivityTotal{Activity: name, Kind: s.Kind, Category: s.Category}
		}
		byName[name].Seconds += sec
		out.Useful += sec
	}
	for _, a := range byName {
		out.Activities = append(out.Activities, *a)
	}
	sort.Slice(out.Activities, func(i, j int) bool {
		a, b := out.Activities[i], out.Activities[j]
		if a.Seconds != b.Seconds {
			return a.Seconds > b.Seconds
		}
		return a.Activity < b.Activity
	})
	return out
}

func clip(s models.ActivitySegment, from, to time.Time) int {
	start, end := s.StartedAt, s.EndedAt
	if start.Before(from) {
		start = from
	}
	if end.After(to) {
		end = to
	}
	if !end.After(start) {
		return 0
	}
	return int(end.Sub(start) / time.Second)
}

func BuildReport(date string, from, to time.Time, segs []models.ActivitySegment) Report {
	count := len(segs)
	segs = Overlay(segs)
	r := Report{
		Date: date, DayFrom: from, DayTo: to, Activities: []ActivityTotal{}, Topics: []TopicTotal{}, Apps: []AppTotal{}, InactiveScreen: []InactiveInterval{}, Segments: count,
		Timeline: BuildTimeline(from, to, segs), Browser: browserhistory.EmptyReport(),
	}
	acts := map[[2]string]*ActivityTotal{}
	topics := map[[3]string]*TopicTotal{}
	apps := map[[2]string]*AppTotal{}
	for _, s := range segs {
		sec := clip(s, from, to)
		if sec == 0 {
			continue
		}
		switch s.Kind {
		case models.ActivityUseful:
			r.Totals.Useful += sec
		case models.ActivityUnplanned:
			r.Totals.Unplanned += sec
		case models.ActivityRemote:
			r.Totals.Remote += sec
		case models.ActivityRest:
			r.Totals.Rest += sec
			if s.PausedSession {
				r.PausedByRest++
			}
		case models.ActivityIdle:
			r.Totals.Idle += sec
			if s.PausedSession {
				r.PausedByIdle++
			}
			if sec >= minInactiveListed || s.PausedSession {
				gap := InactiveInterval{
					From: s.StartedAt, To: s.EndedAt, Seconds: sec, Activity: s.Activity, App: s.App,
					PausedSession: s.PausedSession,
				}
				if s.SessionID != nil {
					gap.SessionID = s.SessionID.String()
				}
				r.InactiveScreen = append(r.InactiveScreen, gap)
			}
			continue
		default:
			r.Totals.Unknown += sec
		}
		name := s.Activity
		if name == "" {
			name = summaryFor(s.Category)
		}
		ak := [2]string{s.Kind, name}
		if acts[ak] == nil {
			acts[ak] = &ActivityTotal{Activity: name, Kind: s.Kind, Category: s.Category}
		}
		acts[ak].Seconds += sec
		if s.Topic != "" {
			tk := [3]string{s.Kind, s.Category, s.Topic}
			if topics[tk] == nil {
				topics[tk] = &TopicTotal{Topic: s.Topic, Kind: s.Kind, Category: s.Category}
			}
			topics[tk].Seconds += sec
		}
		if !IsLaptopSegment(s) {
			continue
		}
		pk := [2]string{s.Kind, s.App}
		if apps[pk] == nil {
			apps[pk] = &AppTotal{App: s.App, Kind: s.Kind}
		}
		apps[pk].Seconds += sec
	}
	for _, a := range acts {
		r.Activities = append(r.Activities, *a)
	}
	for _, t := range topics {
		r.Topics = append(r.Topics, *t)
	}
	for _, a := range apps {
		r.Apps = append(r.Apps, *a)
	}
	sort.Slice(r.Topics, func(i, j int) bool {
		if r.Topics[i].Seconds != r.Topics[j].Seconds {
			return r.Topics[i].Seconds > r.Topics[j].Seconds
		}
		return r.Topics[i].Topic < r.Topics[j].Topic
	})
	sort.Slice(r.Activities, func(i, j int) bool { return r.Activities[i].Seconds > r.Activities[j].Seconds })
	sort.Slice(r.Apps, func(i, j int) bool { return r.Apps[i].Seconds > r.Apps[j].Seconds })
	return r
}
