package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/config"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/migrate"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/relay"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
)

func main() {
	log, err := zap.NewProduction()
	if err != nil {
		panic(err)
	}
	defer func() { _ = log.Sync() }()

	cfg, err := config.Load()
	if err != nil {
		log.Fatal("config", zap.Error(err))
	}

	if err := migrate.Up(cfg.Database.URL()); err != nil {
		log.Fatal("migrations", zap.Error(err))
	}
	db, err := gorm.Open(postgres.Open(cfg.Database.DSN()), &gorm.Config{
		Logger:  gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		log.Fatal("open db", zap.Error(err))
	}

	token := cfg.SyncToken
	if token == "" {
		log.Warn("POMO_SYNC_TOKEN пуст — синхронизация открыта без авторизации")
	}

	svc := &syncer.Service{DB: db, Log: log, Hub: true}
	calendar := &days.Calendar{DB: db}
	reports := &activity.Service{Store: activity.GormStore{DB: db}, Visits: browserhistory.GormStore{DB: db}, Days: calendar}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/api/v1/sessions", handler.TokenAuth(token), handler.Sessions(calendar, store.NewWithDB(db).Sessions()))
	r.GET("/api/v1/activity/report", handler.TokenAuth(token), handler.ActivityReport(reports))
	r.GET("/api/v1/activity/status", handler.TokenAuth(token), handler.ActivityStatus(reports))
	r.PUT("/api/v1/activity/offline", handler.TokenAuth(token), handler.ActivityOffline(activity.GormStore{DB: db}))

	r.PUT("/api/v1/days", handler.TokenAuth(token), handler.DayStarts(func(ctx context.Context, starts []models.DayStart) (int, error) {
		defer calendar.Forget()
		return days.Save(ctx, db, starts)
	}))

	handler.Exchange(r, svc, token)
	relaying, stopRelaying := context.WithCancel(context.Background())
	defer stopRelaying()
	publish(relaying, store.Forwarded(db), cfg.Kafka.Topic, log)

	addr := ":" + strings.TrimPrefix(os.Getenv("POMO_SYNC_PORT"), ":")
	if addr == ":" {
		addr = ":8086"
	}
	srv := &http.Server{Addr: addr, Handler: r}
	go func() {
		log.Info("pomodoro sync-server запущен", zap.String("addr", addr))
		if serr := srv.ListenAndServe(); serr != nil && !errors.Is(serr, http.ErrServerClosed) {
			log.Fatal("listen", zap.Error(serr))
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	log.Info("остановлен")
}

func publish(ctx context.Context, outbox store.OutboxRepo, topic string, log *zap.Logger) {
	var brokers []string
	for _, b := range strings.Split(os.Getenv("POMO_KAFKA_BROKERS"), ",") {
		if b = strings.TrimSpace(b); b != "" {
			brokers = append(brokers, b)
		}
	}
	if len(brokers) == 0 {
		log.Warn("POMO_KAFKA_BROKERS пуст — присланные события копятся в базе и не публикуются")
		return
	}
	sink := relay.Kafka(topic, func() (relay.Publisher, error) { return relay.NewSaramaPublisher(brokers) })
	go relay.New(outbox, sink, log).Run(ctx)
}
