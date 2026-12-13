package activity

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type slowCatalog struct {
	Catalog
	tree  []Tree
	err   error
	gate  chan struct{}
	asked atomic.Int32
}

func (c *slowCatalog) Tree(context.Context) ([]Tree, error) {
	c.asked.Add(1)
	if c.gate != nil {
		<-c.gate
	}
	return c.tree, c.err
}

func TestKnownTreeIsUsedAtOnceAndRefreshedLater(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.json")
	NewMemory(path, nil).KeepTree([]Tree{{Name: "Работа"}})

	src := &slowCatalog{tree: []Tree{{Name: "Работа"}, {Name: "Учёба"}}, gate: make(chan struct{})}
	c := RememberingCatalog{Catalog: src, Memory: NewMemory(path, nil)}
	began := time.Now()
	tree, err := c.Tree(context.Background())
	if err != nil || len(tree) != 1 || time.Since(began) > time.Second {
		t.Fatalf("the remembered tree: %v %v after %s", tree, err, time.Since(began))
	}
	close(src.gate)
	for end := time.Now().Add(3 * time.Second); len(c.Memory.Tree()) != 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the tree was not refreshed")
		}
	}
	if _, err := c.Tree(context.Background()); err != nil || src.asked.Load() != 1 {
		t.Fatalf("asked %d times within a minute, %v", src.asked.Load(), err)
	}
	if got := NewMemory(path, nil).Tree(); len(got) != 2 {
		t.Fatalf("after a restart: %v", got)
	}
}

func TestFailedOrEmptyAnswerKeepsTheTree(t *testing.T) {
	for _, src := range []*slowCatalog{{err: errors.New("no network")}, {}} {
		m := NewMemory("", nil)
		m.KeepTree([]Tree{{Name: "Работа"}})
		c := RememberingCatalog{Catalog: src, Memory: m}
		if _, err := c.ask(context.Background()); !errors.Is(err, src.err) {
			t.Fatalf("error %v", err)
		}
		if len(m.Tree()) != 1 {
			t.Fatalf("the tree is lost: %v", m.Tree())
		}
	}
}
