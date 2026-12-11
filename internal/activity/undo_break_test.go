package activity

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/engine"
)

func indexOf(names []string, name string, from int) int {
	for i := from; i < len(names); i++ {
		if names[i] == name {
			return i
		}
	}
	return -1
}

func TestWorkThroughTheBreakStartUndoesTheBreak(t *testing.T) {
	h := newHarness(nil)
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(14*time.Second, true)
	if h.control.count("start") != 1 {
		t.Fatalf("focus must start on the work: %v", h.control.names())
	}
	id := uuid.New()
	at := h.now
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseShortBreak, NextPhase: engine.PhaseShortBreak, StartedAt: &at, CompletedToday: 1}
	h.run(8*time.Second, true)
	names := h.control.names()
	undo := indexOf(names, "undo_break", 0)
	if undo < 0 || indexOf(names, "start", undo) < 0 {
		t.Fatalf("the break the work went through is undone before the next pomodoro starts: %v", names)
	}
	if h.control.state.Phase != engine.PhaseFocus || h.control.parkedBreak != nil {
		t.Fatalf("no break may wait after the undo: %+v", h.control.state)
	}
}

func TestWorkAfterARealBreakKeepsTheBreak(t *testing.T) {
	h := newHarness(nil)
	h.cfg.AutoBreak = false
	h.window("code", "main.go - pomodoro - Visual Studio Code")
	h.run(14*time.Second, true)
	h.run(40*time.Second, false)
	id := uuid.New()
	at := h.now
	h.control.state = engine.State{SessionID: &id, Phase: engine.PhaseShortBreak, NextPhase: engine.PhaseShortBreak, StartedAt: &at, CompletedToday: 1}
	h.run(time.Minute, false)
	h.run(10*time.Second, true)
	if h.control.count("undo_break") != 0 {
		t.Fatalf("a break that began while nobody worked stays in the history: %v", h.control.names())
	}
	if h.control.count("start") != 2 {
		t.Fatalf("work after the break starts the next pomodoro: %v", h.control.names())
	}
}
