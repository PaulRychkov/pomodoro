package mobile

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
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
	db     *gorm.DB
	srv    *http.Server
	cancel context.CancelFunc
	client *syncer.Client
	eng    *engine.Engine
}

var (
	mu      sync.Mutex
	running *core

	screenOff atomic.Bool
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

func SetScreen(on bool) {
	screenOff.Store(!on)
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
	db, err := openDB(dataDir, log)
	if err != nil {
		return nil, nil, err
	}
	client := syncer.NewClient(&syncer.Service{DB: db, Log: log}, syncer.NewHTTPHub(syncURL, syncToken), syncEvery, log)
	return client, func() { localdb.Close(db) }, nil
}

func BaseURL() string {
	return fmt.Sprintf("http://%s/", Addr)
}

func openDB(dataDir string, log *zap.Logger) (*gorm.DB, error) {
	path := filepath.Join(dataDir, "pomodoro.db")
	db, aside, err := localdb.OpenOrReplace(path)
	if aside != "" {
		log.Error("база повреждена, начата новая", zap.String("path", path), zap.String("aside", aside))
	}
	return db, err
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
	db, err := openDB(dataDir, log)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	st := store.NewWithDB(db)
	eng := engine.New(st, engine.SystemClock())
	c := &core{db: db, cancel: cancel, eng: eng}
	eng.SetDevice(models.DevicePhone)
	calendar := &days.Calendar{DB: db}
	eng.SetDays(calendar)
	eng.SetPresence(screenOff.Load)
	if err := eng.InitAfterRestart(ctx); err != nil {
		c.close()
		return nil, fmt.Errorf("engine: %w", err)
	}
	go eng.Run(ctx)

	tasks := tasksclient.New(tasksURL, "tasks")
	due := &plan.DueWatch{Fetch: tasks.RefreshPlanned}
	planSvc := &plan.Service{
		Store:     st,
		Tasks:     tasks,
		Settings:  eng.Settings,
		Completed: func() int { return eng.Snapshot().CompletedToday },
		Focus:     eng,
		Due:       due.Due,
		Days:      calendar,
	}
	planning := plan.NewRefresher(planSvc, log, eng.PlanChanged)
	due.Changed = func() { planning.Soon(false) }
	due.Late = func() { planning.Soon(true) }
	eng.SetDurationProvider(planSvc.SlotDurations)
	eng.SetBlocksProvider(planSvc.Blocks)
	eng.SetDayTotalProvider(planSvc.DayTotal)

	syncSvc := &syncer.Service{DB: db, Log: log}
	if syncURL != "" {
		c.client = syncer.NewClient(syncSvc, syncer.NewHTTPHub(syncURL, syncToken), syncEvery, log)
		c.client.AfterPull = func(ctx context.Context) {
			calendar.Forget()
			if _, err := eng.ReloadSettings(ctx); err != nil {
				log.Warn("перечитывание настроек после синхронизации", zap.Error(err))
			}
			if err := eng.RefreshDay(ctx); err != nil {
				log.Warn("пересчёт дня после синхронизации", zap.Error(err))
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
				planning.Soon(false)
			}()
		case "started":
			go func() {
				if err := planSvc.LinkActive(context.Background()); err != nil {
					log.Warn("привязка помидора к слоту плана", zap.Error(err))
				}
				planning.Soon(false)
			}()
		case "day_rolled", "stopped", "recounted", "withdrawn":
			planning.Soon(false)
		case "settings":
			planning.Soon(true)
		}
		if c.client != nil && reason != "recounted" && reason != "plan" {
			c.client.Soon()
		}
	})
	go planning.Run(ctx)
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
	localdb.Close(c.db)
}
