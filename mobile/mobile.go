package mobile

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	_ "github.com/ncruces/go-sqlite3/embed"
	"github.com/ncruces/go-sqlite3/gormlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

//go:embed all:webdist
var webFS embed.FS

const Addr = "127.0.0.1:18082"

const (
	syncOnceWait = 4 * time.Minute
	listenRetry  = 2 * time.Second
	syncEvery    = 60 * time.Second
)

type core struct {
	db     *sql.DB
	srv    *http.Server
	cancel context.CancelFunc
	client *syncer.Client
	eng    *engine.Engine
}

var (
	mu      sync.Mutex
	running *core
)

func Start(dataDir, tasksURL, syncURL, syncToken string) string {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		return ""
	}
	c, err := open(dataDir, tasksURL, syncURL, syncToken)
	if err != nil {
		return err.Error()
	}
	running = c
	return ""
}

func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if running == nil {
		return
	}
	running.close()
	running = nil
}

func SyncSoon() {
	mu.Lock()
	defer mu.Unlock()
	if running != nil && running.client != nil {
		running.client.Soon()
	}
}

func SyncStatus() string {
	mu.Lock()
	defer mu.Unlock()
	if running == nil || running.client == nil {
		return "{}"
	}
	raw, err := json.Marshal(running.client.Status(context.Background()))
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func StopPomodoro() {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		_, _ = running.eng.Stop(context.Background(), "")
	}
}

func SyncOnce(dataDir, syncURL, syncToken string) string {
	if syncURL == "" {
		return ""
	}
	client, release, err := syncClient(dataDir, syncURL, syncToken)
	if err != nil {
		return err.Error()
	}
	defer release()
	ctx, done := context.WithTimeout(context.Background(), syncOnceWait)
	defer done()
	if err := client.Now(ctx); err != nil {
		return err.Error()
	}
	return ""
}

func syncClient(dataDir, syncURL, syncToken string) (*syncer.Client, func(), error) {
	mu.Lock()
	defer mu.Unlock()
	if running != nil && running.client != nil {
		return running.client, func() {}, nil
	}
	log, err := zap.NewProduction()
	if err != nil {
		return nil, nil, fmt.Errorf("logger: %w", err)
	}
	db, sqlDB, err := openDB(dataDir)
	if err != nil {
		return nil, nil, err
	}
	client := syncer.NewClient(&syncer.Service{DB: db, Log: log}, syncURL, syncToken, syncEvery, log)
	return client, func() { _ = sqlDB.Close() }, nil
}

func BaseURL() string {
	return fmt.Sprintf("http://%s/", Addr)
}

func openDB(dataDir string) (*gorm.DB, *sql.DB, error) {
	dsn := "file:" + strings.ReplaceAll(filepath.Join(dataDir, "pomodoro.db"), "\\", "/") +
		"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(gormlite.Open(dsn), &gorm.Config{
		Logger:  gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, nil, fmt.Errorf("open db: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("unwrap db: %w", err)
	}
	if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
		_ = sqlDB.Close()
		return nil, nil, fmt.Errorf("migrate: %w", err)
	}
	return db, sqlDB, nil
}

func open(dataDir, tasksURL, syncURL, syncToken string) (*core, error) {
	log, err := zap.NewProduction()
	if err != nil {
		return nil, fmt.Errorf("logger: %w", err)
	}
	if tasksURL == "" {
		tasksURL = "http://127.0.0.1:18081"
	}
	static, err := fs.Sub(webFS, "webdist")
	if err != nil {
		return nil, fmt.Errorf("webdist: %w", err)
	}
	db, sqlDB, err := openDB(dataDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	st := store.NewWithDB(db)
	eng := engine.New(st, engine.SystemClock())
	c := &core{db: sqlDB, cancel: cancel, eng: eng}
	eng.SetDevice(models.DevicePhone)
	if err := eng.InitAfterRestart(ctx); err != nil {
		c.close()
		return nil, fmt.Errorf("engine: %w", err)
	}
	go eng.Run(ctx)

	planSvc := &plan.Service{
		Store:     st,
		Tasks:     tasksclient.New(tasksURL, "tasks"),
		Settings:  eng.Settings,
		Completed: func() int { return eng.Snapshot().CompletedToday },
		Focus:     eng,
	}
	eng.SetDurationProvider(planSvc.SlotDurations)
	eng.SetBlocksProvider(planSvc.Blocks)
	refreshPlan := func(rebuild bool) {
		if _, err := planSvc.Day(context.Background(), rebuild); err != nil {
			log.Warn("обновление плана дня", zap.Error(err))
		}
	}

	syncSvc := &syncer.Service{DB: db, Log: log}
	if syncURL != "" {
		c.client = syncer.NewClient(syncSvc, syncURL, syncToken, syncEvery, log)
		c.client.AfterPull = func(ctx context.Context) {
			changed, err := eng.ReloadSettings(ctx)
			if err != nil {
				log.Warn("перечитывание настроек после синхронизации", zap.Error(err))
			}
			if err := eng.RefreshDay(ctx); err != nil {
				log.Warn("пересчёт дня после синхронизации", zap.Error(err))
			}
			if changed {
				refreshPlan(true)
				eng.PlanChanged()
			}
		}
	}

	eng.SetNotifier(func(st engine.State, reason string) {
		switch reason {
		case "completed":
			focusDone := st.NextPhase != engine.PhaseFocus
			go func() {
				if focusDone {
					if _, _, err := planSvc.HandleFocusCompleted(context.Background()); err != nil {
						log.Warn("автозакрытие вхождения", zap.Error(err))
					}
				}
				refreshPlan(false)
			}()
		case "started":
			go func() {
				if err := planSvc.LinkActive(context.Background()); err != nil {
					log.Warn("привязка помидора к слоту плана", zap.Error(err))
				}
				refreshPlan(false)
			}()
		case "day_rolled", "stopped", "recounted":
			go refreshPlan(false)
		}
		if c.client != nil && reason != "recounted" {
			c.client.Soon()
		}
	})
	go refreshPlan(false)
	if c.client != nil {
		go c.client.Run(ctx)
	}

	h := handler.New(eng, st, planSvc, log).WithStatic(static)
	h.WithSync(syncSvc, syncToken)
	c.srv = &http.Server{Addr: Addr, Handler: h.Router()}
	go serve(ctx, c.srv, log)
	return c, nil
}

func serve(ctx context.Context, srv *http.Server, log *zap.Logger) {
	for {
		ln, err := net.Listen("tcp", srv.Addr)
		if err == nil {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Error("mobile http server", zap.Error(err))
			}
		} else {
			log.Warn("mobile port is busy", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(listenRetry):
		}
	}
}

func (c *core) close() {
	c.cancel()
	if c.srv != nil {
		ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = c.srv.Shutdown(ctx)
	}
	_ = c.db.Close()
}
