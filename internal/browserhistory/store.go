package browserhistory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const insertBatchSize = 200

type SourceKey struct {
	DeviceID string
	Browser  string
	Profile  string
}

type Cursor struct {
	VisitTime int64
	VisitID   int64
}

type GormStore struct {
	DB *gorm.DB
}

func (g GormStore) SaveVisits(ctx context.Context, visits []models.BrowserVisit) (int64, error) {
	if len(visits) == 0 {
		return 0, nil
	}
	res := g.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(visits, insertBatchSize)
	if res.Error != nil {
		return 0, fmt.Errorf("save browser visits: %w", res.Error)
	}
	return res.RowsAffected, nil
}

func (g GormStore) ListVisits(ctx context.Context, from, to time.Time) ([]models.BrowserVisit, error) {
	var out []models.BrowserVisit
	err := g.DB.WithContext(ctx).
		Where("visited_at >= ? AND visited_at < ?", from.UTC(), to.UTC()).
		Order("visited_at").
		Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("list browser visits: %w", err)
	}
	return out, nil
}

func (g GormStore) Cursor(ctx context.Context, key SourceKey) (Cursor, error) {
	var row models.BrowserHistoryCursor
	err := g.DB.WithContext(ctx).
		Where("device_id = ? AND browser = ? AND profile = ?", key.DeviceID, key.Browser, key.Profile).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Cursor{}, nil
	}
	if err != nil {
		return Cursor{}, fmt.Errorf("load browser history cursor: %w", err)
	}
	return Cursor{VisitTime: row.VisitTime, VisitID: row.VisitID}, nil
}

func (g GormStore) SaveCursor(ctx context.Context, key SourceKey, c Cursor) error {
	row := models.BrowserHistoryCursor{
		DeviceID: key.DeviceID, Browser: key.Browser, Profile: key.Profile, VisitTime: c.VisitTime, VisitID: c.VisitID,
	}
	err := g.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "device_id"}, {Name: "browser"}, {Name: "profile"}},
		DoUpdates: clause.AssignmentColumns([]string{"visit_time", "visit_id", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return fmt.Errorf("save browser history cursor: %w", err)
	}
	return nil
}
