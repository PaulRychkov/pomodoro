package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
)

type remembered struct {
	Tree []Tree `json:"tree,omitempty"`
}

type Memory struct {
	path string
	log  *zap.Logger

	mu     sync.Mutex
	data   remembered
	saved  []byte
	next   time.Time
	asking bool
}

const (
	treeFresh      = time.Minute
	treeBackground = 20 * time.Second
)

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
		log.Warn("последнее дерево задач не читается", zap.Error(err))
		m.data = remembered{}
		return m
	}
	m.saved = raw
	return m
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
	raw, err := json.Marshal(m.data)
	if err != nil || bytes.Equal(raw, m.saved) || m.path == "" {
		return
	}
	if err := writeJSONFile(m.path, m.data); err != nil {
		m.log.Warn("последнее дерево задач не сохранено", zap.Error(err))
		return
	}
	m.saved = raw
}

type RememberingCatalog struct {
	Catalog
	Memory *Memory
}

func (c RememberingCatalog) Tree(ctx context.Context) ([]Tree, error) {
	known := c.Memory.Tree()
	if len(known) == 0 {
		return c.ask(ctx)
	}
	if c.Memory.claim(time.Now()) {
		go c.askLater()
	}
	return known, nil
}

func (c RememberingCatalog) askLater() {
	defer c.Memory.release()
	ctx, done := context.WithTimeout(context.Background(), treeBackground)
	defer done()
	if _, err := c.ask(ctx); err != nil {
		c.Memory.log.Warn("дерево задач не обновлено", zap.Error(err))
	}
}

func (c RememberingCatalog) ask(ctx context.Context) ([]Tree, error) {
	tree, err := c.Catalog.Tree(ctx)
	if err == nil && len(tree) > 0 {
		c.Memory.KeepTree(tree)
	}
	return tree, err
}

func (m *Memory) claim(now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.asking || now.Before(m.next) {
		return false
	}
	m.asking, m.next = true, now.Add(treeFresh)
	return true
}

func (m *Memory) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asking = false
}

func BindingByName(tree []Tree, name string) (engine.Binding, string) {
	for _, n := range Flatten(tree) {
		if strings.EqualFold(strings.TrimSpace(n.Name), name) {
			return n.Binding(), n.Name
		}
	}
	return engine.Binding{Label: &name}, name
}

func writeJSONFile(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("directory of %s: %w", filepath.Base(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
}
