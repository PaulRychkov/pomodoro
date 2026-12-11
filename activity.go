package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory/chromium"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/store"
)

func (a *App) startActivity(ctx context.Context, st store.Store) {
	var segments activity.SegmentStore
	var visits activity.VisitSource
	if db := store.DBOf(st); db != nil {
		segments = activity.GormStore{DB: db}
		visitStore := browserhistory.GormStore{DB: db}
		visits = visitStore
		a.startBrowserHistory(ctx, visitStore)
	}
	agent := activity.NewAgent(activity.AgentConfig{
		URL:         a.cfg.Agent.URL,
		Key:         a.cfg.Agent.Key,
		Model:       a.cfg.Agent.Model,
		CallLimit:   a.cfg.Agent.CallLimit,
		Screenshots: a.cfg.Agent.Screenshots,
	})
	eng := a.engine
	a.tracker = activity.NewTracker(activity.DefaultOptions(), activity.Deps{
		Sampler:  a.sampler,
		Agent:    agent,
		Control:  activityControl{app: a},
		Catalog:  activityCatalog{app: a},
		Store:    segments,
		Settings: func() models.ActivityConfig { return eng.Settings().Activity },
		Log:      a.log.Named("activity"),
	})
	a.activity = &activity.Service{Store: segments, Visits: visits, Tracker: a.tracker}
	go a.tracker.Run(ctx)
}

func (a *App) startBrowserHistory(ctx context.Context, visits browserhistory.GormStore) {
	eng := a.engine
	collector := chromium.NewCollector(chromium.Options{
		Browsers: chromium.DefaultBrowsers(os.Getenv("LOCALAPPDATA")),
		DeviceID: collectingDeviceID(),
		Interval: a.cfg.BrowserHistory.Interval,
		Backfill: a.cfg.BrowserHistory.Backfill,
	}, visits, func() bool { return eng.Settings().Activity.BrowserHistory }, a.log.Named("browser"))
	go collector.Run(ctx)
}

func collectingDeviceID() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "unknown"
	}
	return strings.TrimSpace(name)
}

func (a *App) showRest(since time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.restSince = since
	if a.mode == modeRest {
		runtime.EventsEmit(a.ctx, "activity:rest", since)
		return
	}
	a.restPrev = a.mode
	if a.mode == modeMain {
		a.restPlacement = savePlacement()
		a.mainPlacement = a.restPlacement
		a.rememberMainLocked(a.mainPlacement)
	}
	a.panelOpen = false
	a.hovered = false
	a.window(func() {
		setNoActivate(true)
		showWithoutActivation()
		clearWindowRegion()
		if !placeRestPill(restWidth, restHeight, a.overlaySize(), a.prefs.Overlay) {
			runtime.WindowSetSize(a.ctx, restWidth, restHeight)
		}
	})
	a.log.Info("окно: отдых", zap.String("from", a.mode), zap.Time("since", since))
	a.mode = modeRest
	a.watchTopmostLocked()
	runtime.EventsEmit(a.ctx, "activity:rest", since)
	runtime.EventsEmit(a.ctx, "pomodoro:mode", modeRest)
}

func (a *App) hideRest() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode != modeRest {
		return
	}
	st := a.engine.Snapshot()
	if a.restPrev == modeOverlay || (st.SessionID != nil && st.Phase == engine.PhaseFocus) {
		a.layoutOverlayLocked()
		return
	}
	p := a.mainPlacement
	if a.restPrev == modeMain {
		p = a.restPlacement
	}
	a.showMainLocked(p, !p.valid, true)
}

func (a *App) GetRestSince() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode != modeRest || a.restSince.IsZero() {
		return ""
	}
	return a.restSince.Format(time.RFC3339)
}

func (a *App) GetActivityStatus() (activity.Status, error) {
	if err := a.backend(); err != nil {
		return activity.Status{}, err
	}
	return a.activity.Status(), nil
}

func (a *App) GetActivityReport(date string) (activity.Report, error) {
	if err := a.backend(); err != nil {
		return activity.Report{}, err
	}
	return a.activity.Report(a.ctx, date)
}

func (a *App) GetSessionActivity(id string) (activity.SessionActivity, error) {
	if err := a.backend(); err != nil {
		return activity.SessionActivity{}, err
	}
	sid, err := uuid.Parse(id)
	if err != nil {
		return activity.SessionActivity{}, fmt.Errorf("session id: %w", err)
	}
	return a.activity.Session(a.ctx, sid)
}

type activityControl struct {
	app *App
}

func (c activityControl) Snapshot() engine.State {
	return c.app.engine.Snapshot()
}

func (c activityControl) StartActivity(ctx context.Context, b engine.Binding) (*uuid.UUID, error) {
	a := c.app
	if ok, err := a.plan.ResumeInterrupted(ctx); ok {
		if err == nil {
			return a.engine.Snapshot().SessionID, nil
		}
		a.log.Warn("продолжение прерванного помидора", zap.Error(err))
	}
	if idx, ok := a.parkedSlot(ctx, b); ok {
		err := a.plan.StartSlot(ctx, idx)
		if err == nil {
			return a.engine.Snapshot().SessionID, nil
		}
		a.log.Warn("продолжение отложенного помидора", zap.Int("idx", idx), zap.Error(err))
	}
	if idx, ok := a.slotFor(ctx, b); ok {
		err := a.plan.StartSlot(ctx, idx)
		if err == nil {
			return a.engine.Snapshot().SessionID, nil
		}
		a.log.Warn("автостарт слота плана, запускаю помидор без слота", zap.Int("idx", idx), zap.Error(err))
	}
	return a.engine.SwitchFocus(ctx, nil, b.Task, b.Label, 0)
}

func (c activityControl) PauseAt(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := c.app.engine.PauseAt(ctx, id, at)
	return err
}

func (c activityControl) Resume(ctx context.Context, id uuid.UUID) error {
	_, err := c.app.engine.ResumeSession(ctx, id)
	return err
}

func (c activityControl) Retitle(ctx context.Context, id uuid.UUID, b engine.Binding) error {
	_, err := c.app.engine.Relabel(ctx, id, b)
	return err
}

func (c activityControl) TakeBreak(ctx context.Context, at time.Time) error {
	_, err := c.app.engine.TakeBreak(ctx, at)
	return err
}

func (c activityControl) StartBreak(ctx context.Context) error {
	_, err := c.app.engine.StartBreak(ctx)
	return err
}

func (c activityControl) ShowRest(since time.Time) {
	c.app.showRest(since)
}

func (c activityControl) HideRest() {
	c.app.hideRest()
}

func (c activityControl) Publish(st activity.Status) {
	runtime.EventsEmit(c.app.ctx, "activity:status", st)
}

func (a *App) parkedSlot(ctx context.Context, b engine.Binding) (int, bool) {
	slots, err := a.plan.Day(ctx, false)
	if err != nil {
		return 0, false
	}
	return firstParked(slots, b)
}

func firstParked(slots []plan.SlotView, b engine.Binding) (int, bool) {
	found, idx := false, 0
	for _, s := range slots {
		if s.SessionState != plan.SessionPaused || s.Overflow {
			continue
		}
		if b.Task != nil && s.Task != nil && s.Task.ExternalID == b.Task.ExternalID {
			return s.Idx, true
		}
		if !found {
			found, idx = true, s.Idx
		}
	}
	return idx, found
}

func (a *App) slotFor(ctx context.Context, b engine.Binding) (int, bool) {
	slots, err := a.plan.Day(ctx, false)
	if err != nil {
		return 0, false
	}
	completed := a.engine.Snapshot().CompletedToday
	for _, s := range slots {
		if s.Idx < completed || s.Done || s.Overflow {
			continue
		}
		if b.Task != nil && s.Task != nil && s.Task.ExternalID == b.Task.ExternalID {
			return s.Idx, true
		}
		if b.Label != nil && s.Task == nil && s.Label != nil && strings.EqualFold(*s.Label, *b.Label) {
			return s.Idx, true
		}
	}
	return 0, false
}

type activityCatalog struct {
	app *App
}

func (c activityCatalog) Tree(ctx context.Context) ([]activity.Tree, error) {
	nodes, err := c.app.plan.PickerTree(ctx)
	if err != nil {
		return nil, err
	}
	var convert func(in []plan.PickerNode) []activity.Tree
	convert = func(in []plan.PickerNode) []activity.Tree {
		out := make([]activity.Tree, 0, len(in))
		for _, n := range in {
			out = append(out, activity.Tree{
				Kind: n.Kind, ID: n.ID, Name: n.Name, Source: n.Source, BindTaskID: n.BindTaskID,
				Children: convert(n.Children),
			})
		}
		return out
	}
	return convert(nodes), nil
}

func (c activityCatalog) CreateActivity(ctx context.Context, name, parentID string) error {
	_, err := c.app.tasks.CreateTopic(ctx, name, parentID)
	return err
}

func (c activityCatalog) RemoteBinding(ctx context.Context) (engine.Binding, string) {
	a := c.app
	name := a.cfg.RemoteWork
	if slots, err := a.plan.Day(ctx, false); err == nil {
		for _, s := range slots {
			if s.Task != nil && strings.EqualFold(strings.TrimSpace(s.Task.TitleSnapshot), name) {
				task := *s.Task
				return engine.Binding{Task: &task}, name
			}
		}
	}
	if tree, err := c.Tree(ctx); err == nil {
		for _, n := range activity.Flatten(tree) {
			if strings.EqualFold(strings.TrimSpace(n.Name), name) {
				return n.Binding(), n.Name
			}
		}
	}
	label := name
	return engine.Binding{Label: &label}, name
}
