package main

import (
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

const mainSettles = 2 * time.Second

func (a *App) mainInSightLocked() bool {
	if a.mode != modeMain || a.closed {
		return false
	}
	return time.Since(a.shownAt) < mainSettles || windowInSight()
}

func (a *App) showRunningFocus(byItself bool) {
	if a.lifecycle.get().CollectOnly {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if byItself && a.mainInSightLocked() {
		a.log.Info("помидор начался сам, открытое окно остаётся")
		return
	}
	a.enterOverlayLocked()
}

func (a *App) fillScreen() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fillScreenLocked()
}

func (a *App) fillScreenLocked() bool {
	if !a.settled.Load() || a.mode != modeMain || a.mainInSightLocked() || a.lifecycle.get().CollectOnly {
		return false
	}
	st := a.engine.Snapshot()
	switch {
	case st.SessionID != nil && st.Phase == engine.PhaseFocus && !st.Paused:
		a.enterOverlayLocked()
	case a.restWanted:
		a.showRestLocked()
	default:
		return false
	}
	return true
}

func (a *App) showRest(since time.Time) {
	if a.lifecycle.get().CollectOnly {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.restSince, a.restWanted = since, true
	switch {
	case a.mode == modeRest:
		runtime.EventsEmit(a.ctx, "activity:rest", since)
	case !a.mainInSightLocked():
		a.showRestLocked()
	}
}

func (a *App) showRestLocked() {
	a.restPrev = a.mode
	if a.mode == modeMain {
		a.keepMainPlacementLocked()
		a.restPlacement = a.mainPlacement
	}
	a.panelOpen = false
	a.hovered = false
	own := placeSpot{At: a.prefs.Plaque, Depth: restHeight}
	circle := placeSpot{At: a.prefs.Overlay, Depth: a.overlaySize()}
	region := a.showPlaqueRegion(a.plaqueW)
	a.window(func() {
		setNoActivate(true)
		showWithoutActivation()
		region()
		if !placeRestPill(restWidth, restHeight, own, circle) {
			runtime.WindowSetSize(a.ctx, restWidth, restHeight)
		}
	})
	a.log.Info("окно: отдых", zap.String("from", a.mode), zap.Time("since", a.restSince))
	a.mode = modeRest
	a.watchTopmostLocked()
	runtime.EventsEmit(a.ctx, "activity:rest", a.restSince)
	runtime.EventsEmit(a.ctx, "pomodoro:mode", modeRest)
}

func (a *App) hideRest() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.restWanted = false
	if a.mode != modeRest {
		return
	}
	st := a.engine.Snapshot()
	if a.restPrev == modeOverlay || (st.SessionID != nil && st.Phase == engine.PhaseFocus) {
		a.layoutOverlayLocked()
		return
	}
	if a.closed {
		a.hideMainLocked()
		return
	}
	p := a.mainPlacement
	if a.restPrev == modeMain {
		p = a.restPlacement
	}
	a.showMainLocked(p, !p.valid, true)
}

func (a *App) HidePlaque() (models.Settings, error) {
	return a.setPlaque(false)
}

func (a *App) setPlaque(on bool) (models.Settings, error) {
	if err := a.backend(); err != nil {
		return models.Settings{}, err
	}
	s := a.engine.Settings()
	s.Activity.Plaque = &on
	saved, err := a.engine.UpdateSettings(a.ctx, s)
	if err != nil {
		return models.Settings{}, err
	}
	a.log.Info("плашка отдыха", zap.Bool("on", on))
	if !on {
		a.hideRest()
	}
	return saved, nil
}
