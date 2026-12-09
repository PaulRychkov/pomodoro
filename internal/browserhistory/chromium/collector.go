package chromium

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	DefaultInterval      = 5 * time.Minute
	DefaultBackfill      = 14 * 24 * time.Hour
	unchangedRereadDelay = 30 * time.Minute
)

type VisitStore interface {
	SaveVisits(ctx context.Context, visits []models.BrowserVisit) (int64, error)
	Cursor(ctx context.Context, key browserhistory.SourceKey) (browserhistory.Cursor, error)
	SaveCursor(ctx context.Context, key browserhistory.SourceKey, c browserhistory.Cursor) error
}

type Options struct {
	Browsers []Browser
	DeviceID string
	Interval time.Duration
	Backfill time.Duration
}

type lastRead struct {
	fingerprint string
	at          time.Time
}

type Collector struct {
	opts     Options
	store    VisitStore
	enabled  func() bool
	log      *zap.Logger
	now      func() time.Time
	lastRead map[string]lastRead
}

func NewCollector(opts Options, store VisitStore, enabled func() bool, log *zap.Logger) *Collector {
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	if opts.Backfill <= 0 {
		opts.Backfill = DefaultBackfill
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Collector{opts: opts, store: store, enabled: enabled, log: log, now: time.Now, lastRead: map[string]lastRead{}}
}

func (c *Collector) Run(ctx context.Context) {
	ticker := time.NewTicker(c.opts.Interval)
	defer ticker.Stop()
	for {
		c.collectIfEnabled(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Collector) Enabled() bool {
	return c.enabled == nil || c.enabled()
}

func (c *Collector) collectIfEnabled(ctx context.Context) {
	if !c.Enabled() {
		return
	}
	saved, err := c.Collect(ctx)
	if err != nil && ctx.Err() == nil {
		c.log.Warn("история браузера: сбор не удался", zap.Error(err))
	}
	if saved > 0 {
		c.log.Info("история браузера: сохранены новые посещения", zap.Int64("visits", saved))
	}
}

func (c *Collector) Collect(ctx context.Context) (int64, error) {
	var total int64
	var errs []error
	for _, p := range FindProfiles(c.opts.Browsers) {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		saved, err := c.collectProfile(ctx, p)
		total += saved
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %q: %w", p.Browser, p.Name, err))
		}
	}
	return total, errors.Join(errs...)
}

func (c *Collector) collectProfile(ctx context.Context, p Profile) (int64, error) {
	now := c.now()
	state := fingerprint(p.HistoryPath)
	if prev, ok := c.lastRead[p.HistoryPath]; ok && prev.fingerprint == state && now.Sub(prev.at) < unchangedRereadDelay {
		return 0, nil
	}
	key := browserhistory.SourceKey{DeviceID: c.opts.DeviceID, Browser: p.Browser, Profile: p.Name}
	after, err := c.store.Cursor(ctx, key)
	if err != nil {
		return 0, err
	}
	floor := ToWebKit(now.Add(-c.opts.Backfill))
	rows, next, err := ReadVisits(ctx, p.HistoryPath, after, floor)
	if err != nil {
		return 0, err
	}
	visits := make([]models.BrowserVisit, 0, len(rows))
	for _, r := range rows {
		if v, ok := visitOf(r, p, c.opts.DeviceID); ok {
			visits = append(visits, v)
		}
	}
	saved, err := c.store.SaveVisits(ctx, visits)
	if err != nil {
		return 0, err
	}
	if next != after {
		if err := c.store.SaveCursor(ctx, key, next); err != nil {
			return saved, err
		}
	}
	c.lastRead[p.HistoryPath] = lastRead{fingerprint: state, at: now}
	return saved, nil
}

func visitOf(r Row, p Profile, deviceID string) (models.BrowserVisit, bool) {
	if IsSubframe(r.Transition) {
		return models.BrowserVisit{}, false
	}
	return browserhistory.Normalize(models.BrowserVisit{
		VisitedAt:       FromWebKit(r.VisitTime),
		DeviceID:        deviceID,
		Browser:         p.Browser,
		Profile:         p.Name,
		URL:             r.URL,
		Title:           r.Title,
		DurationSeconds: int(r.DurationMicros / int64(time.Second/time.Microsecond)),
		Transition:      TransitionName(r.Transition),
		OriginDevice:    r.OriginatorCacheGUID,
	})
}
