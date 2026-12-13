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
	for {
		cursor := m.Local.GetState(ctx, segmentsPushed)
		var rows []models.ActivitySegment
		err := m.Local.DB.WithContext(ctx).
			Where("source = ? AND updated_at > ?", ownSegments, cursor).
			Order("updated_at").Limit(mirrorBatch).Find(&rows).Error
		if err != nil || len(rows) == 0 {
			return err
		}
		if err := keepNewer(m.Hub.DB.WithContext(ctx), rows); err != nil {
			return err
		}
		m.Local.SetState(ctx, segmentsPushed, rows[len(rows)-1].UpdatedAt)
		if len(rows) < mirrorBatch {
			return nil
		}
	}
}

func (m *Mirror) pushVisits(ctx context.Context) error {
	for {
		cursor := m.Local.GetState(ctx, visitsPushed)
		var rows []models.BrowserVisit
		err := m.Local.DB.WithContext(ctx).Where("created_at > ?", cursor).
			Order("created_at").Limit(mirrorBatch).Find(&rows).Error
		if err != nil || len(rows) == 0 {
			return err
		}
		last := rows[len(rows)-1].CreatedAt
		if len(rows) == mirrorBatch {
			var ties []models.BrowserVisit
			if err := m.Local.DB.WithContext(ctx).Where("created_at = ?", last).Find(&ties).Error; err != nil {
				return err
			}
			rows = append(rows, ties...)
		}
		err = m.Hub.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, mirrorBatch).Error
		if err != nil {
			return err
		}
		m.Local.SetState(ctx, visitsPushed, last)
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
