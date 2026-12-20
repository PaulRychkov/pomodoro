package main

import (
	"reflect"
	"testing"
	"time"
)

func TestHungWindowIsReportedOnceThenRestarted(t *testing.T) {
	p := newHangPolicy()
	t0 := time.Date(2026, 12, 9, 19, 23, 0, 0, time.UTC)
	steps := []struct {
		at         time.Duration
		responsive bool
		want       hangAction
	}{
		{0, true, hangNone},
		{3 * time.Second, false, hangNone},
		{12 * time.Second, false, hangNone},
		{18 * time.Second, false, hangReport},
		{21 * time.Second, false, hangNone},
		{40 * time.Second, false, hangNone},
		{63 * time.Second, false, hangRestart},
	}
	for _, s := range steps {
		if got := p.ui(t0.Add(s.at), s.responsive); got != s.want {
			t.Fatalf("at %v responsive=%v: got %v, want %v", s.at, s.responsive, got, s.want)
		}
	}
}

func TestShortStallDoesNotRestart(t *testing.T) {
	p := newHangPolicy()
	t0 := time.Now()
	p.ui(t0, false)
	if got := p.ui(t0.Add(20*time.Second), false); got != hangReport {
		t.Fatalf("20 s stall is reported, got %v", got)
	}
	if got := p.ui(t0.Add(23*time.Second), true); got != hangNone {
		t.Fatalf("recovered window, got %v", got)
	}
	if got := p.ui(t0.Add(70*time.Second), false); got != hangNone {
		t.Fatalf("a new stall starts counting from zero, got %v", got)
	}
	if got := p.ui(t0.Add(90*time.Second), false); got != hangReport {
		t.Fatalf("the new stall is reported again, got %v", got)
	}
}

func TestSilentPageIsReloadedThenRestarted(t *testing.T) {
	p := newHangPolicy()
	t0 := time.Now()
	if got := p.page(t0, time.Time{}); got != hangNone {
		t.Fatalf("a page that never answered is not judged, got %v", got)
	}
	pong := t0
	if got := p.page(t0.Add(60*time.Second), pong); got != hangNone {
		t.Fatalf("60 s without pong is fine, got %v", got)
	}
	if got := p.page(t0.Add(80*time.Second), pong); got != hangReload {
		t.Fatalf("80 s without pong reloads, got %v", got)
	}
	if got := p.page(t0.Add(120*time.Second), pong); got != hangNone {
		t.Fatalf("waits after reload, got %v", got)
	}
	if got := p.page(t0.Add(160*time.Second), pong); got != hangRestart {
		t.Fatalf("still silent after reload restarts, got %v", got)
	}
}

func TestPageAnsweringAfterReloadIsHealthy(t *testing.T) {
	p := newHangPolicy()
	t0 := time.Now()
	if got := p.page(t0.Add(80*time.Second), t0); got != hangReload {
		t.Fatalf("got %v", got)
	}
	if got := p.page(t0.Add(100*time.Second), t0.Add(95*time.Second)); got != hangNone {
		t.Fatalf("fresh pong after reload, got %v", got)
	}
	if got := p.page(t0.Add(200*time.Second), t0.Add(95*time.Second)); got != hangReload {
		t.Fatalf("a later silence starts with a reload again, got %v", got)
	}
}

func TestRestartsAreLimitedWithinAnHour(t *testing.T) {
	cases := []struct {
		count  int
		uptime time.Duration
		next   int
		ok     bool
	}{
		{0, time.Minute, 1, true},
		{2, time.Minute, 3, true},
		{3, time.Minute, 3, false},
		{3, 2 * time.Hour, 1, true},
	}
	for _, c := range cases {
		next, ok := nextRestart(c.count, c.uptime)
		if next != c.next || ok != c.ok {
			t.Fatalf("count %d uptime %v: got %d %v, want %d %v", c.count, c.uptime, next, ok, c.next, c.ok)
		}
	}
}

func TestRelaunchArgsRoundTrip(t *testing.T) {
	for _, closed := range []bool{false, true} {
		args := relaunchArgs(31288, 2, closed)
		got := parseLaunchArgs(append([]string{"--unrelated"}, args...))
		if !reflect.DeepEqual(got, launchArgs{afterPID: 31288, restarts: 2, closed: closed}) {
			t.Fatalf("got %+v from %v", got, args)
		}
	}
	if got := parseLaunchArgs(nil); got != (launchArgs{}) {
		t.Fatalf("plain start, got %+v", got)
	}
}

func TestMainWindowNeverRestoresToAnIconOrOverlaySize(t *testing.T) {
	cases := []struct {
		name         string
		w, h         int32
		scale        float64
		wantW, wantH int32
	}{
		{"saved main window", 1470, 1050, 1.5, 1470, 1050},
		{"minimised icon rect", 160, 28, 1.5, 1470, 1050},
		{"overlay size", 270, 270, 1.5, 1470, 1050},
		{"nothing saved", 0, 0, 1, 980, 700},
		{"small but usable", 500, 380, 1, 500, 380},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, h := saneMainSize(c.w, c.h, c.scale)
			if w != c.wantW || h != c.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, c.wantW, c.wantH)
			}
		})
	}
}

func TestPageThatNeverAnswersIsReloaded(t *testing.T) {
	var h health
	p := newHangPolicy()
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if got := p.page(start, h.last()); got != hangNone {
		t.Fatalf("before the first ping: %v", got)
	}
	h.arm(start)
	h.arm(start.Add(15 * time.Second))
	if got := p.page(start.Add(74*time.Second), h.last()); got != hangNone {
		t.Fatalf("too early: %v", got)
	}
	if got := p.page(start.Add(76*time.Second), h.last()); got != hangReload {
		t.Fatalf("a page silent since the first ping must be reloaded, got %v", got)
	}
	h.pong(start.Add(80 * time.Second))
	h.arm(start.Add(90 * time.Second))
	if got := p.page(start.Add(100*time.Second), h.last()); got != hangNone {
		t.Fatalf("an answering page is healthy: %v", got)
	}
}

func TestAStallOfTheWholeSystemIsNotCountedAsAHangOfTheApp(t *testing.T) {
	if !systemStalled(false, false, true) {
		t.Fatal("the app and the taskbar both silent is a system stall")
	}
	if systemStalled(false, true, true) {
		t.Fatal("the taskbar answers, so the app itself hangs")
	}
	if systemStalled(false, false, false) {
		t.Fatal("without a taskbar to compare with, the hang counts")
	}
	if systemStalled(true, false, true) {
		t.Fatal("an answering app is not stalled")
	}
}

func TestMemoryLoadIsWrittenWithItsUnits(t *testing.T) {
	fields := memoryLoad{Percent: 93, FreeRAMMB: 1024, TotalRAMMB: 15257, FreeCommitMB: 5400, TotalCommitMB: 35430}.fields()
	keys := map[string]bool{}
	for _, f := range fields {
		keys[f.Key] = true
	}
	for _, want := range []string{"memory_load_percent", "ram_free_mb", "ram_total_mb", "commit_free_mb", "commit_total_mb"} {
		if !keys[want] {
			t.Fatalf("missing %s in %v", want, keys)
		}
	}
}
