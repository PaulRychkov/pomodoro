package store

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type forwardedOutbox struct {
	outboxRepo
}

func Forwarded(db *gorm.DB) OutboxRepo {
	return &forwardedOutbox{outboxRepo{db: db}}
}

func (r *forwardedOutbox) Unpublished(ctx context.Context, limit int) ([]models.OutboxEvent, error) {
	var out []models.OutboxEvent
	err := r.db.WithContext(ctx).
		Where("published_at IS NULL AND relay_seq IS NOT NULL").
		Order("relay_seq ASC").
		Limit(limit).
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list forwarded events: %w", err)
	}
	return out, nil
}
