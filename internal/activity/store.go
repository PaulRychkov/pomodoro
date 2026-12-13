package activity

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type SegmentStore interface {
	SaveSegment(ctx context.Context, s *models.ActivitySegment) error
	ListSegments(ctx context.Context, from, to time.Time) ([]models.ActivitySegment, error)
	ListSessionSegments(ctx context.Context, sessionID uuid.UUID) ([]models.ActivitySegment, error)
	PruneSegments(ctx context.Context, before time.Time) error
}

type GormStore struct {
	DB *gorm.DB
}

func (g GormStore) SaveSegment(ctx context.Context, s *models.ActivitySegment) error {
	if err := g.DB.WithContext(ctx).Save(s).Error; err != nil {
		return fmt.Errorf("save activity segment: %w", err)
	}
	return nil
}

func (g GormStore) LastWritten(ctx context.Context) (time.Time, error) {
	var last []models.ActivitySegment
	err := g.DB.WithContext(ctx).Where("source = ?", SourceLaptop).Order("ended_at DESC").Limit(1).Find(&last).Error
	if err != nil {
		return time.Time{}, fmt.Errorf("last activity segment: %w", err)
	}
	if len(last) == 0 {
		return time.Time{}, nil
	}
	return last[0].EndedAt, nil
}

func (g GormStore) ListSegments(ctx context.Context, from, to time.Time) ([]models.ActivitySegment, error) {
	var out []models.ActivitySegment
	err := g.DB.WithContext(ctx).
		Where("started_at < ? AND ended_at > ?", to.UTC(), from.UTC()).
		Order("started_at").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list activity segments: %w", err)
	}
	return out, nil
}

func (g GormStore) ListSessionSegments(ctx context.Context, sessionID uuid.UUID) ([]models.ActivitySegment, error) {
	var out []models.ActivitySegment
	err := g.DB.WithContext(ctx).
		Where("session_id = ?", sessionID).
		Order("started_at").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list activity segments of a session: %w", err)
	}
	return out, nil
}

func (g GormStore) PruneSegments(ctx context.Context, before time.Time) error {
	if err := g.DB.WithContext(ctx).Where("ended_at < ?", before.UTC()).Delete(&models.ActivitySegment{}).Error; err != nil {
		return fmt.Errorf("prune activity segments: %w", err)
	}
	return nil
}
