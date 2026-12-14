package syncer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	segmentsPushed = "segments_pushed"
	segmentsPulled = "segments_pulled"
	visitsPushed   = "visits_pushed"
	ownSegments    = "laptop"

	mirrorBatch   = 200
	smallestBatch = 10
	pageTimeout   = 40 * time.Second
	mirrorHistory = 30 * 24 * time.Hour
)

var errStuck = errors.New("the exchange does not move forward")

type Mirror struct {
	Local *Service
	Hub   *Service
	Log   *zap.Logger

	page    int
	patient time.Duration
}

func (m *Mirror) Once(ctx context.Context) error {
	ctx, done := context.WithTimeout(ctx, exchangeTimeout)
	defer done()
	if err := m.pullSegments(ctx); err != nil {
		return fmt.Errorf("activity from the hub: %w", err)
	}
	var segments, visits error
	if err := m.pushSegments(ctx); err != nil {
		segments = fmt.Errorf("activity to the hub: %w", err)
	}
	if err := m.pushVisits(ctx); err != nil {
		visits = fmt.Errorf("browser history to the hub: %w", err)
	}
	return errors.Join(segments, visits)
}

func (m *Mirror) pullSegments(ctx context.Context) error {
	now, err := m.Hub.clock(ctx)
	if err != nil {
		return err
	}
	cursor := m.Local.GetState(ctx, segmentsPulled)
	q := m.Hub.DB.WithContext(ctx)
	if cursor.IsZero() {
		q = q.Where("ended_at > ?", now.Add(-mirrorHistory))
	} else {
		q = q.Where(m.Hub.order().rows+" > ? AND source <> ?", cursor.Add(-pullOverlap), ownSegments)
	}
	var rows []models.ActivitySegment
	if err := q.Order("started_at").Find(&rows).Error; err != nil {
		return err
	}
	if err := keepNewer(m.Local.DB.WithContext(ctx), rows); err != nil {
		return err
	}
	m.Local.SetState(ctx, segmentsPulled, now)
	if cursor.IsZero() {
		m.Log.Info("активность за прошлые дни взята с сервера", zap.Int("segments", len(rows)))
	}
	return nil
}

func (m *Mirror) pushSegments(ctx context.Context) error {
	return pushPages(ctx, m, pages[models.ActivitySegment]{
		cursor: segmentsPushed, by: "updated_at",
		scope: func(q *gorm.DB) *gorm.DB { return q.Where("source = ?", ownSegments) },
		at:    func(s models.ActivitySegment) time.Time { return s.UpdatedAt },
		send:  keepNewer,
	})
}

func (m *Mirror) pushVisits(ctx context.Context) error {
	return pushPages(ctx, m, pages[models.BrowserVisit]{
		cursor: visitsPushed, by: "created_at",
		scope: func(q *gorm.DB) *gorm.DB { return q },
		at:    func(v models.BrowserVisit) time.Time { return v.CreatedAt },
		send: func(hub *gorm.DB, rows []models.BrowserVisit) error {
			return hub.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, mirrorBatch).Error
		},
	})
}

type pages[T any] struct {
	cursor, by string
	scope      func(*gorm.DB) *gorm.DB
	at         func(T) time.Time
	send       func(*gorm.DB, []T) error
}

func (p pages[T]) newest(hub *gorm.DB) (time.Time, error) {
	var row []T
	if err := p.scope(hub).Order(p.by + " DESC").Limit(1).Find(&row).Error; err != nil || len(row) == 0 {
		return time.Time{}, err
	}
	return p.at(row[0]), nil
}

func (m *Mirror) pageSize() int {
	if m.page == 0 {
		return mirrorBatch
	}
	return m.page
}

func (m *Mirror) deliver(ctx context.Context, size int, send func(*gorm.DB) error) (again bool, err error) {
	patience := m.patient
	if patience == 0 {
		patience = pageTimeout
	}
	began := time.Now()
	one, done := context.WithTimeout(ctx, patience)
	defer done()
	err = send(m.Hub.DB.WithContext(one))
	switch {
	case err != nil && one.Err() != nil && ctx.Err() == nil && size > smallestBatch:
		m.page = max(smallestBatch, size/4)
		m.Log.Info("связь с сервером медленная, страница обмена меньше", zap.Int("rows", m.page))
		return true, nil
	case err != nil:
		return false, err
	case time.Since(began) < patience/4:
		m.page = min(mirrorBatch, size*2)
	}
	return false, nil
}

func pushPages[T any](ctx context.Context, m *Mirror, p pages[T]) error {
	asked := false
	for {
		cursor, size := m.Local.GetState(ctx, p.cursor), m.pageSize()
		read := func() *gorm.DB { return p.scope(m.Local.DB.WithContext(ctx)) }
		var rows []T
		if err := read().Where(p.by+" > ?", cursor).Order(p.by).Limit(size).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		full := len(rows) == size
		if full && !asked {
			asked = true
			newest, err := p.newest(m.Hub.DB.WithContext(ctx))
			if err != nil {
				return err
			}
			if newest.After(cursor) {
				m.Local.SetState(ctx, p.cursor, newest)
				continue
			}
		}
		at := p.at
		last := at(rows[len(rows)-1])
		if full {
			var ties []T
			if err := read().Where(p.by+" = ?", last).Find(&ties).Error; err != nil {
				return err
			}
			for len(rows) > 0 && at(rows[len(rows)-1]).Equal(last) {
				rows = rows[:len(rows)-1]
			}
			rows = append(rows, ties...)
		}
		if !last.After(cursor) {
			return fmt.Errorf("%w: %s at %s", errStuck, p.cursor, last)
		}
		again, err := m.deliver(ctx, size, func(hub *gorm.DB) error { return p.send(hub, rows) })
		if err != nil {
			return err
		}
		if again {
			continue
		}
		m.Local.SetState(ctx, p.cursor, last)
		if !full {
			return nil
		}
	}
}

func keepNewer(db *gorm.DB, rows []models.ActivitySegment) error {
	if len(rows) == 0 {
		return nil
	}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"started_at", "ended_at", "kind", "category", "activity", "topic", "detail", "task_external_id",
			"app", "title", "summary", "detector", "session_id", "paused_session", "source", "updated_at",
		}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "excluded.updated_at > activity_segments.updated_at"}}},
	}).CreateInBatches(rows, mirrorBatch).Error
}
