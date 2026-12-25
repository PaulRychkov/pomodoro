package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

type stack struct {
	engine  *engine.Engine
	handler http.Handler
	cancel  context.CancelFunc
	db      *gorm.DB
	dir     string
}

type stackConfig struct {
	dataDir  string
	web      fs.FS
	tasksURL string
	clock    engine.Clock
	settings models.Settings
	log      *zap.Logger
}

func newStack(cfg stackConfig) (*stack, error) {
	dir, err := os.MkdirTemp(cfg.dataDir, "db-*")
	if err != nil {
		return nil, fmt.Errorf("temp dir: %w", err)
	}
	s, err := buildStack(dir, cfg)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return s, nil
}

func buildStack(dir string, cfg stackConfig) (*stack, error) {
	db, err := localdb.Open(filepath.Join(dir, "pomodoro.db"))
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*stack, error) {
		localdb.Close(db)
		return nil, err
	}
	st := store.NewWithDB(db)

	settings := cfg.settings
	if err := st.Settings().Save(context.Background(), &settings); err != nil {
		return fail(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	eng := engine.New(st, cfg.clock)
	calendar := &days.Calendar{DB: db, Now: cfg.clock.Now}
	eng.SetDays(calendar)
	if err := eng.Init(ctx); err != nil {
		cancel()
		return fail(fmt.Errorf("engine: %w", err))
	}
	go eng.Run(ctx)

	planSvc := &plan.Service{
		Store:     st,
		Tasks:     tasksclient.New(cfg.tasksURL, "tasks"),
		Settings:  eng.Settings,
		Completed: func() int { return eng.Snapshot().CompletedToday },
		Focus:     eng,
		Now:       cfg.clock.Now,
		Days:      calendar,
	}
	eng.SetDurationProvider(planSvc.SlotDurations)
	eng.SetBlocksProvider(planSvc.Blocks)
	eng.SetDayTotalProvider(planSvc.DayTotal)
	refreshPlan := func() {
		if _, err := planSvc.Day(context.Background(), false); err != nil {
			cfg.log.Warn("обновление плана дня", zap.Error(err))
		}
	}
	eng.SetNotifier(func(state engine.State, reason string) {
		switch reason {
		case "completed":
			focusDone := state.NextPhase != engine.PhaseFocus
			go func() {
				if focusDone {
					if _, _, err := planSvc.HandleFocusCompleted(context.Background()); err != nil {
						cfg.log.Warn("автозакрытие вхождения", zap.Error(err))
					}
				}
				refreshPlan()
			}()
		case "started":
			go func() {
				if err := planSvc.LinkActive(context.Background()); err != nil {
					cfg.log.Warn("привязка помидора к слоту плана", zap.Error(err))
				}
				refreshPlan()
			}()
		case "day_rolled", "stopped":
			go refreshPlan()
		}
	})
	go refreshPlan()

	h := handler.New(eng, st, planSvc, cfg.log).WithStatic(cfg.web).
		WithActivity(&activity.Service{Store: activity.GormStore{DB: db}, Now: cfg.clock.Now, Days: calendar})
	return &stack{engine: eng, handler: h.Router(), cancel: cancel, db: db, dir: dir}, nil
}

func (s *stack) close() {
	s.cancel()
	localdb.Close(s.db)
	_ = os.RemoveAll(s.dir)
}

func mergeSettings(raw json.RawMessage) (models.Settings, error) {
	s := models.DefaultSettings()
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &s); err != nil {
			return models.Settings{}, fmt.Errorf("settings: %w", err)
		}
	}
	s.ID = 1
	if err := engine.ValidateSettings(s); err != nil {
		return models.Settings{}, fmt.Errorf("settings: %w", err)
	}
	return s, nil
}
