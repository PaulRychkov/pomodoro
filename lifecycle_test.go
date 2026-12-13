package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestLifecycleIsKeptBetweenStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app", lifecycleFile)
	s := openLifecycle(path)
	if got := s.get(); got != (Lifecycle{SelfRestore: true}) {
		t.Fatalf("fresh profile: %+v", got)
	}
	for _, want := range []Lifecycle{{SelfRestore: false}, {SelfRestore: false, CollectOnly: true}, {SelfRestore: true}} {
		changed, err := s.update(func(l *Lifecycle) { *l = want })
		if err != nil || !changed {
			t.Fatalf("%+v: changed %v, %v", want, changed, err)
		}
		if got := openLifecycle(path).get(); got != want {
			t.Fatalf("reopened %+v, want %+v", got, want)
		}
	}
	if changed, err := s.update(func(*Lifecycle) {}); changed || err != nil {
		t.Fatalf("nothing to change: %v, %v", changed, err)
	}
}

func TestBrokenLifecycleFileKeepsTheAppOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), lifecycleFile)
	if err := os.WriteFile(path, []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := openLifecycle(path).get(); got != (Lifecycle{SelfRestore: true}) {
		t.Fatalf("%+v", got)
	}
}

func TestCollectOnlyTracksWithoutPomodoros(t *testing.T) {
	cfg := models.ActivityConfig{Track: true, AutoFocus: true, AutoBreak: true, BrowserHistory: true}
	if got := (Lifecycle{SelfRestore: true}).tracking(cfg); got != cfg {
		t.Fatalf("pomodoros on: %+v", got)
	}
	got := Lifecycle{CollectOnly: true}.tracking(cfg)
	if got.AutoFocus || got.AutoBreak || !got.Track || !got.BrowserHistory {
		t.Fatalf("collect only: %+v", got)
	}
	shown := true
	cfg.Plaque = &shown
	if got := (Lifecycle{CollectOnly: true}).tracking(cfg); got.ShowsPlaque() || !*cfg.Plaque {
		t.Fatalf("the plaque in the collect-only mode: %+v, settings %v", got, *cfg.Plaque)
	}
}
