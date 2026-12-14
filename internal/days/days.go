package days

import (
	"fmt"
	"time"
)

const KeyLayout = "2006-01-02"

type Day struct {
	Key  string
	From time.Time
	To   time.Time
}

func (d Day) Has(t time.Time) bool {
	return !t.Before(d.From) && t.Before(d.To)
}

func (d Day) Date() time.Time {
	at, err := time.ParseInLocation(KeyLayout, d.Key, d.From.Location())
	if err != nil {
		return d.From
	}
	return at
}

func (d Day) Minute(t time.Time) int {
	return int(t.Sub(d.Date()) / time.Minute)
}

type Source interface {
	Of(t time.Time) Day
	On(key string) (Day, error)
}

type ZonedSource interface {
	OfIn(t time.Time, loc *time.Location) Day
	OnIn(key string, loc *time.Location) (Day, error)
}

type Midnight struct{}

func (m Midnight) Of(t time.Time) Day { return m.OfIn(t, time.Local) }

func (m Midnight) On(key string) (Day, error) { return m.OnIn(key, time.Local) }

func (Midnight) OfIn(t time.Time, loc *time.Location) Day {
	local := t.In(loc)
	return midnightDay(time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc))
}

func (Midnight) OnIn(key string, loc *time.Location) (Day, error) {
	at, err := parse(key, loc)
	if err != nil {
		return Day{}, err
	}
	return midnightDay(at), nil
}

func midnightDay(at time.Time) Day {
	return Day{Key: at.Format(KeyLayout), From: at, To: at.AddDate(0, 0, 1)}
}

func parse(key string, loc *time.Location) (time.Time, error) {
	at, err := time.ParseInLocation(KeyLayout, key, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q: %w", key, err)
	}
	return at, nil
}

type Awake struct {
	From time.Time
	To   time.Time
}

const (
	NightGap    = 3 * time.Hour
	latestStart = 12 * time.Hour
)

func startOf(midnight, now time.Time, known time.Time, awake []Awake, latest time.Duration) time.Time {
	if !known.IsZero() {
		return clamp(known, midnight, midnight.Add(latestStart))
	}
	limit := midnight.Add(min(max(latest, 0), latestStart))
	last := time.Time{}
	for _, a := range awake {
		if a.To.After(last) && !a.From.After(midnight) {
			last = a.To
		}
	}
	if last.IsZero() || midnight.Sub(last) >= NightGap {
		return midnight
	}
	for _, a := range awake {
		if !a.From.After(midnight) {
			continue
		}
		if a.From.Sub(last) >= NightGap {
			return clamp(last, midnight, limit)
		}
		if a.To.After(last) {
			last = a.To
		}
	}
	if now.Sub(last) >= NightGap {
		return clamp(last, midnight, limit)
	}
	return limit
}

func clamp(at, from, to time.Time) time.Time {
	if at.Before(from) {
		return from
	}
	if at.After(to) {
		return to
	}
	return at.In(from.Location())
}
