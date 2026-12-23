package syncer

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	ownSegments   = models.SourceLaptop
	mirrorHistory = 30 * 24 * time.Hour
)

type ActivityHub interface {
	NewestSegment(ctx context.Context) (time.Time, error)
	NewestVisit(ctx context.Context) (time.Time, error)
	Segments(ctx context.Context, q SegmentQuery) (SegmentPage, error)
	KeepSegments(ctx context.Context, rows []models.ActivitySegment) error
	KeepVisits(ctx context.Context, rows []models.BrowserVisit) error
}

type Position struct {
	At time.Time `json:"at"`
	ID uuid.UUID `json:"id"`
}

type SegmentQuery struct {
	Since time.Time
	After *Position
	Limit int
}

type SegmentPage struct {
	ServerTime time.Time
	Segments   []models.ActivitySegment
	Next       *Position
}

type SegmentRow struct {
	models.ActivitySegment
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type VisitRow struct {
	models.BrowserVisit
	URLHash   string    `json:"url_hash"`
	CreatedAt time.Time `json:"created_at"`
}

func SegmentRows(in []models.ActivitySegment) []SegmentRow {
	out := make([]SegmentRow, len(in))
	for i, s := range in {
		out[i] = SegmentRow{ActivitySegment: s, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
	}
	return out
}

func SegmentsOf(in []SegmentRow) []models.ActivitySegment {
	out := make([]models.ActivitySegment, len(in))
	for i, r := range in {
		s := r.ActivitySegment
		s.CreatedAt, s.UpdatedAt = r.CreatedAt, r.UpdatedAt
		out[i] = s
	}
	return out
}

func VisitRows(in []models.BrowserVisit) []VisitRow {
	out := make([]VisitRow, len(in))
	for i, v := range in {
		out[i] = VisitRow{BrowserVisit: v, URLHash: v.URLHash, CreatedAt: v.CreatedAt}
	}
	return out
}

func VisitsOf(in []VisitRow) []models.BrowserVisit {
	out := make([]models.BrowserVisit, len(in))
	for i, r := range in {
		v := r.BrowserVisit
		v.URLHash, v.CreatedAt = r.URLHash, r.CreatedAt
		out[i] = v
	}
	return out
}

func (s *Service) NewestSegment(ctx context.Context) (time.Time, error) {
	var row []models.ActivitySegment
	err := s.DB.WithContext(ctx).Where("source = ?", ownSegments).Order("updated_at DESC").Limit(1).Find(&row).Error
	if err != nil || len(row) == 0 {
		return time.Time{}, err
	}
	return row[0].UpdatedAt, nil
}

func (s *Service) NewestVisit(ctx context.Context) (time.Time, error) {
	var row []models.BrowserVisit
	err := s.DB.WithContext(ctx).Order("created_at DESC").Limit(1).Find(&row).Error
	if err != nil || len(row) == 0 {
		return time.Time{}, err
	}
	return row[0].CreatedAt, nil
}

type arrivedSegment struct {
	models.ActivitySegment `gorm:"embedded"`
	ArrivedAt              time.Time `gorm:"column:arrived_at"`
}

func (s *Service) Segments(ctx context.Context, q SegmentQuery) (SegmentPage, error) {
	now, err := s.clock(ctx)
	if err != nil {
		return SegmentPage{}, err
	}
	by := s.order().rows
	read := s.DB.WithContext(ctx).Model(&models.ActivitySegment{}).
		Select("*, " + by + " AS arrived_at").Order(by + ", id")
	if q.Since.IsZero() {
		read = read.Where("ended_at > ?", now.Add(-mirrorHistory))
	} else {
		read = read.Where(by+" > ? AND source <> ?", q.Since.UTC(), ownSegments)
	}
	if q.After != nil {
		read = read.Where("("+by+", id) > (?, ?)", q.After.At.UTC(), q.After.ID.String())
	}
	if q.Limit > 0 {
		read = read.Limit(q.Limit + 1)
	}
	var rows []arrivedSegment
	if err := read.Find(&rows).Error; err != nil {
		return SegmentPage{}, fmt.Errorf("collect activity segments: %w", err)
	}
	page := SegmentPage{ServerTime: now}
	if q.Limit > 0 && len(rows) > q.Limit {
		rows = rows[:q.Limit]
		last := rows[len(rows)-1]
		page.Next = &Position{At: last.ArrivedAt.UTC(), ID: last.ID}
	}
	for i := range rows {
		page.Segments = append(page.Segments, rows[i].ActivitySegment)
	}
	return page, nil
}

func (s *Service) KeepSegments(ctx context.Context, rows []models.ActivitySegment) error {
	db := s.DB.WithContext(ctx)
	return s.keepEach(len(rows), func(from, to int) error { return keepNewer(db, rows[from:to]) },
		func(i int) any { return rows[i].ID })
}

func (s *Service) KeepVisits(ctx context.Context, rows []models.BrowserVisit) error {
	db := s.DB.WithContext(ctx)
	return s.keepEach(len(rows), func(from, to int) error {
		return db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows[from:to], mirrorBatch).Error
	}, func(i int) any { return rows[i].URLHash })
}

func (s *Service) keepEach(n int, keep func(from, to int) error, name func(int) any) error {
	if n == 0 {
		return nil
	}
	err := keep(0, n)
	if err == nil || !refused(err) {
		return err
	}
	for i := range n {
		err := keep(i, i+1)
		switch {
		case err == nil:
		case refused(err):
			s.Log.Warn("sync: строка активности не принята", zap.Any("key", name(i)), zap.Error(err))
		default:
			return err
		}
	}
	return nil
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
