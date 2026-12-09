package plan

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

func advice(t *testing.T, f *serviceFixture) *Advice {
	t.Helper()
	a, err := f.svc.Advice(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if a == nil {
		t.Fatal("expected a plan advice")
	}
	return a
}

func otherTask(views []SlotView, not string) *models.TaskRef {
	for _, v := range views {
		if v.Task != nil && v.Task.ExternalID != not && v.Task.ExternalID != "w" {
			task := *v.Task
			return &task
		}
	}
	return nil
}

func TestAdviceNamesThePlannedTopicAndWhatComesNext(t *testing.T) {
	f := newFixture(t, "08:00")
	withEngine(t, f)
	views := f.day(t, false)
	a := advice(t, f)
	if a.Idx != views[0].Idx || a.Title != slotTopic(views[0]) || a.Title == "" || a.Matches {
		t.Fatalf("without a pomodoro the advice is the current slot: %+v, slot %+v", a, views[0])
	}
	if a.Next != slotTopic(views[1]) {
		t.Fatalf("the advice tells what comes next: %+v, next slot %+v", a, views[1])
	}
	startSlot(t, f, 0)
	if a = advice(t, f); !a.Matches || a.Title != slotTopic(views[0]) {
		t.Fatalf("a pomodoro started from the plan matches it: %+v", a)
	}
}

func TestAdviceSeesAPomodoroRenamedAwayFromThePlan(t *testing.T) {
	f := newFixture(t, "08:00")
	eng := withEngine(t, f)
	views := f.day(t, false)
	planned := slotTopic(views[0])
	startSlot(t, f, 0)
	other := otherTask(views, views[0].Task.ExternalID)
	if other == nil {
		t.Fatal("the plan needs a second topic")
	}
	id := *eng.Snapshot().SessionID
	if _, err := eng.Relabel(context.Background(), id, engine.Binding{Task: other}); err != nil {
		t.Fatal(err)
	}
	a := advice(t, f)
	if a.Matches || a.Title != planned {
		t.Fatalf("the plan still recommends %q while the pomodoro holds other work: %+v", planned, a)
	}
}

func TestCompletedPomodoroLeavesItsRealTopicInThePlan(t *testing.T) {
	f := newFixture(t, "08:00")
	eng := withEngine(t, f)
	views := f.day(t, false)
	startSlot(t, f, 0)
	other := otherTask(views, views[0].Task.ExternalID)
	id := *eng.Snapshot().SessionID
	if _, err := eng.Relabel(context.Background(), id, engine.Binding{Task: other}); err != nil {
		t.Fatal(err)
	}
	f.advance(20 * time.Minute)
	if _, err := eng.Stop(context.Background(), models.OutcomeCompleted); err != nil {
		t.Fatal(err)
	}
	ext, _, err := f.svc.HandleFocusCompleted(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ext != other.ExternalID {
		t.Fatalf("progress goes to the work actually done %q, got %q", other.ExternalID, ext)
	}
	after := f.day(t, false)
	if !after[0].Done || after[0].Task == nil || after[0].Task.ExternalID != other.ExternalID {
		t.Fatalf("the done slot shows the work actually done: %+v", after[0])
	}
}
