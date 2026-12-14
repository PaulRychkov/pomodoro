package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/zap"
)

const (
	placementPoll = 2 * time.Second
	focusGuardFor = 5 * time.Second
)

type screenPoint struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

type screenRect struct {
	Left   int32 `json:"left"`
	Top    int32 `json:"top"`
	Right  int32 `json:"right"`
	Bottom int32 `json:"bottom"`
}

type windowPrefs struct {
	Overlay *screenPoint `json:"overlay,omitempty"`
	Plaque  *screenPoint `json:"plaque,omitempty"`
	Main    *screenRect  `json:"main,omitempty"`
}

func windowPrefsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "pomodoro", "window.json")
}

func loadWindowPrefs(path string) windowPrefs {
	var p windowPrefs
	if path == "" {
		return p
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	if json.Unmarshal(raw, &p) != nil {
		return windowPrefs{}
	}
	return p
}

func saveWindowPrefs(path string, p windowPrefs) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (a *App) rememberOverlayLocked(center, top int32) {
	if o := a.prefs.Overlay; o != nil && o.X == center && o.Y == top {
		return
	}
	a.prefs.Overlay = &screenPoint{X: center, Y: top}
	a.storePrefsLocked()
}

func (a *App) rememberPlaqueLocked(at screenPoint) {
	if p := a.prefs.Plaque; p != nil && *p == at {
		return
	}
	a.prefs.Plaque = &at
	a.storePrefsLocked()
}

func (a *App) rememberMainLocked(p windowPlacement) {
	r, ok := placementRect(p)
	if !ok {
		return
	}
	if m := a.prefs.Main; m != nil && *m == r {
		return
	}
	a.prefs.Main = &r
	a.storePrefsLocked()
}

func (a *App) storePrefsLocked() {
	if err := saveWindowPrefs(a.prefsPath, a.prefs); err != nil {
		a.log.Warn("положение окон не сохранено", zap.Error(err))
	}
}

func (a *App) watchMainPlacement() {
	ticker := time.NewTicker(placementPoll)
	defer ticker.Stop()
	for range ticker.C {
		a.captureMain()
		a.fillScreen()
	}
}

func (a *App) guardUserFocus() {
	if keepForeground(a.userWindow, focusGuardFor) {
		a.log.Info("фокус возвращён окну пользователя после перезапуска")
	}
}
