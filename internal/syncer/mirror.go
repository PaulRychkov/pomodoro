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
	mirrorHistory = 30 * 24 * time.Hour
)

var errStuck = errors.New("the exchange does not move forward")

type Mirror struct {
	Local *Service
	Hub   *Service
	Log   *zap.Logger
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
	hub := m.Hub.DB.WithContext(ctx)
	return pushPages(ctx, m.Local, segmentsPushed, "updated_at",
		func(q *gorm.DB) *gorm.DB { return q.Where("source = ?", ownSegments) },
		func(s models.ActivitySegment) time.Time { return s.UpdatedAt },
		func(rows []models.ActivitySegment) error { return keepNewer(hub, rows) })
}

func (m *Mirror) pushVisits(ctx context.Context) error {
	hub := m.Hub.DB.WithContext(ctx)
	return pushPages(ctx, m.Local, visitsPushed, "created_at",
		func(q *gorm.DB) *gorm.DB { return q },
		func(v models.BrowserVisit) time.Time { return v.CreatedAt },
		func(rows []models.BrowserVisit) error {
			return hub.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, mirrorBatch).Error
		})
}

func pushPages[T any](ctx context.Context, local *Service, cursorKey, by string,
	scope func(*gorm.DB) *gorm.DB, at func(T) time.Time, send func([]T) error) error {
	for {
		cursor := local.GetState(ctx, cursorKey)
		read := func() *gorm.DB { return scope(local.DB.WithContext(ctx)) }
		var rows []T
		if err := read().Where(by+" > ?", cursor).Order(by).Limit(mirrorBatch).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		last := at(rows[len(rows)-1])
		full := len(rows) == mirrorBatch
		if full {
			var ties []T
			if err := read().Where(by+" = ?", last).Find(&ties).Error; err != nil {
				return err
			}
			for len(rows) > 0 && at(rows[len(rows)-1]).Equal(last) {
				rows = rows[:len(rows)-1]
			}
			rows = append(rows, ties...)
		}
		if !last.After(cursor) {
			return fmt.Errorf("%w: %s at %s", errStuck, cursorKey, last)
		}
		if err := send(rows); err != nil {
			return err
		}
		local.SetState(ctx, cursorKey, last)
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
