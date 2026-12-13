package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

var ErrNothingRemembered = errors.New("the task tree has never been read")

type remembered struct {
	Config *models.ActivityConfig `json:"config,omitempty"`
	Tree   []Tree                 `json:"tree,omitempty"`
}

type Memory struct {
	path string
	log  *zap.Logger

	mu    sync.Mutex
	data  remembered
	saved []byte
}

func NewMemory(path string, log *zap.Logger) *Memory {
	if log == nil {
		log = zap.NewNop()
	}
	m := &Memory{path: path, log: log}
	if path == "" {
		return m
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	if err := json.Unmarshal(raw, &m.data); err != nil {
		log.Warn("последние настройки слежения не читаются", zap.Error(err))
		m.data = remembered{}
		return m
	}
	m.saved = raw
	return m
}

func (m *Memory) Config() models.ActivityConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data.Config == nil {
		return models.ActivityConfig{}
	}
	return *m.data.Config
}

func (m *Memory) KeepConfig(cfg models.ActivityConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data.Config != nil && *m.data.Config == cfg {
		return
	}
	m.data.Config = &cfg
	m.storeLocked()
}

func (m *Memory) Tree() []Tree {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data.Tree
}

func (m *Memory) KeepTree(tree []Tree) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data.Tree = tree
	m.storeLocked()
}

func (m *Memory) storeLocked() {
	raw, err := json.Marshal(m.data)
	if err != nil || bytes.Equal(raw, m.saved) || m.path == "" {
		return
	}
	if err := writeJSONFile(m.path, m.data); err != nil {
		m.log.Warn("последние настройки слежения не сохранены", zap.Error(err))
		return
	}
	m.saved = raw
}

type RememberingCatalog struct {
	Catalog
	Memory *Memory
}

func (c RememberingCatalog) Tree(ctx context.Context) ([]Tree, error) {
	tree, err := c.Catalog.Tree(ctx)
	if err == nil && len(tree) > 0 {
		c.Memory.KeepTree(tree)
		return tree, nil
	}
	if known := c.Memory.Tree(); len(known) > 0 {
		return known, nil
	}
	return tree, err
}

type StandbyCatalog struct {
	Memory     *Memory
	RemoteWork string
}

func (c StandbyCatalog) Tree(context.Context) ([]Tree, error) {
	if tree := c.Memory.Tree(); len(tree) > 0 {
		return tree, nil
	}
	return nil, ErrNothingRemembered
}

func (c StandbyCatalog) RemoteBinding(context.Context) (engine.Binding, string) {
	return BindingByName(c.Memory.Tree(), c.RemoteWork)
}

func BindingByName(tree []Tree, name string) (engine.Binding, string) {
	for _, n := range Flatten(tree) {
		if strings.EqualFold(strings.TrimSpace(n.Name), name) {
			return n.Binding(), n.Name
		}
	}
	return engine.Binding{Label: &name}, name
}

type StandbyControl struct{}

func (StandbyControl) Snapshot() engine.State { return engine.State{Phase: engine.PhaseIdle} }

func (StandbyControl) StartActivity(context.Context, engine.Binding) (*uuid.UUID, error) {
	return nil, nil
}

func (StandbyControl) PauseAt(context.Context, uuid.UUID, time.Time) error { return nil }

func (StandbyControl) Resume(context.Context, uuid.UUID) error { return nil }

func (StandbyControl) Retitle(context.Context, uuid.UUID, engine.Binding) error { return nil }

func (StandbyControl) StartBreak(context.Context) error { return nil }

func (StandbyControl) TakeBreak(context.Context, time.Time) error { return nil }

func (StandbyControl) UndoBreak(context.Context) error { return nil }

func (StandbyControl) ShowRest(time.Time) {}

func (StandbyControl) HideRest() {}

func (StandbyControl) Publish(Status) {}

func (m *Memory) StandbyConfig() models.ActivityConfig {
	cfg := m.Config()
	cfg.AutoFocus, cfg.AutoBreak = false, false
	return cfg
}
