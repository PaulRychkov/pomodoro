package plan

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestDueWatchDoesNotWaitForTheServer(t *testing.T) {
	now := time.Date(2026, 7, 5, 10, 0, 0, 0, time.Local)
	release := make(chan struct{})
	var changed atomic.Int32
	w := &DueWatch{
		Fetch: func(context.Context, time.Time) ([]tasksclient.DueTask, error) {
			<-release
			return []tasksclient.DueTask{{}}, nil
		},
		Changed: func() { changed.Add(1) },
	}
	began := time.Now()
	if _, known := w.Due(context.Background(), now, now, false); known {
		t.Fatal("the tasks are known before the server answered")
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the first answer took %s", took)
	}
	close(release)
	waitFor(t, "the change", func() bool { return changed.Load() == 1 })
	due, known := w.Due(context.Background(), now, now.Add(time.Second), false)
	if !known || len(due) != 1 {
		t.Fatalf("after the answer: %v %v", due, known)
	}
	if _, known = w.Due(context.Background(), now.AddDate(0, 0, 1), now.AddDate(0, 0, 1), false); known {
		t.Fatal("yesterday's tasks are taken for today's")
	}
}

func TestDueWatchKeepsTheLastAnswerWhenTheServerIsAway(t *testing.T) {
	now := time.Date(2026, 7, 5, 10, 0, 0, 0, time.Local)
	var fails atomic.Bool
	var asked atomic.Int32
	w := &DueWatch{Fetch: func(context.Context, time.Time) ([]tasksclient.DueTask, error) {
		asked.Add(1)
		if fails.Load() {
			return nil, errors.New("no network")
		}
		return []tasksclient.DueTask{{}}, nil
	}}
	if due, known := w.Due(context.Background(), now, now, true); !known || len(due) != 1 {
		t.Fatalf("a direct request: %v %v", due, known)
	}
	fails.Store(true)
	if due, known := w.Due(context.Background(), now, now.Add(2*time.Minute), true); !known || len(due) != 1 {
		t.Fatalf("without the server: %v %v", due, known)
	}
	n := asked.Load()
	w.Due(context.Background(), now, now.Add(2*time.Minute+time.Second), false)
	time.Sleep(50 * time.Millisecond)
	if asked.Load() != n {
		t.Fatal("asked again right after a failure")
	}
	w.Due(context.Background(), now, now.Add(3*time.Minute), false)
	waitFor(t, "the retry", func() bool { return asked.Load() == n+1 })
}

func TestDueWatchRefreshWaitsOnlySoLongAndTellsAboutALateAnswer(t *testing.T) {
	now := time.Date(2026, 7, 5, 10, 0, 0, 0, time.Local)
	release := make(chan struct{})
	var late atomic.Int32
	w := &DueWatch{
		Fetch: func(context.Context, time.Time) ([]tasksclient.DueTask, error) {
			<-release
			return []tasksclient.DueTask{{}}, nil
		},
		Late:     func() { late.Add(1) },
		Patience: 100 * time.Millisecond,
	}
	began := time.Now()
	if _, known := w.Due(context.Background(), now, now, true); known {
		t.Fatal("the tasks are known before the server answered")
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("a direct request held the caller for %s", took)
	}
	close(release)
	waitFor(t, "the late answer", func() bool { return late.Load() == 1 })
	if due, known := w.Due(context.Background(), now, now.Add(time.Second), false); !known || len(due) != 1 {
		t.Fatalf("after the late answer: %v %v", due, known)
	}
}
