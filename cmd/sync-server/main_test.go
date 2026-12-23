package main

import (
	"context"
	"testing"
	"time"

	"github.com/IBM/sarama"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/pgtest"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
)

const topic = "pomodoro.events"

func acceptedEvents(t *testing.T) store.OutboxRepo {
	t.Helper()
	db, err := gorm.Open(postgres.Open(pgtest.Database(t)), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if raw, err := db.DB(); err == nil {
			_ = raw.Close()
		}
	})
	events := []models.OutboxEvent{
		{ID: uuid.New(), EventType: "pomodoro.started", AggregateType: "session", AggregateID: uuid.New(), Payload: models.JSONMap{}, CreatedAt: time.Now()},
		{ID: uuid.New(), EventType: "pomodoro.completed", AggregateType: "session", AggregateID: uuid.New(), Payload: models.JSONMap{}, CreatedAt: time.Now()},
	}
	svc := &syncer.Service{DB: db, Log: zap.NewNop(), Hub: true}
	for _, want := range []int{2, 0} {
		if got, err := svc.Accept(context.Background(), events); err != nil || got != want {
			t.Fatalf("accepted %d, want %d: %v", got, want, err)
		}
	}
	return store.Forwarded(db)
}

func waiting(t *testing.T, outbox store.OutboxRepo) int {
	t.Helper()
	left, err := outbox.Unpublished(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	return len(left)
}

func TestEventsOfDevicesReachKafka(t *testing.T) {
	outbox := acceptedEvents(t)
	broker := sarama.NewMockBroker(t, 1)
	t.Cleanup(broker.Close)
	broker.SetHandlerByMap(map[string]sarama.MockResponse{
		"ApiVersionsRequest": sarama.NewMockApiVersionsResponse(t),
		"MetadataRequest": sarama.NewMockMetadataResponse(t).
			SetBroker(broker.Addr(), broker.BrokerID()).
			SetLeader(topic, 0, broker.BrokerID()),
		"ProduceRequest": sarama.NewMockProduceResponse(t),
	})
	t.Setenv("POMO_KAFKA_BROKERS", " "+broker.Addr()+" , ")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	publish(ctx, outbox, topic, zap.NewNop())
	for end := time.Now().Add(20 * time.Second); waiting(t, outbox) > 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d events are not published", waiting(t, outbox))
		}
	}
}

func TestWithoutBrokersEventsAreKept(t *testing.T) {
	outbox := acceptedEvents(t)
	t.Setenv("POMO_KAFKA_BROKERS", "")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	publish(ctx, outbox, topic, zap.NewNop())
	time.Sleep(3 * time.Second)
	if got := waiting(t, outbox); got != 2 {
		t.Fatalf("%d events kept, want 2", got)
	}
}
