package syncer

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const eventBatch = 100

type EventRow struct {
	ID            uuid.UUID      `json:"id"`
	Type          string         `json:"type"`
	AggregateType string         `json:"aggregate_type"`
	AggregateID   uuid.UUID      `json:"aggregate_id"`
	Payload       models.JSONMap `json:"payload"`
	CreatedAt     time.Time      `json:"created_at"`
}

func EventRows(in []models.OutboxEvent) []EventRow {
	out := make([]EventRow, len(in))
	for i, e := range in {
		out[i] = EventRow{ID: e.ID, Type: e.EventType, AggregateType: e.AggregateType, AggregateID: e.AggregateID, Payload: e.Payload, CreatedAt: e.CreatedAt}
	}
	return out
}

func EventsOf(in []EventRow) []models.OutboxEvent {
	out := make([]models.OutboxEvent, len(in))
	for i, r := range in {
		out[i] = models.OutboxEvent{ID: r.ID, EventType: r.Type, AggregateType: r.AggregateType, AggregateID: r.AggregateID, Payload: r.Payload, CreatedAt: r.CreatedAt}
	}
	return out
}

const acceptEvent = `INSERT INTO events_outbox (id, event_type, aggregate_type, aggregate_id, payload, created_at, relay_seq)
VALUES (?, ?, ?, ?, ?, ?, nextval('events_relay_seq'))
ON CONFLICT (id) DO UPDATE SET relay_seq = nextval('events_relay_seq')
WHERE events_outbox.relay_seq IS NULL AND events_outbox.published_at IS NULL`

func (s *Service) Accept(ctx context.Context, events []models.OutboxEvent) (int, error) {
	accepted := 0
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, e := range events {
			res := tx.Exec(acceptEvent, e.ID, e.EventType, e.AggregateType, e.AggregateID, e.Payload, e.CreatedAt.UTC())
			if res.Error != nil {
				return fmt.Errorf("accept event %s: %w", e.ID, res.Error)
			}
			accepted += int(res.RowsAffected)
		}
		return nil
	})
	return accepted, err
}

type Forwarder struct {
	Hub *HTTPHub
	Log *zap.Logger

	pages pager
}

func (f *Forwarder) Send(ctx context.Context, events []models.OutboxEvent) (int, error) {
	f.pages.largest = eventBatch
	sent := 0
	for sent < len(events) {
		chunk := events[sent:min(sent+f.pages.limit(), len(events))]
		again, err := f.pages.deliver(ctx, f.Log, func(one context.Context) error { return f.Hub.Forward(one, chunk) })
		if err != nil {
			return sent, err
		}
		if !again {
			sent += len(chunk)
		}
	}
	return sent, nil
}

func (f *Forwarder) Close() {}
