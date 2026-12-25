package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/config"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
	"github.com/PaulRychkov/pomodoro/internal/widget"
)

const (
	modeMain      = "main"
	modeOverlay   = "overlay"
	modeRest      = "rest"
	firstShowWait = 20 * time.Second
	frontSettles  = 200 * time.Millisecond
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
	page          *pageWatch
	started       chan struct{}
	initMu        sync.Mutex
	initErr       error
	stopInit      context.CancelFunc
	core          *core
	planning      *plan.Refresher
	tracked       atomic.Bool
	mu            sync.Mutex
	mode          string
	mainPlacement windowPlacement
	winq          chan func()
	health        health
	startedAt     time.Time
	restarts      int
	restarted     bool
	leftAt        time.Time
	quiet         bool
	closed        bool
	exiting       atomic.Bool
	gaveUp        atomic.Bool
	overlayBack   recoveryWatch
	mainBack      recoveryWatch
	lifecycle     *lifecycleStore

	sampler    activity.Sampler
	agent      *activity.Agent
	memory     *activity.Memory
	catalog    activity.Catalog
	tracking   *trackerRun
	tracker    *activity.Tracker
	activity   *activity.Service
	days       *days.Calendar
	restPrev   string
	restSince  time.Time
	restWanted bool
	shownAt    time.Time
	settled    atomic.Bool
	widget     *widget.Window
	feed       widgetFeed
	prefs      windowPrefs
	prefsPath  string
	userWindow uintptr
}

var screenNames = map[string]string{modeMain: "главное", modeOverlay: "оверлей", modeRest: "плашка отдыха"}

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
		page:          newPageWatch(time.Now()),
		started:       make(chan struct{}),
		mode:          modeMain,
		sampler:       activity.NewSampler(uint32(os.Getpid())),
		winq:          make(chan func(), windowQueueSize),
		startedAt:     time.Now(),
		restarts:      launch.restarts,
		restarted:     launch.afterPID > 0,
		leftAt:        takeLeft(),
		quiet:         launch.quiet(),
		closed:        launch.closed,
		lifecycle:     life,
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
	a.feed.wake = make(chan struct{}, 1)
	a.widget = a.newWidget()
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	close(a.started)
	initCtx, cancel := context.WithCancel(context.Background())
	a.stopInit = cancel
	if !a.restarted && placeMainAtStart(a.mainPlacement) {
		a.log.Info("окно: главное на сохранённом месте")
	}
	go a.runTray()
	go a.watchMainPlacement()
	go a.runWindowOps()
	a.widget.Run()
	go a.runWidget(initCtx)
	go a.watchHealth(initCtx)
	go a.connectBackend(initCtx)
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
	today := a.engine.Today()
	return a.store.Sessions().ListRange(a.ctx, today.From, today.To)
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
	return a.engine.UpdateSettings(a.ctx, s)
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
	if a.engine.Snapshot().Phase == engine.PhaseIdle {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.enterOverlayLocked()
	return nil
}

func (a *App) enterOverlayLocked() {
	switch a.mode {
	case modeOverlay:
		return
	case modeRest:
		a.restPrev = modeOverlay
		return
	}
	a.keepMainPlacementLocked()
	a.showCircleLocked()
}

func (a *App) showCircleLocked() {
	if !a.closed {
		a.window(tuckMain)
	}
	a.switchLocked(modeOverlay)
}

func (a *App) switchLocked(mode string) {
	if a.mode != mode {
		a.log.Info("окно: "+screenNames[mode], zap.String("from", a.mode), zap.Bool("closed", a.closed))
	}
	a.mode = mode
	a.feed.poke()
}

func (a *App) domReady(context.Context) {
	a.page.documentLoaded(time.Now())
	a.pageOnce.Do(func() { close(a.pageShown) })
}

func (a *App) restoreOverlayAfterRestart() {
	defer a.settled.Store(true)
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

func (a *App) showMainLocked(p windowPlacement, center, belowForeground bool) {
	a.window(func() {
		if !restoreMainWindow(p, center, belowForeground) {
			runtime.WindowCenter(a.ctx)
			runtime.WindowShow(a.ctx)
		}
	})
	a.closed = false
	a.shownAt = time.Now()
	a.switchLocked(modeMain)
}

func (a *App) mainCameForward() {
	giveKeysToPage()
	time.Sleep(frontSettles)
	giveKeysToPage()
	a.mu.Lock()
	defer a.mu.Unlock()
	if (a.mode == modeMain && !a.closed) || !mainInFront() {
		return
	}
	a.closed = false
	a.shownAt = time.Now()
	a.switchLocked(modeMain)
}

func (a *App) Minimise() {
	a.captureMain()
	a.window(func() { runtime.WindowMinimise(a.ctx) })
}

func (a *App) AskClose() {
	a.OpenWindow()
	runtime.EventsEmit(a.ctx, askCloseEvent)
}

func (a *App) captureMain() {
	p, ok := visibleMainPlacement()
	a.mu.Lock()
	defer a.mu.Unlock()
	if ok && a.mode == modeMain {
		a.rememberMainLocked(p)
	}
}
