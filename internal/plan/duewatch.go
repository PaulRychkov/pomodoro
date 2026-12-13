package plan

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

type DueSource func(ctx context.Context, now time.Time, refresh bool) (due []tasksclient.DueTask, known bool)

const (
	dueFresh      = time.Minute
	dueRetry      = 15 * time.Second
	dueBackground = 20 * time.Second
)

type DueWatch struct {
	Fetch   func(ctx context.Context, now time.Time) ([]tasksclient.DueTask, error)
	Changed func()

	mu     sync.Mutex
	day    string
	tasks  []tasksclient.DueTask
	known  bool
	next   time.Time
	asking bool
}

func (w *DueWatch) Due(ctx context.Context, now time.Time, refresh bool) ([]tasksclient.DueTask, bool) {
	if refresh {
		w.ask(ctx, now)
		return w.last(now)
	}
	w.mu.Lock()
	w.turnLocked(now)
	if !w.asking && !now.Before(w.next) {
		w.asking = true
		go w.askLater(now)
	}
	w.mu.Unlock()
	return w.last(now)
}

func (w *DueWatch) askLater(now time.Time) {
	ctx, done := context.WithTimeout(context.Background(), dueBackground)
	defer done()
	changed := w.ask(ctx, now)
	w.mu.Lock()
	w.asking = false
	w.mu.Unlock()
	if changed && w.Changed != nil {
		w.Changed()
	}
}

func (w *DueWatch) ask(ctx context.Context, now time.Time) bool {
	tasks, err := w.Fetch(ctx, now)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.turnLocked(now)
	if err != nil {
		w.next = now.Add(dueRetry)
		return false
	}
	w.next = now.Add(dueFresh)
	changed := !w.known || !reflect.DeepEqual(w.tasks, tasks)
	w.tasks, w.known = tasks, true
	return changed
}

func (w *DueWatch) last(now time.Time) ([]tasksclient.DueTask, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.turnLocked(now)
	return w.tasks, w.known
}

func (w *DueWatch) turnLocked(now time.Time) {
	if day := now.Format("2006-01-02"); day != w.day {
		w.day, w.tasks, w.known, w.next = day, nil, false, time.Time{}
	}
}

func (s *Service) dueTasks(ctx context.Context, now time.Time, refresh bool) ([]tasksclient.DueTask, bool) {
	if s.Due != nil {
		return s.Due(ctx, now, refresh)
	}
	due, err := s.Tasks.DueToday(ctx, now)
	return due, err == nil
}
