package activity

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	SourceLaptop       = models.SourceLaptop
	maxOfflineWindow   = 48 * time.Hour
	maxOfflineSegments = 200
)

var (
	ErrOfflineSource   = errors.New("source must be set and must not be laptop")
	ErrOfflineWindow   = errors.New("window must have from before to and span at most 48 hours")
	ErrOfflineSegment  = errors.New("every segment must lie inside the window, end after it starts and have kind useful, unplanned or rest")
	ErrOfflineTooMany  = errors.New("too many segments")
	offlineIDNamespace = uuid.MustParse("6f1f3c55-8a4e-4b7e-9c2a-0d7e5b1f2a90")
)

type OfflineSegment struct {
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Kind      string    `json:"kind"`
	Category  string    `json:"category"`
	Activity  string    `json:"activity"`
	Topic     string    `json:"topic"`
	Detail    string    `json:"detail"`
	App       string    `json:"app"`
	Title     string    `json:"title"`
	TaskID    string    `json:"task_external_id"`
}

type OfflineBatch struct {
	Source   string           `json:"source"`
	From     time.Time        `json:"from"`
	To       time.Time        `json:"to"`
	Segments []OfflineSegment `json:"segments"`
}

func IsLaptopSegment(s models.ActivitySegment) bool {
	return s.Source == "" || s.Source == SourceLaptop
}

func (b OfflineBatch) Validate() error {
	if strings.TrimSpace(b.Source) == "" || b.Source == SourceLaptop {
		return ErrOfflineSource
	}
	if !b.To.After(b.From) || b.To.Sub(b.From) > maxOfflineWindow {
		return ErrOfflineWindow
	}
	if len(b.Segments) > maxOfflineSegments {
		return ErrOfflineTooMany
	}
	for _, s := range b.Segments {
		switch s.Kind {
		case models.ActivityUseful, models.ActivityUnplanned, models.ActivityRest:
		default:
			return ErrOfflineSegment
		}
		if !s.EndedAt.After(s.StartedAt) || s.StartedAt.Before(b.From) || s.EndedAt.After(b.To) {
			return ErrOfflineSegment
		}
	}
	return nil
}

func (b OfflineBatch) segments() []models.ActivitySegment {
	out := make([]models.ActivitySegment, 0, len(b.Segments))
	for _, s := range b.Segments {
		key := fmt.Sprintf("%s|%s|%s|%s", b.Source, s.StartedAt.UTC().Format(time.RFC3339Nano), s.EndedAt.UTC().Format(time.RFC3339Nano), s.Activity)
		var task *string
		if s.TaskID != "" {
			id := s.TaskID
			task = &id
		}
		out = append(out, models.ActivitySegment{
			TaskExternalID: task,
			ID:             uuid.NewSHA1(offlineIDNamespace, []byte(key)),
			StartedAt:      s.StartedAt.UTC(),
			EndedAt:        s.EndedAt.UTC(),
			Kind:           s.Kind,
			Category:       s.Category,
			Activity:       s.Activity,
			Topic:          s.Topic,
			Detail:         s.Detail,
			App:            s.App,
			Title:          s.Title,
			Summary:        s.Detail,
			Detector:       b.Source,
			Source:         b.Source,
		})
	}
	return out
}

func (g GormStore) ReplaceOffline(ctx context.Context, b OfflineBatch) (int, error) {
	if err := b.Validate(); err != nil {
		return 0, err
	}
	segs := b.segments()
	kept := make([]uuid.UUID, 0, len(segs))
	for i := range segs {
		kept = append(kept, segs[i].ID)
	}
	err := g.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		replaced := tx.Model(&models.ActivitySegment{}).
			Where("source = ? AND started_at >= ? AND started_at < ?", b.Source, b.From.UTC(), b.To.UTC())
		if len(kept) > 0 {
			replaced = replaced.Where("id NOT IN ?", kept)
		}
		var gone []uuid.UUID
		if err := replaced.Pluck("id", &gone).Error; err != nil {
			return fmt.Errorf("find replaced offline segments: %w", err)
		}
		now := time.Now().UTC()
		for _, id := range gone {
			if err := tx.Delete(&models.ActivitySegment{}, "id = ?", id).Error; err != nil {
				return fmt.Errorf("drop offline segment: %w", err)
			}
			if err := tx.Create(&models.SyncTombstone{Table: "activity_segments", RowID: id.String(), DeletedAt: now}).Error; err != nil {
				return fmt.Errorf("record offline segment tombstone: %w", err)
			}
		}
		for i := range segs {
			if err := tx.Save(&segs[i]).Error; err != nil {
				return fmt.Errorf("save offline segment: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(segs), nil
}

func Overlay(segs []models.ActivitySegment) []models.ActivitySegment {
	var busy, offline, idle []models.ActivitySegment
	for _, s := range segs {
		switch {
		case !IsLaptopSegment(s):
			offline = append(offline, s)
		case s.Kind == models.ActivityIdle:
			idle = append(idle, s)
		default:
			busy = append(busy, s)
		}
	}
	if len(offline) == 0 {
		return segs
	}
	out := make([]models.ActivitySegment, 0, len(segs))
	out = append(out, busy...)
	var kept []models.ActivitySegment
	for _, s := range offline {
		kept = append(kept, subtract(s, busy)...)
	}
	for _, s := range idle {
		out = append(out, subtract(s, kept)...)
	}
	out = append(out, kept...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

func subtract(s models.ActivitySegment, cuts []models.ActivitySegment) []models.ActivitySegment {
	pieces := []models.ActivitySegment{s}
	for _, c := range cuts {
		next := pieces[:0:0]
		for _, p := range pieces {
			if !c.StartedAt.Before(p.EndedAt) || !c.EndedAt.After(p.StartedAt) {
				next = append(next, p)
				continue
			}
			if c.StartedAt.After(p.StartedAt) {
				left := p
				left.EndedAt = c.StartedAt
				next = append(next, left)
			}
			if c.EndedAt.Before(p.EndedAt) {
				right := p
				right.StartedAt = c.EndedAt
				next = append(next, right)
			}
		}
		pieces = next
	}
	for i := 1; i < len(pieces); i++ {
		pieces[i].PausedSession = false
	}
	return pieces
}
