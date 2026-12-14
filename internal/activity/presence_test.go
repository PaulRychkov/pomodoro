package activity

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/engine"
)

func TestNobodyWorksFollowsTheLastLook(t *testing.T) {
	h := newHarness(nil)
	if !h.tracker.NobodyWorks() {
		t.Fatal("before the first look nobody is known to work")
	}
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(10*time.Second, true)
	if h.tracker.NobodyWorks() {
		t.Fatal("a person types in the editor")
	}
	h.run(40*time.Second, false)
	if !h.tracker.NobodyWorks() {
		t.Fatal("no input for 40 s")
	}
	h.run(10*time.Second, true)
	h.now = h.now.Add(2 * time.Hour)
	if !h.tracker.NobodyWorks() {
		t.Fatal("after a sleep of the laptop the last look is too old")
	}
	h.window("steam", "Steam")
	h.run(10*time.Second, true)
	if !h.tracker.NobodyWorks() {
		t.Fatal("a game is not work")
	}
	h.cfg.AutoFocus = false
	if h.tracker.NobodyWorks() {
		t.Fatal("without automatic pomodoros a person at the laptop is enough")
	}
	h.cfg.Track = false
	if h.tracker.NobodyWorks() {
		t.Fatal("without tracking the timer goes by its own settings")
	}
}

func TestReturnStartsTheAwaitedPomodoroAtOnce(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoFocus, h.cfg.AutoBreak = false, false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.control.state = engine.State{Phase: engine.PhaseIdle, NextPhase: engine.PhaseFocus, AwaitsReturn: true}
	h.run(5*time.Minute, false)
	if h.control.count("start") != 0 {
		t.Fatalf("nobody came back: %v", h.control.names())
	}
	h.run(12*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("the return to work starts the awaited pomodoro: %v", h.control.names())
	}
}

func TestAWithdrawnPomodoroLeavesTheSegmentAlone(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(4*time.Second, true)
	id := uuid.New()
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseFocus}
	h.control.withdraws = true
	h.run(40*time.Second, false)
	if h.control.count("take_break") != 1 || h.tracker.seg == nil || h.tracker.seg.PausedSession {
		t.Fatalf("the idle time belongs to no pomodoro: %v %+v", h.control.names(), h.tracker.seg)
	}
}
