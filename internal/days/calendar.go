package days

import (
	"context"
	"fmt"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	refreshEvery = time.Minute
	readTimeout  = 5 * time.Second
)

type Calendar struct {
	DB       *gorm.DB
	Location *time.Location
	Now      func() time.Time

	mu     sync.Mutex
	starts map[string]cachedStart
}

type cachedStart struct {
	at    time.Time
	until time.Time
}

func (c *Calendar) location() *time.Location {
	if c.Location != nil {
		return c.Location
	}
	return time.Local
}

func (c *Calendar) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Calendar) Of(t time.Time) Day {
	return c.OfIn(t, c.location())
}

func (c *Calendar) On(key string) (Day, error) {
	return c.OnIn(key, c.location())
}

func (c *Calendar) OfIn(t time.Time, loc *time.Location) Day {
	local := t.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	if t.Before(c.start(today)) {
		today = today.AddDate(0, 0, -1)
	}
	return c.day(today)
}

func (c *Calendar) OnIn(key string, loc *time.Location) (Day, error) {
	at, err := parse(key, loc)
	if err != nil {
		return Day{}, err
	}
	return c.day(at), nil
}

func (c *Calendar) day(at time.Time) Day {
	return Day{Key: at.Format(KeyLayout), From: c.start(at), To: c.start(at.AddDate(0, 0, 1))}
}

func (c *Calendar) Forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.starts = nil
}

func (c *Calendar) start(midnight time.Time) time.Time {
	now := c.now()
	if now.Before(midnight) {
		return midnight
	}
	key := midnight.Format(time.RFC3339)
	c.mu.Lock()
	defer c.mu.Unlock()
	if kept, ok := c.starts[key]; ok && now.Before(kept.until) {
		return kept.at
	}
	at := c.read(midnight, now)
	if c.starts == nil {
		c.starts = map[string]cachedStart{}
	}
	c.starts[key] = cachedStart{at: at, until: now.Add(refreshEvery)}
	return at
}

func (c *Calendar) read(midnight, now time.Time) time.Time {
	ctx, done := context.WithTimeout(context.Background(), readTimeout)
	defer done()
	db := c.DB.WithContext(ctx)
	latest := activeStart(db)
	var known []models.DayStart
	if err := db.Where("date = ?", midnight.Format(KeyLayout)).Limit(1).Find(&known).Error; err == nil && len(known) > 0 {
		return startOf(midnight, now, known[0].StartsAt, nil, latest)
	}
	var rows []models.ActivitySegment
	err := db.Select("started_at", "ended_at").
		Where("source = ? AND kind <> ? AND ended_at > ? AND started_at < ?",
			models.SourceLaptop, models.ActivityIdle, midnight.Add(-NightGap), midnight.Add(latestStart)).
		Order("started_at").Find(&rows).Error
	if err != nil {
		return midnight
	}
	awake := make([]Awake, 0, len(rows))
	for _, r := range rows {
		awake = append(awake, Awake{From: r.StartedAt, To: r.EndedAt})
	}
	return startOf(midnight, now, time.Time{}, awake, latest)
}

func activeStart(db *gorm.DB) time.Duration {
	var minutes []int
	err := db.Model(&models.Settings{}).Where("id = ?", 1).Limit(1).Pluck("day_start_minutes", &minutes).Error
	if err != nil || len(minutes) == 0 {
		return models.DefaultDayStartMin * time.Minute
	}
	return time.Duration(minutes[0]) * time.Minute
}

func Save(ctx context.Context, db *gorm.DB, starts []models.DayStart) (int, error) {
	for i := range starts {
		if _, err := parse(starts[i].Date, time.UTC); err != nil {
			return 0, err
		}
		if starts[i].StartsAt.IsZero() {
			return 0, fmt.Errorf("date %s has no start", starts[i].Date)
		}
		if starts[i].UpdatedAt.IsZero() {
			starts[i].UpdatedAt = time.Now().UTC()
		}
	}
	if len(starts) == 0 {
		return 0, nil
	}
	res := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{"starts_at", "source", "updated_at"}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Expr{
			SQL: "excluded.starts_at <> day_starts.starts_at AND excluded.updated_at > day_starts.updated_at",
		}}},
	}).Create(&starts)
	if res.Error != nil {
		return 0, fmt.Errorf("save the starts of days: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}
