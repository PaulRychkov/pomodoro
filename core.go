package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/link"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/relay"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

var errBackendStarting = errors.New("ядро ещё открывает базу помидоров")

const (
	backendRetryFirst = 2 * time.Second
	backendRetryMax   = 15 * time.Second
	apiListenRetry    = 5 * time.Second
	apiShutdownWait   = 5 * time.Second
	trackerStopWait   = 5 * time.Second
	lastSyncWait      = 4 * time.Second
	localDatabase     = "pomodoro.db"
	tasksMemory       = "tasks-cache.json"
	segmentsJournal   = "activity-spool.json"
	crashGap          = 3 * time.Minute
)

type core struct {
	db     *gorm.DB
	cancel context.CancelFunc
	api    *http.Server
	sync   *syncer.Client
	events *relay.Relay
	close  []func()
}

func (a *App) connectBackend(ctx context.Context) {
	delay := backendRetryFirst
	for attempt := 1; ; attempt++ {
		err := a.initBackend()
		if err == nil {
			a.log.Info("backend ready", zap.Int("attempt", attempt), zap.Bool("restarted", a.restarted))
			a.restoreOverlayAfterRestart()
			return
		}
		a.initMu.Lock()
		a.initErr = err
		a.initMu.Unlock()
		a.log.Warn("backend init failed, retrying", zap.Int("attempt", attempt), zap.Duration("in", delay), zap.Error(err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, backendRetryMax)
	}
}

func (a *App) backend() error {
	select {
	case <-a.ready:
		return nil
	default:
	}
	a.initMu.Lock()
	defer a.initMu.Unlock()
	if a.initErr != nil {
		return fmt.Errorf("%w: %v", errBackendStarting, a.initErr)
	}
	return errBackendStarting
}

func (a *App) initBackend() error {
	path := a.cfg.LocalPath(appDataFile(localDatabase))
	db, aside, err := localdb.OpenOrReplace(path)
	if aside != "" {
		a.log.Error("локальная база повреждена, начата новая", zap.String("path", path), zap.String("aside", aside))
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &core{db: db, cancel: cancel}
	st := store.NewWithDB(db)
	segments := activity.GormStore{DB: db}
	a.importJournal(ctx, segments)

	eng := engine.New(st, engine.SystemClock())
	a.days = &days.Calendar{DB: db}
	eng.SetDays(a.days)
	if err := a.startEngine(ctx, eng, segments); err != nil {
		cancel()
		localdb.Close(db)
		return err
	}

	a.engine = eng
	a.store = st
	a.tasks = tasksclient.New(a.cfg.TasksBaseURL, a.cfg.TasksSource).Remember(appDataFile(tasksMemory))
	due := &plan.DueWatch{Fetch: a.tasks.RefreshPlanned}
	a.plan = &plan.Service{
		Store:     st,
		Tasks:     a.tasks,
		Settings:  eng.Settings,
		Completed: func() int { return eng.Snapshot().CompletedToday },
		Focus:     eng,
		Due:       due.Due,
		Days:      a.days,
	}
	a.planning = plan.NewRefresher(a.plan, a.log, eng.PlanChanged)
	due.Changed = func() { a.planning.Soon(false) }
	due.Late = func() { a.planning.Soon(true) }
	eng.SetDurationProvider(a.plan.SlotDurations)
	eng.SetBlocksProvider(a.plan.Blocks)
	eng.SetDayTotalProvider(a.plan.DayTotal)
	eng.SetAwayPolicy(func(s models.Settings) bool {
		cfg := a.lifecycle.get().tracking(s.Activity)
		return cfg.Track && cfg.ManagesPomodoros()
	})

	local := &syncer.Service{DB: db, Log: a.log}
	c.connectHub(a, local)
	a.core = c
	a.attachNotifier()

	a.startActivity(ctx, db)
	c.startRelay(ctx, a, st)
	router := handler.New(eng, st, a.plan, a.log).WithActivity(a.activity).WithScreen(a.screenNow).WithSync(local, a.cfg.SyncToken).Router()
	c.api = &http.Server{Addr: fmt.Sprintf(":%d", a.cfg.HTTPPort), Handler: router}
	c.startLink(ctx, a, router)
	go eng.Run(ctx)
	go a.planning.Run(ctx)
	if c.sync != nil {
		go c.sync.Run(ctx)
	}
	go a.serveAPI(ctx, c.api)
	close(a.ready)
	return nil
}

func (a *App) importJournal(ctx context.Context, segments activity.GormStore) {
	n, err := activity.ImportJournal(ctx, appDataFile(segmentsJournal), segments)
	if err != nil {
		a.log.Warn("перенос отрезков активности из файла", zap.Error(err))
	}
	if n > 0 {
		a.log.Info("отрезки активности перенесены из файла", zap.Int("segments", n))
	}
}

func (a *App) startEngine(ctx context.Context, eng *engine.Engine, segments activity.GormStore) error {
	lastSeen, err := segments.LastWritten(ctx)
	if err != nil {
		a.log.Warn("время последней записи активности", zap.Error(err))
	}
	if a.leftAt.After(lastSeen) {
		lastSeen = a.leftAt
	}
	if a.restarted || !lastSeen.IsZero() && time.Since(lastSeen) < crashGap {
		return eng.InitAfterRestart(ctx)
	}
	return eng.InitAfterAbsence(ctx, lastSeen)
}

func (c *core) connectHub(a *App, local *syncer.Service) {
	var hub syncer.Hub
	var activityHub syncer.ActivityHub
	switch {
	case a.cfg.SyncURL != "":
		remote := syncer.NewHTTPHub(a.cfg.SyncURL, a.cfg.SyncToken).Owning()
		hub, activityHub = remote, remote
	case !a.cfg.Database.IsSQLite():
		name := net.JoinHostPort(a.cfg.Database.Host, fmt.Sprint(a.cfg.Database.Port))
		shared, err := syncer.OpenDatabaseHub(a.cfg.Database.DSN(), name, a.log)
		if err != nil {
			a.log.Error("общая база недоступна для обмена", zap.Error(err))
			return
		}
		c.close = append(c.close, shared.Close)
		hub, activityHub = shared, shared.Service
	default:
		return
	}
	mirror := &syncer.Mirror{Local: local, Hub: activityHub, Log: a.log}
	c.sync = syncer.NewClient(local, hub, a.cfg.SyncInterval, a.log)
	c.sync.Also = mirror.Once
	c.sync.AfterPull = func(ctx context.Context) {
		a.days.Forget()
		if _, err := a.engine.ReloadSettings(ctx); err != nil {
			a.log.Warn("перечитывание настроек после синхронизации", zap.Error(err))
		}
		if err := a.engine.RefreshDay(ctx); err != nil {
			a.log.Warn("пересчёт дня после синхронизации", zap.Error(err))
		}
	}
}

func (c *core) startLink(ctx context.Context, a *App, api http.Handler) {
	if a.cfg.SyncURL == "" || a.cfg.SyncToken == "" {
		return
	}
	go link.NewLaptop(a.cfg.SyncURL, a.cfg.SyncToken, api, a.log).Run(ctx)
}

func (c *core) startRelay(ctx context.Context, a *App, st store.Store) {
	if a.cfg.SyncURL != "" {
		sink := &syncer.Forwarder{Hub: syncer.NewHTTPHub(a.cfg.SyncURL, a.cfg.SyncToken), Log: a.log}
		c.events = relay.New(st.Outbox(), sink, a.log)
		go c.events.Run(ctx)
		return
	}
	if len(a.cfg.Kafka.Brokers) == 0 || a.cfg.Kafka.Brokers[0] == "" {
		return
	}
	sink := relay.Kafka(a.cfg.Kafka.Topic, func() (relay.Publisher, error) {
		return relay.NewSaramaPublisher(a.cfg.Kafka.Brokers)
	})
	go relay.New(st.Outbox(), sink, a.log).Run(ctx)
}

func (a *App) attachNotifier() {
	a.engine.SetNotifier(func(st engine.State, reason string) {
		a.log.Info("состояние помидора", zap.String("reason", reason), zap.String("phase", string(st.Phase)),
			zap.Bool("paused", st.Paused), zap.Int("completed", st.CompletedToday))
		runtime.EventsEmit(a.ctx, "pomodoro:state", StatePush{State: st, Reason: reason})
		a.feed.poke()
		switch reason {
		case "completed":
			if st.NextPhase != engine.PhaseFocus {
				go a.closeFinishedTask()
			} else {
				a.planning.Soon(false)
			}
		case "started":
			if !st.ByItself && !a.tracked.Load() {
				a.turnOnPomodoros("запущен помидор")
			}
			if st.Phase == engine.PhaseFocus {
				go a.showRunningFocus(st.ByItself || a.tracked.Load())
			}
			go a.linkRunningFocus()
		case "day_rolled", "stopped", "recounted", "withdrawn":
			a.planning.Soon(false)
		case "settings":
			a.planning.Soon(true)
		}
		if a.core.sync != nil && reason != "recounted" && reason != "plan" {
			a.core.sync.Soon()
		}
	})
}

func (a *App) closeFinishedTask() {
	taskID, closed, err := a.plan.HandleFocusCompleted(context.Background())
	switch {
	case err != nil:
		a.log.Warn("автозакрытие вхождения", zap.Error(err))
	case closed:
		a.log.Info("все помидоры задачи выполнены, вхождение закрыто", zap.String("task", taskID))
	}
	a.planning.Soon(false)
}

func (a *App) linkRunningFocus() {
	if err := a.plan.LinkActive(context.Background()); err != nil {
		a.log.Warn("привязка помидора к слоту плана", zap.Error(err))
	}
	a.planning.Soon(false)
}

func (a *App) serveAPI(ctx context.Context, srv *http.Server) {
	for {
		ln, err := net.Listen("tcp", srv.Addr)
		if err == nil {
			a.log.Info("api listening", zap.Int("port", a.cfg.HTTPPort))
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				a.log.Error("api server failed", zap.Error(err))
			}
			return
		}
		a.log.Warn("api port is busy, retrying", zap.Int("port", a.cfg.HTTPPort), zap.Error(err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(apiListenRetry):
		}
	}
}

func (a *App) onShutdown(context.Context) {
	a.stopTray()
	a.widget.Close()
	if a.stopInit != nil {
		a.stopInit()
	}
	if a.backend() != nil {
		return
	}
	a.tracking.stop(trackerStopWait)
	c := a.core
	c.cancel()
	c.sendWhatIsLeft(a.log)
	ctx, done := context.WithTimeout(context.Background(), apiShutdownWait)
	defer done()
	if err := c.api.Shutdown(ctx); err != nil {
		a.log.Warn("api shutdown", zap.Error(err))
	}
	for _, stop := range c.close {
		stop()
	}
	localdb.Close(c.db)
}

func (c *core) sendWhatIsLeft(log *zap.Logger) {
	ctx, done := context.WithTimeout(context.Background(), lastSyncWait)
	defer done()
	var last sync.WaitGroup
	if c.sync != nil {
		last.Go(func() {
			if err := c.sync.Now(ctx); err != nil {
				log.Info("последний обмен перед выходом не прошёл, остаток уйдёт при следующем запуске", zap.Error(err))
			}
		})
	}
	if c.events != nil {
		last.Go(func() {
			if err := c.events.Flush(ctx); err != nil {
				log.Info("события перед выходом не ушли, уйдут при следующем запуске", zap.Error(err))
			}
		})
	}
	last.Wait()
}

func (a *App) GetSyncStatus() *syncer.Status {
	if a.backend() != nil || a.core.sync == nil {
		return nil
	}
	st := a.core.sync.Status(a.ctx)
	return &st
}
