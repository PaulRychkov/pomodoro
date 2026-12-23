package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/IBM/sarama"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/store"
)

const (
	Source = "pomodoro"

	flushEvery = 2 * time.Second
	retryMost  = time.Minute
	flushBatch = 100
)

type Publisher interface {
	Publish(topic, key string, value []byte) error
	Close() error
}

type Sink interface {
	Send(ctx context.Context, events []models.OutboxEvent) (int, error)
	Close()
}

type saramaPublisher struct {
	producer sarama.SyncProducer
}

func NewSaramaPublisher(brokers []string) (Publisher, error) {
	cfg := sarama.NewConfig()
	cfg.Producer.Return.Successes = true
	cfg.Producer.RequiredAcks = sarama.WaitForAll
	cfg.Producer.Retry.Max = 3
	producer, err := sarama.NewSyncProducer(brokers, cfg)
	if err != nil {
		return nil, fmt.Errorf("create kafka producer: %w", err)
	}
	return &saramaPublisher{producer: producer}, nil
}

func (p *saramaPublisher) Publish(topic, key string, value []byte) error {
	msg := &sarama.ProducerMessage{
		Topic: topic,
		Key:   sarama.StringEncoder(key),
		Value: sarama.ByteEncoder(value),
	}
	if _, _, err := p.producer.SendMessage(msg); err != nil {
		return fmt.Errorf("send kafka message: %w", err)
	}
	return nil
}

func (p *saramaPublisher) Close() error {
	return p.producer.Close()
}

type kafkaSink struct {
	topic     string
	connect   func() (Publisher, error)
	publisher Publisher
}

func Kafka(topic string, connect func() (Publisher, error)) Sink {
	return &kafkaSink{topic: topic, connect: connect}
}

func (k *kafkaSink) Send(_ context.Context, events []models.OutboxEvent) (int, error) {
	if k.publisher == nil {
		pub, err := k.connect()
		if err != nil {
			return 0, fmt.Errorf("connect publisher: %w", err)
		}
		k.publisher = pub
	}
	for i, e := range events {
		value, err := Envelope(Source, e)
		if err != nil {
			return i, err
		}
		if err := k.publisher.Publish(k.topic, e.AggregateID.String(), value); err != nil {
			k.Close()
			return i, err
		}
	}
	return len(events), nil
}

func (k *kafkaSink) Close() {
	if k.publisher != nil {
		_ = k.publisher.Close()
		k.publisher = nil
	}
}

type Relay struct {
	outbox   store.OutboxRepo
	sink     Sink
	interval time.Duration
	log      *zap.Logger
	now      func() time.Time
	turn     chan struct{}
}

func New(outbox store.OutboxRepo, sink Sink, log *zap.Logger) *Relay {
	return &Relay{outbox: outbox, sink: sink, interval: flushEvery, log: log, now: time.Now, turn: make(chan struct{}, 1)}
}

func (r *Relay) Run(ctx context.Context) {
	wait := r.interval
	timer := time.NewTimer(wait)
	defer timer.Stop()
	defer r.close()
	failing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if err := r.Flush(ctx); err != nil {
			if !failing {
				r.log.Warn("события пока не отправляются", zap.Error(err))
			}
			failing = true
			wait = min(wait*2, max(retryMost, r.interval))
		} else {
			if failing {
				r.log.Info("события снова отправляются")
			}
			failing, wait = false, r.interval
		}
		timer.Reset(wait)
	}
}

func (r *Relay) close() {
	r.turn <- struct{}{}
	defer func() { <-r.turn }()
	r.sink.Close()
}

func (r *Relay) Flush(ctx context.Context) error {
	select {
	case r.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-r.turn }()
	events, err := r.outbox.Unpublished(ctx, flushBatch)
	if err != nil {
		return err
	}
	ready := events[:0]
	for _, e := range events {
		if _, err := Envelope(Source, e); err != nil {
			if markErr := r.outbox.MarkFailed(ctx, e.ID, err.Error()); markErr != nil {
				return markErr
			}
			r.log.Warn("skip malformed outbox event",
				zap.String("event_id", e.ID.String()),
				zap.String("event_type", e.EventType),
				zap.Error(err))
			continue
		}
		ready = append(ready, e)
	}
	if len(ready) == 0 {
		return nil
	}
	sent, sendErr := r.sink.Send(ctx, ready)
	record := context.WithoutCancel(ctx)
	for _, e := range ready[:sent] {
		if err := r.outbox.MarkPublished(record, e.ID, r.now()); err != nil {
			return err
		}
	}
	if sendErr != nil && sent < len(ready) {
		if err := r.outbox.MarkFailed(record, ready[sent].ID, sendErr.Error()); err != nil {
			return err
		}
	}
	return sendErr
}

func Envelope(source string, e models.OutboxEvent) ([]byte, error) {
	envelope := map[string]any{
		"specversion":     "1.0",
		"id":              e.ID.String(),
		"source":          source,
		"type":            e.EventType,
		"subject":         e.AggregateID.String(),
		"time":            e.CreatedAt.UTC().Format(time.RFC3339),
		"datacontenttype": "application/json",
		"data":            e.Payload,
	}
	value, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("marshal cloudevent: %w", err)
	}
	return value, nil
}
