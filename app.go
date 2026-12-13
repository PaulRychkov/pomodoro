package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	_ "github.com/ncruces/go-sqlite3/embed"
	"github.com/ncruces/go-sqlite3/gormlite"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/config"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/migrate"
	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/relay"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

var errBackendStarting = errors.New("ядро ещё подключается к базе помидоров")

const (
	backendRetryFirst = 2 * time.Second
	backendRetryMax   = 15 * time.Second
	overlayHiddenTop  = 0.2
	modeMain          = "main"
	modeOverlay       = "overlay"
	modeRest          = "rest"
	restWidth         = 140
	restHeight        = 24
	overlayHoverPoll  = 200 * time.Millisecond
	topmostPoll       = 500 * time.Millisecond
	overlayHoverDwell = 2
	overlayHoverEvent = "overlay:hover"
	apiListenRetry    = 5 * time.Second
	firstShowWait     = 20 * time.Second
	trackerStopWait   = 5 * time.Second
)

type App struct {
	ctx           context.Context
	cfg           config.Config
	engine        *engine.Engine
	store         store.Store
	tasks         *tasksclient.Client
	plan          *plan.Service
	log           *zap.Logger
	ready         chan struct{}
	pageShown     chan struct{}
	pageOnce      sync.Once
	initMu        sync.Mutex
	initErr       error
	stopInit      context.CancelFunc
	shutdown      func()
	mu            sync.Mutex
	mode          string
	mainPlacement windowPlacement
	winq          chan func()
	health        health
	startedAt     time.Time
	restarts      int
	restarted     bool
	quiet         bool
	closed        bool
	exiting       atomic.Bool
	gaveUp        atomic.Bool
	lifecycle     *lifecycleStore

	sampler       activity.Sampler
	agent         *activity.Agent
	spool         *activity.Spool
	memory        *activity.Memory
	catalog       activity.Catalog
	standby       *trackerRun
	tracking      *trackerRun
	tracker       *activity.Tracker
	activity      *activity.Service
	restPrev      string
	restPlacement windowPlacement
	restSince     time.Time
	panelOpen     bool
	cardW         int
	cardH         int
	placedSize    int
	hovered       bool
	hoverWatch    bool
	topWatch      bool
	dragging      bool
	prefs         windowPrefs
	prefsPath     string
	userWindow    uintptr
}

type StatePush struct {
	State  engine.State `json:"state"`
	Reason string       `json:"reason"`
}

func NewApp(cfg config.Config, log *zap.Logger, launch launchArgs, life *lifecycleStore) *App {
	path := windowPrefsPath()
	prefs := loadWindowPrefs(path)
	var main windowPlacement
	if prefs.Main != nil {
		main = placementFromRect(*prefs.Main)
	}
	var user uintptr
	if launch.quiet() {
		user = foregroundWindow()
	}
	memory := activity.NewMemory(appDataFile("activity-memory.json"), log.Named("activity"))
	a := &App{
		prefs:         prefs,
		prefsPath:     path,
		mainPlacement: main,
		userWindow:    user,
		cfg:           cfg,
		log:           log,
		ready:         make(chan struct{}),
		pageShown:     make(chan struct{}),
		mode:          modeMain,
		sampler:       activity.NewSampler(uint32(os.Getpid())),
		winq:          make(chan func(), windowQueueSize),
		startedAt:     time.Now(),
		restarts:      launch.restarts,
		restarted:     launch.afterPID > 0,
		quiet:         launch.quiet(),
		closed:        launch.closed,
		lifecycle:     life,
		spool:         activity.NewSpool(appDataFile("activity-spool.json"), log.Named("activity")),
		memory:        memory,
		agent: activity.NewAgent(activity.AgentConfig{
			URL:         cfg.Agent.URL,
			Key:         cfg.Agent.Key,
			Model:       cfg.Agent.Model,
			CallLimit:   cfg.Agent.CallLimit,
			Screenshots: cfg.Agent.Screenshots,
		}),
	}
	a.catalog = activity.RememberingCatalog{Catalog: activityCatalog{app: a}, Memory: memory}
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	initCtx, cancel := context.WithCancel(context.Background())
	a.stopInit = cancel
	if !a.restarted && placeMainAtStart(a.mainPlacement) {
		a.log.Info("окно: главное на сохранённом месте")
	}
	go a.watchMainPlacement()
	go a.runWindowOps()
	go a.watchHealth(initCtx)
	go a.connectBackend(initCtx)
}

func (a *App) connectBackend(ctx context.Context) {
	delay := backendRetryFirst
	for attempt := 1; ; attempt++ {
		err := a.initBackend()
		if err == nil {
			a.attachNotifier()
			close(a.ready)
			a.log.Info("backend ready", zap.Int("attempt", attempt), zap.Bool("restarted", a.restarted))
			a.restoreOverlayAfterRestart()
			return
		}
		a.initMu.Lock()
		a.initErr = err
		a.initMu.Unlock()
		a.log.Warn("backend init failed, retrying", zap.Int("attempt", attempt), zap.Duration("in", delay), zap.Error(err))
		a.startStandby()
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

func (a *App) attachNotifier() {
	a.engine.SetNotifier(func(st engine.State, reason string) {
		a.log.Info("состояние помидора", zap.String("reason", reason), zap.String("phase", string(st.Phase)),
			zap.Bool("paused", st.Paused), zap.Int("completed", st.CompletedToday))
		runtime.EventsEmit(a.ctx, "pomodoro:state", StatePush{State: st, Reason: reason})
		switch reason {
		case "completed":
			focusDone := st.NextPhase != engine.PhaseFocus
			go func() {
				if focusDone {
					taskID, closed, err := a.plan.HandleFocusCompleted(context.Background())
					if err != nil {
						a.log.Warn("автозакрытие вхождения", zap.Error(err))
					} else if closed {
						a.log.Info("все помидоры задачи выполнены, вхождение закрыто", zap.String("task", taskID))
					}
				}
				a.refreshPlan(false)
			}()
		case "started":
			a.turnOnPomodoros("запущен помидор")
			if st.Phase == engine.PhaseFocus {
				go func() {
					if err := a.EnterOverlay(); err != nil {
						a.log.Warn("автоматический оверлей", zap.Error(err))
					}
				}()
			}
			go func() {
				if err := a.plan.LinkActive(context.Background()); err != nil {
					a.log.Warn("привязка помидора к слоту плана", zap.Error(err))
				}
				a.refreshPlan(false)
			}()
		case "day_rolled", "stopped", "recounted":
			go a.refreshPlan(false)
		case "settings":
			go func() {
				a.refreshPlan(true)
				a.engine.PlanChanged()
				a.applyOverlaySettings()
			}()
		}
	})
}

func (a *App) refreshPlan(rebuild bool) {
	if _, err := a.plan.Day(context.Background(), rebuild); err != nil {
		a.log.Warn("обновление плана дня", zap.Error(err))
	}
}

func openStore(dbCfg config.Database) (store.Store, error) {
	if dbCfg.IsSQLite() {
		db, err := gorm.Open(gormlite.Open(dbCfg.SQLiteDSN()), &gorm.Config{
			Logger:  gormlogger.Default.LogMode(gormlogger.Silent),
			NowFunc: func() time.Time { return time.Now().UTC() },
		})
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("unwrap sqlite: %w", err)
		}
		if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("sqlite migrations: %w", err)
		}
		return store.NewWithDB(db), nil
	}
	if err := migrate.Up(dbCfg.URL()); err != nil {
		return nil, err
	}
	return store.Open(dbCfg.DSN())
}

func closeStore(st store.Store) {
	if db := store.DBOf(st); db != nil {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
}

func (a *App) initBackend() error {
	st, err := openStore(a.cfg.Database)
	if err != nil {
		return err
	}
	backendCtx, cancel := context.WithCancel(context.Background())

	eng := engine.New(st, engine.SystemClock())
	initEngine := eng.Init
	if a.restarted {
		initEngine = eng.InitAfterRestart
	}
	if err := initEngine(backendCtx); err != nil {
		cancel()
		closeStore(st)
		return err
	}
	go eng.Run(backendCtx)

	if len(a.cfg.Kafka.Brokers) > 0 && a.cfg.Kafka.Brokers[0] != "" {
		rel := relay.New(st, a.cfg.Kafka.Topic, func() (relay.Publisher, error) {
			return relay.NewSaramaPublisher(a.cfg.Kafka.Brokers)
		}, a.log)
		go rel.Run(backendCtx)
	}

	a.engine = eng
	a.store = st
	a.tasks = tasksclient.New(a.cfg.TasksBaseURL, a.cfg.TasksSource)
	a.plan = &plan.Service{
		Store:     st,
		Tasks:     a.tasks,
		Settings:  eng.Settings,
		Completed: func() int { return eng.Snapshot().CompletedToday },
		Focus:     eng,
	}
	eng.SetDurationProvider(a.plan.SlotDurations)
	eng.SetBlocksProvider(a.plan.Blocks)
	go a.refreshPlan(false)

	a.startActivity(backendCtx, st)
	h := handler.New(eng, st, a.plan, a.log).WithActivity(a.activity)
	if db := store.DBOf(st); db != nil {
		syncSvc := &syncer.Service{DB: db, Log: a.log}
		h.WithSync(syncSvc, a.cfg.SyncToken)
		if a.cfg.SyncURL != "" {
			cl := syncer.NewClient(syncSvc, a.cfg.SyncURL, a.cfg.SyncToken, a.cfg.SyncInterval, a.log)
			cl.AfterPull = func(c context.Context) {
				changed, err := eng.ReloadSettings(c)
				if err != nil {
					a.log.Warn("перечитывание настроек после синхронизации", zap.Error(err))
					return
				}
				if changed {
					if _, err := a.plan.Day(c, true); err != nil {
						a.log.Warn("пересборка плана после синхронизации", zap.Error(err))
					}
					eng.PlanChanged()
				}
			}
			go cl.Run(backendCtx)
		}
	}
	srv := &http.Server{Addr: fmt.Sprintf(":%d", a.cfg.HTTPPort), Handler: h.Router()}
	go a.serveAPI(backendCtx, srv)
	a.shutdown = func() {
		cancel()
		shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			a.log.Warn("api shutdown", zap.Error(err))
		}
	}
	return nil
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

func (a *App) onShutdown(ctx context.Context) {
	if a.stopInit != nil {
		a.stopInit()
	}
	if a.backend() == nil && a.shutdown != nil {
		a.shutdown()
	}
	a.stopStandby()
	a.tracking.stop(trackerStopWait)
}

func (a *App) GetState() (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.Snapshot(), nil
}

func (a *App) StartFocus(b engine.Binding) (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.StartFocus(a.ctx, b)
}

func (a *App) StartBreak() (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.StartBreak(a.ctx)
}

func (a *App) StartNext(b engine.Binding) (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.StartNext(a.ctx, b)
}

func (a *App) StartSlot(idx int) (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	if err := a.plan.StartSlot(a.ctx, idx); err != nil {
		return a.engine.Snapshot(), err
	}
	return a.engine.Snapshot(), nil
}

func (a *App) SkipBreak() (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	if err := a.plan.SkipBreak(a.ctx); err != nil {
		return a.engine.Snapshot(), err
	}
	return a.engine.Snapshot(), nil
}

func (a *App) Pause() (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.Pause(a.ctx)
}

func (a *App) Resume() (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.Resume(a.ctx)
}

func (a *App) Stop(outcome string) (engine.State, error) {
	if err := a.backend(); err != nil {
		return engine.State{}, err
	}
	return a.engine.Stop(a.ctx, outcome)
}

func (a *App) Relabel(id string, b engine.Binding) (*models.Session, error) {
	if err := a.backend(); err != nil {
		return nil, err
	}
	sid, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("parse session id: %w", err)
	}
	return a.engine.Relabel(a.ctx, sid, b)
}

func (a *App) ListTodaySessions() ([]models.Session, error) {
	if err := a.backend(); err != nil {
		return nil, err
	}
	now := a.engine.Now().Local()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return a.store.Sessions().ListRange(a.ctx, from, from.Add(24*time.Hour))
}

func (a *App) SearchTasks(query string) ([]tasksclient.TaskOption, error) {
	if err := a.backend(); err != nil {
		return nil, err
	}
	return a.tasks.Search(a.ctx, query, 20)
}

func (a *App) GetSettings() (models.Settings, error) {
	if err := a.backend(); err != nil {
		return models.Settings{}, err
	}
	return a.engine.Settings(), nil
}

func (a *App) SaveSettings(s models.Settings) (models.Settings, error) {
	if err := a.backend(); err != nil {
		return models.Settings{}, err
	}
	saved, err := a.engine.UpdateSettings(a.ctx, s)
	if err != nil {
		return models.Settings{}, err
	}
	if _, err := a.plan.Day(a.ctx, true); err != nil {
		a.log.Warn("пересборка плана после смены настроек", zap.Error(err))
	}
	a.engine.PlanChanged()
	return saved, nil
}

func (a *App) applyOverlaySettings() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode == modeOverlay && a.overlaySize() != a.placedSize {
		a.relayoutOverlayLocked()
	}
}

func (a *App) ChooseSoundFile() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Выберите звук окончания",
		Filters: []runtime.FileFilter{
			{DisplayName: "Аудио (*.wav;*.mp3;*.ogg)", Pattern: "*.wav;*.mp3;*.ogg"},
		},
	})
	if err != nil {
		return "", fmt.Errorf("open sound dialog: %w", err)
	}
	return path, nil
}

func (a *App) EnterOverlay() error {
	if err := a.backend(); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch a.mode {
	case modeOverlay:
		return nil
	case modeRest:
		a.restPrev = modeOverlay
		return nil
	}
	a.keepMainPlacementLocked()
	a.layoutOverlayLocked()
	return nil
}

func (a *App) domReady(context.Context) {
	a.pageOnce.Do(func() { close(a.pageShown) })
}

func (a *App) restoreOverlayAfterRestart() {
	if !a.quiet {
		return
	}
	select {
	case <-a.pageShown:
	case <-time.After(firstShowWait):
		a.log.Warn("оверлей после перезапуска: страница не загрузилась", zap.Duration("waited", firstShowWait))
	}
	defer func() { go a.guardUserFocus() }()
	if st := a.engine.Snapshot(); st.SessionID != nil && st.Phase == engine.PhaseFocus {
		if err := a.EnterOverlay(); err != nil {
			a.log.Warn("оверлей после перезапуска", zap.Error(err))
		}
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode == modeMain && !a.closed {
		a.showMainLocked(a.mainPlacement, false, true)
	}
}

func (a *App) overlaySize() int {
	return a.engine.Settings().Overlay.Size
}

func (a *App) overlayLayoutLocked() overlayLayout {
	if a.panelOpen {
		return layoutOverlay(a.overlaySize(), a.cardW, a.cardH)
	}
	return layoutOverlay(a.overlaySize(), 0, 0)
}

func (a *App) layoutOverlayLocked() {
	a.panelOpen = false
	a.hovered = false
	l := a.overlayLayoutLocked()
	a.placedSize = a.overlaySize()
	a.window(func() {
		setNoActivate(false)
		showWithoutActivation()
		if !placeOverlay(l, overlayHiddenTop, a.prefs.Overlay) {
			runtime.WindowSetSize(a.ctx, l.FrameW, l.FrameH)
			runtime.WindowSetAlwaysOnTop(a.ctx, true)
		}
	})
	a.log.Info("окно: оверлей", zap.String("from", a.mode))
	a.mode = modeOverlay
	a.watchTopmostLocked()
	if !a.hoverWatch {
		a.hoverWatch = true
		go a.watchOverlayHover()
	}
	runtime.EventsEmit(a.ctx, "pomodoro:mode", modeOverlay)
}

func (a *App) relayoutOverlayLocked() {
	l := a.overlayLayoutLocked()
	a.placedSize = a.overlaySize()
	a.window(func() {
		if !resizeOverlayKeepingCircle(l) {
			runtime.WindowSetSize(a.ctx, l.FrameW, l.FrameH)
		}
	})
}

func (a *App) revealOverlayLocked() {
	l := a.overlayLayoutLocked()
	a.window(func() { setOverlayRegion(l) })
}

func (a *App) SetOverlayPanel(width, height int) error {
	if err := a.backend(); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode != modeOverlay {
		return nil
	}
	if width <= 0 || height <= 0 {
		if a.panelOpen {
			a.panelOpen = false
			a.revealOverlayLocked()
		}
		return nil
	}
	if !a.hovered {
		runtime.EventsEmit(a.ctx, overlayHoverEvent, false)
		return nil
	}
	a.panelOpen = true
	a.cardW, a.cardH = width, height
	a.revealOverlayLocked()
	return nil
}

func (a *App) BeginOverlayDrag(clientX, clientY float64) {
	a.mu.Lock()
	if a.mode != modeOverlay || a.dragging {
		a.mu.Unlock()
		return
	}
	a.dragging = true
	a.mu.Unlock()
	go func() {
		moved := followCursorDrag(clientX, clientY)
		a.mu.Lock()
		a.dragging = false
		if center, top, ok := overlayAnchorNow(); moved && ok {
			a.rememberOverlayLocked(center, top)
		}
		a.mu.Unlock()
		if moved {
			a.log.Info("окно: круг перенесён")
		}
	}()
}

func (a *App) watchTopmostLocked() {
	if a.topWatch {
		return
	}
	a.topWatch = true
	go a.watchTopmost()
}

func (a *App) watchTopmost() {
	ticker := time.NewTicker(topmostPoll)
	defer ticker.Stop()
	for range ticker.C {
		a.mu.Lock()
		if a.mode != modeOverlay && a.mode != modeRest {
			a.topWatch = false
			a.mu.Unlock()
			return
		}
		a.mu.Unlock()
		if coveredByTopmost() {
			raiseAboveTopmost()
		}
	}
}

func (a *App) watchOverlayHover() {
	ticker := time.NewTicker(overlayHoverPoll)
	defer ticker.Stop()
	inStreak, outStreak := 0, 0
	for range ticker.C {
		a.mu.Lock()
		if a.mode != modeOverlay {
			a.hoverWatch = false
			a.hovered = false
			a.mu.Unlock()
			return
		}
		l := a.overlayLayoutLocked()
		a.mu.Unlock()
		inside, known := cursorInOverlay(l)
		if !known {
			continue
		}
		if inside {
			inStreak, outStreak = inStreak+1, 0
		} else {
			inStreak, outStreak = 0, outStreak+1
		}
		a.mu.Lock()
		if a.mode != modeOverlay {
			a.mu.Unlock()
			continue
		}
		switch {
		case inside && !a.hovered && inStreak >= overlayHoverDwell:
			a.hovered = true
			runtime.EventsEmit(a.ctx, overlayHoverEvent, true)
		case !inside && a.hovered && outStreak >= overlayLeaveDwell:
			a.hovered = false
			if a.panelOpen {
				a.panelOpen = false
				a.revealOverlayLocked()
			}
			runtime.EventsEmit(a.ctx, overlayHoverEvent, false)
		}
		a.mu.Unlock()
	}
}

func (a *App) ExitOverlay() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode != modeOverlay {
		return nil
	}
	a.panelOpen = false
	p := a.mainPlacement
	p.minimised = false
	a.showMainLocked(p, !p.valid, false)
	return nil
}

func (a *App) showMainLocked(p windowPlacement, center, belowForeground bool) {
	a.panelOpen = false
	a.hovered = false
	a.window(func() {
		setNoActivate(false)
		clearWindowRegion()
		if !restoreMainWindow(p, center, belowForeground) {
			runtime.WindowSetAlwaysOnTop(a.ctx, false)
			runtime.WindowSetSize(a.ctx, mainDefaultW, mainDefaultH)
			runtime.WindowCenter(a.ctx)
		}
	})
	a.log.Info("окно: главное", zap.String("from", a.mode), zap.Bool("saved_geometry", p.valid))
	a.mode = modeMain
	runtime.EventsEmit(a.ctx, "pomodoro:mode", modeMain)
}

func (a *App) GetMode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mode
}

func (a *App) Minimise() {
	a.captureMain()
	a.window(func() { runtime.WindowMinimise(a.ctx) })
}

func (a *App) captureMain() {
	p, ok := visibleMainPlacement()
	a.mu.Lock()
	defer a.mu.Unlock()
	if ok && a.mode == modeMain {
		a.rememberMainLocked(p)
	}
}
