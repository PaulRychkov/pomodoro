package main

import (
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestTheAppAndTheTaskbarAreAskedAtTheSameMomentSoAShortSystemStallIsSeenAsOne(t *testing.T) {
	stall := 300 * time.Millisecond
	slow := func() { time.Sleep(stall) }
	start := time.Now()
	p := probeTogether(
		func() (bool, bool) { slow(); return true, true },
		func() bool { slow(); return false },
		func() (bool, bool) { slow(); return false, true },
	)
	if took := time.Since(start); took >= 2*stall {
		t.Fatalf("the three windows were asked one after another: %v", took)
	}
	if p.own() || !p.systemStalled() {
		t.Fatalf("overlay and taskbar silent together must be a system stall: %+v", p)
	}
	p = probeTogether(
		func() (bool, bool) { return true, true },
		func() bool { return false },
		func() (bool, bool) { return true, true },
	)
	if p.own() || p.systemStalled() {
		t.Fatalf("an overlay silent while the taskbar answers is the app's own hang: %+v", p)
	}
}

func TestTheLogTellsHowLongTheOverlayStayedSilent(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	var r recoveryWatch
	var calls atomic.Int32
	responds := func(time.Duration) bool {
		time.Sleep(20 * time.Millisecond)
		return calls.Add(1) >= 3
	}
	r.await(zap.New(core), "оверлей", responds)
	r.await(zap.New(core), "оверлей", responds)
	deadline := time.Now().Add(5 * time.Second)
	for logs.FilterMessage("оверлей снова отвечает").Len() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	entries := logs.FilterMessage("оверлей снова отвечает").All()
	if len(entries) != 1 {
		t.Fatalf("want one recovery entry, got %d", len(entries))
	}
	after, ok := entries[0].ContextMap()["after"].(time.Duration)
	if !ok || after < 40*time.Millisecond {
		t.Fatalf("recovery time %v is not recorded", entries[0].ContextMap()["after"])
	}
	if calls.Load() != 3 {
		t.Fatalf("a second watch ran alongside the first: %d probes", calls.Load())
	}
}
