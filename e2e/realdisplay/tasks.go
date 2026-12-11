//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

type fakeTask struct {
	ID               string  `json:"id"`
	Title            string  `json:"title"`
	TopicID          *string `json:"topic_id"`
	Progress         string  `json:"progress"`
	IsActive         *bool   `json:"is_active"`
	StartTimeMinutes *int    `json:"start_time_minutes"`
	DurationMinutes  *int    `json:"estimated_duration_minutes"`
	EffortMinutes    *int    `json:"effort_minutes"`
	Priority         int     `json:"priority"`
	RequiresPomodoro *bool   `json:"requires_pomodoro"`
}

type fakeTopic struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
}

type TasksLog struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	TaskID string    `json:"task_id"`
	Value  string    `json:"value"`
}

type FakeTasks struct {
	mu       sync.Mutex
	topics   []fakeTopic
	tasks    []fakeTask
	done     map[string]bool
	progress map[string]int
	log      []TasksLog
	addr     string
}

func ptr[T any](v T) *T { return &v }

func StartFakeTasks(addr string) (*FakeTasks, error) {
	f := &FakeTasks{addr: addr}
	f.Reset()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/topics", f.listTopics)
	mux.HandleFunc("POST /api/v1/topics", f.createTopic)
	mux.HandleFunc("GET /api/v1/tasks", f.listTasks)
	mux.HandleFunc("GET /api/v1/occurrences", f.occurrences)
	mux.HandleFunc("POST /api/v1/occurrences/{id}/progress", f.logProgress)
	mux.HandleFunc("POST /api/v1/occurrences/{id}/complete", f.complete)
	go func() { _ = http.Serve(ln, mux) }()
	return f, nil
}

func (f *FakeTasks) URL() string { return "http://" + f.addr }

func (f *FakeTasks) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	work, learning, ai := "topic-work", "topic-learning", "topic-ai"
	flexible := func(id, title string, topic *string, effort, prio int) fakeTask {
		return fakeTask{ID: id, Title: title, TopicID: topic, Progress: "pending", IsActive: ptr(true),
			EffortMinutes: ptr(effort), Priority: prio, RequiresPomodoro: ptr(true)}
	}
	f.topics = []fakeTopic{
		{ID: work, Name: "Работа"},
		{ID: learning, Name: "Развитие"},
		{ID: ai, Name: "ИИ", ParentID: &learning},
	}
	f.tasks = []fakeTask{
		flexible("task-work", "Работа", &work, 120, 3),
		flexible("task-ai", "ИИ", &ai, 120, 3),
		flexible("task-english", "Английский", &learning, 60, 2),
	}
	f.done = map[string]bool{}
	f.progress = map[string]int{}
	f.log = nil
}

func (f *FakeTasks) Log() []TasksLog {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]TasksLog(nil), f.log...)
}

func (f *FakeTasks) Topics() []fakeTopic {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeTopic(nil), f.topics...)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *FakeTasks) listTopics(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply(w, http.StatusOK, f.topics)
}

func (f *FakeTasks) createTopic(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		ParentID string `json:"parent_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		reply(w, http.StatusBadRequest, map[string]string{"error": "bad topic"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t := fakeTopic{ID: fmt.Sprintf("topic-new-%d", len(f.topics)+1), Name: body.Name}
	if body.ParentID != "" {
		t.ParentID = ptr(body.ParentID)
	}
	f.topics = append(f.topics, t)
	f.log = append(f.log, TasksLog{At: time.Now(), Kind: "topic", Value: body.Name})
	reply(w, http.StatusCreated, t)
}

func (f *FakeTasks) listTasks(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply(w, http.StatusOK, f.tasks)
}

type fakeOccurrence struct {
	ID              string    `json:"id"`
	TaskID          string    `json:"task_id"`
	Date            string    `json:"date"`
	Status          string    `json:"status"`
	ProgressMinutes int       `json:"progress_minutes"`
	Task            *fakeTask `json:"task"`
}

func (f *FakeTasks) occurrences(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("from")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	status := r.URL.Query().Get("status")
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []fakeOccurrence{}
	for i := range f.tasks {
		task := f.tasks[i]
		id := "occ_" + date + "_" + task.ID
		st := "pending"
		if f.done[id] {
			st = "completed"
		}
		if status != "" && status != st {
			continue
		}
		out = append(out, fakeOccurrence{ID: id, TaskID: task.ID, Date: date, Status: st, ProgressMinutes: f.progress[id], Task: &task})
	}
	reply(w, http.StatusOK, out)
}

func (f *FakeTasks) taskOf(occ string) string {
	for _, t := range f.tasks {
		if len(occ) > len(t.ID) && occ[len(occ)-len(t.ID):] == t.ID {
			return t.ID
		}
	}
	return ""
}

func (f *FakeTasks) logProgress(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Minutes int `json:"minutes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	id := r.PathValue("id")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.progress[id] += body.Minutes
	f.log = append(f.log, TasksLog{At: time.Now(), Kind: "progress", TaskID: f.taskOf(id), Value: fmt.Sprint(body.Minutes)})
	reply(w, http.StatusOK, map[string]any{"id": id, "progress_minutes": f.progress[id]})
}

func (f *FakeTasks) complete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.done[id] = true
	f.log = append(f.log, TasksLog{At: time.Now(), Kind: "complete", TaskID: f.taskOf(id)})
	reply(w, http.StatusOK, map[string]any{"id": id, "status": "completed"})
}
