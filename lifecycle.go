package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	lifecycleFile = "lifecycle.json"
	askCloseEvent = "app:ask-close"
)

type Lifecycle struct {
	SelfRestore bool `json:"self_restore"`
	CollectOnly bool `json:"collect_only"`
}

type lifecycleStore struct {
	path string
	mu   sync.Mutex
	now  Lifecycle
}

func openLifecycle(path string) *lifecycleStore {
	s := &lifecycleStore{path: path, now: Lifecycle{SelfRestore: true}}
	if path == "" {
		return s
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	saved := s.now
	if json.Unmarshal(raw, &saved) == nil {
		s.now = saved
	}
	return s
}

func (s *lifecycleStore) get() Lifecycle {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

func (s *lifecycleStore) update(change func(*Lifecycle)) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.now
	change(&next)
	if next == s.now {
		return false, nil
	}
	s.now = next
	if s.path == "" {
		return true, nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return true, fmt.Errorf("encode the lifecycle: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return true, fmt.Errorf("directory of the lifecycle: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return true, fmt.Errorf("write the lifecycle: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return true, fmt.Errorf("replace the lifecycle: %w", err)
	}
	return true, nil
}

func (l Lifecycle) tracking(cfg models.ActivityConfig) models.ActivityConfig {
	if l.CollectOnly {
		cfg.AutoFocus, cfg.AutoBreak = false, false
	}
	return cfg
}

func (a *App) GetLifecycle() Lifecycle {
	return a.lifecycle.get()
}

func (a *App) SetSelfRestore(on bool) (Lifecycle, error) {
	changed, err := a.lifecycle.update(func(l *Lifecycle) { l.SelfRestore = on })
	if changed {
		a.log.Info("самовосстановление помидоров", zap.Bool("on", on))
	}
	return a.lifecycle.get(), err
}

func (a *App) TurnOffPomodoros() error {
	if _, err := a.lifecycle.update(func(l *Lifecycle) { l.CollectOnly = true }); err != nil {
		return err
	}
	a.log.Info("помидоры выключены, учёт активности продолжается")
	if a.backend() == nil {
		if st := a.engine.Snapshot(); st.SessionID != nil {
			if _, err := a.engine.Stop(context.Background(), ""); err != nil {
				a.log.Warn("остановка помидора при выключении", zap.Error(err))
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keepMainPlacementLocked()
	a.mainPlacement.minimised = false
	a.closed = true
	a.hideMainLocked()
	return nil
}

func (a *App) turnOnPomodoros(why string) {
	changed, err := a.lifecycle.update(func(l *Lifecycle) { l.CollectOnly = false })
	if err != nil {
		a.log.Warn("включение помидоров", zap.Error(err))
	}
	if changed {
		a.log.Info("помидоры снова включены", zap.String("why", why))
	}
}

func (a *App) askClose() {
	a.mu.Lock()
	overlay := a.mode == modeOverlay
	a.mu.Unlock()
	if overlay {
		if err := a.ExitOverlay(); err != nil {
			a.log.Warn("главное окно для вопроса о выключении", zap.Error(err))
		}
	}
	runtime.EventsEmit(a.ctx, askCloseEvent)
}
