package activity

import (
	"sort"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	TimelineInactiveScreen = "inactive_screen"
	TimelineUnknown        = "unknown"
	timelineMergeGap       = 60 * time.Second
	timelineNotes          = 6
)

type TimelineEntry struct {
	Start     string   `json:"start"`
	End       string   `json:"end"`
	Kind      string   `json:"kind"`
	Category  string   `json:"category"`
	Activity  string   `json:"activity"`
	Topics    []string `json:"topics,omitempty"`
	Details   []string `json:"details,omitempty"`
	App       string   `json:"app"`
	Title     string   `json:"title"`
	SessionID string   `json:"session_id"`
}

type timelineSpan struct {
	start, end   time.Time
	kind         string
	category     string
	activity     string
	topics       []string
	details      []string
	app          string
	title        string
	sessionID    string
	leadDuration time.Duration
}

func TimelineKind(kind string) string {
	switch kind {
	case models.ActivityUseful, models.ActivityUnplanned, models.ActivityRemote, models.ActivityRest:
		return kind
	case models.ActivityIdle:
		return TimelineInactiveScreen
	default:
		return TimelineUnknown
	}
}

func timelineActivity(s models.ActivitySegment) string {
	if s.Kind == models.ActivityIdle || s.Activity != "" {
		return s.Activity
	}
	return summaryFor(s.Category)
}

func BuildTimeline(from, to time.Time, segs []models.ActivitySegment) []TimelineEntry {
	spans := make([]timelineSpan, 0, len(segs))
	for _, s := range segs {
		start, end := s.StartedAt, s.EndedAt
		if start.Before(from) {
			start = from
		}
		if end.After(to) {
			end = to
		}
		if !end.After(start) {
			continue
		}
		sessionID := ""
		if s.SessionID != nil {
			sessionID = s.SessionID.String()
		}
		span := timelineSpan{
			start: start, end: end, kind: TimelineKind(s.Kind), activity: timelineActivity(s),
			app: s.App, title: s.Title, sessionID: sessionID, leadDuration: end.Sub(start),
		}
		if s.Kind != models.ActivityIdle {
			span.category = s.Category
			span.topics = noteOnce(nil, s.Topic)
			span.details = noteOnce(nil, s.Detail)
		}
		spans = append(spans, span)
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start.Before(spans[j].start) })

	var merged []timelineSpan
	for _, span := range spans {
		if n := len(merged); n > 0 && continuesSpan(merged[n-1], span) {
			merged[n-1] = joinSpans(merged[n-1], span)
			continue
		}
		merged = append(merged, span)
	}

	loc := from.Location()
	out := make([]TimelineEntry, 0, len(merged))
	for _, span := range merged {
		out = append(out, TimelineEntry{
			Start: span.start.In(loc).Format(time.RFC3339), End: span.end.In(loc).Format(time.RFC3339),
			Kind: span.kind, Category: span.category, Activity: span.activity, Topics: span.topics, Details: span.details,
			App: span.app, Title: span.title, SessionID: span.sessionID,
		})
	}
	return out
}

func continuesSpan(prev, next timelineSpan) bool {
	return prev.kind == next.kind && prev.activity == next.activity && prev.category == next.category &&
		next.start.Sub(prev.end) < timelineMergeGap
}

func noteOnce(list []string, note string) []string {
	if note == "" || len(list) >= timelineNotes {
		return list
	}
	for _, n := range list {
		if n == note {
			return list
		}
	}
	return append(list, note)
}

func joinSpans(prev, next timelineSpan) timelineSpan {
	joined := prev
	if next.end.After(joined.end) {
		joined.end = next.end
	}
	lead, other := prev, next
	if next.leadDuration > prev.leadDuration {
		lead, other = next, prev
	}
	joined.app = firstNonEmpty(lead.app, other.app)
	joined.title = firstNonEmpty(lead.title, other.title)
	joined.sessionID = firstNonEmpty(lead.sessionID, other.sessionID)
	joined.topics = append([]string(nil), prev.topics...)
	joined.details = append([]string(nil), prev.details...)
	for _, n := range next.topics {
		joined.topics = noteOnce(joined.topics, n)
	}
	for _, n := range next.details {
		joined.details = noteOnce(joined.details, n)
	}
	joined.leadDuration = lead.leadDuration
	return joined
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
