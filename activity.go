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
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory/chromium"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
)

func (a *App) startActivity(ctx context.Context, db *gorm.DB) {
	segments := activity.GormStore{DB: db}
	visits := browserhistory.GormStore{DB: db}
	a.startBrowserHistory(ctx, visits)
	eng := a.engine
	a.tracker = activity.NewTracker(activity.DefaultOptions(), activity.Deps{
		Sampler: a.sampler,
		Agent:   a.agent,
		Control: activityControl{app: a},
		Catalog: a.catalog,
		Store:   segments,
		Settings: func() models.ActivityConfig {
			return a.lifecycle.get().tracking(eng.Settings().Activity)
		},
		Active: func(now time.Time) bool { return eng.Settings().ActiveAt(now) },
		Log:    a.log.Named("activity"),
	})
	a.activity = &activity.Service{Store: segments, Visits: visits, Tracker: a.tracker, Days: a.days}
	eng.SetPresence(a.tracker.NobodyWorks)
	a.tracking = runTracker(ctx, a.tracker)
}

type trackerRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func runTracker(ctx context.Context, tracker *activity.Tracker) *trackerRun {
	ctx, cancel := context.WithCancel(ctx)
	run := &trackerRun{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(run.done)
		tracker.Run(ctx)
	}()
	return run
}

func (r *trackerRun) stop(timeout time.Duration) {
	if r == nil {
		return
	}
	r.cancel()
	select {
	case <-r.done:
	case <-time.After(timeout):
	}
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

func (c activityControl) byItself(do func() (engine.State, error)) error {
	c.app.tracked.Store(true)
	defer c.app.tracked.Store(false)
	_, err := do()
	return err
}

func (c activityControl) StartActivity(ctx context.Context, b engine.Binding, since time.Time) (*uuid.UUID, error) {
	a := c.app
	a.tracked.Store(true)
	defer a.tracked.Store(false)
	a.engine.CreditWork(since)
	defer a.engine.CreditWork(time.Time{})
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
	return c.byItself(func() (engine.State, error) { return c.app.engine.ResumeSession(ctx, id) })
}

func (c activityControl) Retitle(ctx context.Context, id uuid.UUID, b engine.Binding) error {
	_, err := c.app.engine.Relabel(ctx, id, b)
	return err
}

func (c activityControl) TakeBreak(ctx context.Context, at time.Time) error {
	return c.byItself(func() (engine.State, error) { return c.app.engine.TakeBreak(ctx, at) })
}

func (c activityControl) UndoBreak(ctx context.Context) error {
	return c.byItself(func() (engine.State, error) { return c.app.engine.UndoBreak(ctx) })
}

func (c activityControl) StartBreak(ctx context.Context) error {
	return c.byItself(func() (engine.State, error) { return c.app.engine.StartBreak(ctx) })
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
	tree, _ := a.catalog.Tree(ctx)
	return activity.BindingByName(tree, name)
}
