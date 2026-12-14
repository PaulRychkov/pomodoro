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
)

const (
	overlayHiddenTop  = 0.2
	modeMain          = "main"
	modeOverlay       = "overlay"
	modeRest          = "rest"
	restWidth         = 164
	restHeight        = 24
	overlayHoverPoll  = 200 * time.Millisecond
	topmostPoll       = 500 * time.Millisecond
	overlayHoverDwell = 2
	overlayHoverEvent = "overlay:hover"
	firstShowWait     = 20 * time.Second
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
	quiet         bool
	closed        bool
	exiting       atomic.Bool
	gaveUp        atomic.Bool
	lifecycle     *lifecycleStore

	sampler       activity.Sampler
	agent         *activity.Agent
	memory        *activity.Memory
	catalog       activity.Catalog
	tracking      *trackerRun
	tracker       *activity.Tracker
	activity      *activity.Service
	days          *days.Calendar
	restPrev      string
	restPlacement windowPlacement
	restSince     time.Time
	restWanted    bool
	shownAt       time.Time
	settled       atomic.Bool
	panelOpen     bool
	cardW         int
	cardH         int
	placedSize    int
	hovered       bool
	hoverWatch    bool
	topWatch      bool
	dragging      bool
	plaqueW       int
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
	go a.runTray()
	go a.watchMainPlacement()
	go a.runWindowOps()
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
	a.layoutOverlayLocked()
}

func (a *App) domReady(context.Context) {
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
		moved := followCursorDrag(clientX, clientY, &anchor, a.staysIn(modeOverlay))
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

func (a *App) staysIn(mode string) func() bool {
	return func() bool {
		if !a.mu.TryLock() {
			return true
		}
		defer a.mu.Unlock()
		return a.mode == mode
	}
}

func (a *App) BeginPlaqueDrag(clientX, clientY float64) bool {
	a.mu.Lock()
	if a.mode != modeRest || a.dragging {
		a.mu.Unlock()
		return true
	}
	a.dragging = true
	a.mu.Unlock()
	moved := followCursorDrag(clientX, clientY, &pillAnchor, a.staysIn(modeRest))
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dragging = false
	if !moved {
		return false
	}
	if a.mode == modeRest {
		if at, ok := settleRestPill(); ok {
			a.rememberPlaqueLocked(at)
			a.log.Info("окно: плашка перенесена", zap.Int32("x", at.X), zap.Int32("y", at.Y))
		}
	}
	return true
}

func (a *App) FitPlaque(width int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.plaqueW = width
	if a.mode == modeRest {
		a.window(a.showPlaqueRegion(width))
	}
}

func (a *App) showPlaqueRegion(width int) func() {
	return func() { setPillRegion(pillRegion(width, restWidth, restHeight)) }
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
	a.closed = false
	a.shownAt = time.Now()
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
