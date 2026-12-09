package main

import (
	"testing"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
)

func TestFirstParkedSlotIsResumedBeforeANewPomodoro(t *testing.T) {
	ref := func(id string) *models.TaskRef { return &models.TaskRef{Source: "tasks", ExternalID: id} }
	work := engine.Binding{Task: ref("task-work")}
	cases := []struct {
		name  string
		slots []plan.SlotView
		want  int
		ok    bool
	}{
		{"nothing parked", []plan.SlotView{{Idx: 0, SessionState: plan.SessionDone}, {Idx: 1, Task: ref("task-work")}}, 0, false},
		{"any parked pomodoro", []plan.SlotView{{Idx: 1, Task: ref("task-work")}, {Idx: 2, Task: ref("task-ai"), SessionState: plan.SessionPaused}}, 2, true},
		{"parked one of the activity first", []plan.SlotView{{Idx: 2, Task: ref("task-ai"), SessionState: plan.SessionPaused}, {Idx: 3, Task: ref("task-work"), SessionState: plan.SessionPaused}}, 3, true},
		{"overflow ignored", []plan.SlotView{{Idx: 4, Task: ref("task-ai"), SessionState: plan.SessionPaused, Overflow: true}}, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			idx, ok := firstParked(c.slots, work)
			if idx != c.want || ok != c.ok {
				t.Fatalf("got %d %v, want %d %v", idx, ok, c.want, c.ok)
			}
		})
	}
}
