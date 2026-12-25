package tasksclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTasks struct {
	name string
	url  string

	mu          sync.Mutex
	mode        string
	gets, posts int
	release     chan struct{}
}

const (
	well       = ""
	silent     = "silent"
	broken     = "broken"
	dropsPosts = "drops posts"
)

func newFake(t *testing.T, name string) *fakeTasks {
	t.Helper()
	f := &fakeTasks{name: name, release: make(chan struct{})}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(f.release) })
	f.url = srv.URL
	return f
}

func (f *fakeTasks) set(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = mode
}

func (f *fakeTasks) seen() (gets, posts int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gets, f.posts
}

func (f *fakeTasks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	mode := f.mode
	if r.Method == http.MethodPost {
		f.posts++
	} else {
		f.gets++
	}
	f.mu.Unlock()
	_, _ = io.Copy(io.Discard, r.Body)
	switch {
	case mode == silent:
		select {
		case <-f.release:
		case <-r.Context().Done():
		}
		return
	case mode == broken:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	case mode == dropsPosts && r.Method == http.MethodPost:
		panic(http.ErrAbortHandler)
	}
	task := fmt.Sprintf(`{"id":"a","title":%q,"progress":"needs_action","is_active":true}`, f.name)
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/topics":
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":"new","name":%q}`, f.name)
	case r.Method == http.MethodPost:
	case r.URL.Path == "/api/v1/topics":
		fmt.Fprintf(w, `[{"id":"t","name":%q}]`, f.name)
	case r.URL.Path == "/api/v1/tasks":
		fmt.Fprintf(w, `[%s]`, task)
	case strings.HasPrefix(r.URL.Path, "/api/v1/occurrences"):
		fmt.Fprintf(w, `[{"id":"o1","task_id":"a","task":%s}]`, task)
	default:
		http.NotFound(w, r)
	}
}

func gone() string {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

func answeredBy(t *testing.T, c *Client) (string, time.Duration) {
	t.Helper()
	began := time.Now()
	topics, err := c.Topics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return topics[0].Name, time.Since(began)
}

func TestASilentFirstAddressDelaysOnlyOnce(t *testing.T) {
	first, second := newFake(t, "first"), newFake(t, "second")
	first.set(silent)
	c := New(first.url+" , "+second.url+"/", "tasks")
	c.attempt, c.patience = 300*time.Millisecond, 3*time.Second

	if name, took := answeredBy(t, c); name != "second" || took > 2*time.Second {
		t.Fatalf("answered by %s in %s", name, took)
	}
	if name, took := answeredBy(t, c); name != "second" || took > 250*time.Millisecond {
		t.Fatalf("again answered by %s in %s", name, took)
	}
	if gets, _ := first.seen(); gets != 1 {
		t.Fatalf("the silent address was asked %d times", gets)
	}
}

func TestThePreferredAddressComesBack(t *testing.T) {
	first, second := newFake(t, "first"), newFake(t, "second")
	first.set(broken)
	c := New(first.url+","+second.url, "tasks")
	c.pool.hold = 200 * time.Millisecond

	if name, _ := answeredBy(t, c); name != "second" {
		t.Fatalf("answered by %s", name)
	}
	first.set(well)
	if name, _ := answeredBy(t, c); name != "second" {
		t.Fatalf("a fresh refusal is forgotten: %s", name)
	}
	if gets, _ := first.seen(); gets != 1 {
		t.Fatalf("the broken address was asked %d times", gets)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if name, _ := answeredBy(t, c); name == "first" {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the preferred address is never used again")
		}
	}
}

func TestTheRememberedAnswerComesWhenNobodyDoes(t *testing.T) {
	server := newFake(t, "server")
	path := filepath.Join(t.TempDir(), "cache", "tasks.json")
	c := New(server.url, "tasks").Remember(path)
	ctx := context.Background()
	answeredBy(t, c)
	if _, err := c.Search(ctx, "", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RefreshPlanned(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}

	server.set(silent)
	c.grace = 200 * time.Millisecond
	if name, took := answeredBy(t, c); name != "server" || took > time.Second {
		t.Fatalf("answered %s in %s", name, took)
	}

	restarted := New(gone(), "tasks").Remember(path)
	if name, took := answeredBy(t, restarted); name != "server" || took > time.Second {
		t.Fatalf("after a restart answered %s in %s", name, took)
	}
	if found, err := restarted.Search(ctx, "serv", 5); err != nil || len(found) != 1 {
		t.Fatalf("tasks after a restart: %v %v", found, err)
	}
	if due, err := restarted.DueToday(ctx, time.Now()); err != nil || len(due) != 1 {
		t.Fatalf("today's tasks after a restart: %v %v", due, err)
	}
	if due, err := restarted.RefreshPlanned(ctx, time.Now()); err != nil || len(due) != 1 {
		t.Fatalf("a refresh without the server: %v %v", due, err)
	}

	stranger := New(gone(), "tasks")
	began := time.Now()
	if _, err := stranger.Topics(ctx); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("with nothing remembered: %v", err)
	}
	if took := time.Since(began); took > 4*time.Second {
		t.Fatalf("the answer took %s", took)
	}
}

func TestAWriteGoesToTheNextAddressOnlyIfItNeverLeft(t *testing.T) {
	ctx := context.Background()
	first, second := newFake(t, "first"), newFake(t, "second")

	c := New(gone()+","+second.url, "tasks")
	topic, err := c.CreateTopic(ctx, "Учёба", "")
	if err != nil || topic.Name != "second" {
		t.Fatalf("a topic with the first address away: %+v %v", topic, err)
	}
	if done, err := New(gone()+","+second.url, "tasks").CompleteTodayOccurrence(ctx, "a", time.Now()); err != nil || !done {
		t.Fatalf("completing with the first address away: %v %v", done, err)
	}
	if _, posts := second.seen(); posts != 2 {
		t.Fatalf("%d posts on the second address", posts)
	}

	first.set(dropsPosts)
	both := New(first.url+","+second.url, "tasks")
	if _, err := both.CreateTopic(ctx, "Спорт", ""); err == nil {
		t.Fatal("a write without an answer is reported as done")
	}
	if err := New(first.url+","+second.url, "tasks").LogProgress(ctx, "a", 25, time.Now()); err == nil {
		t.Fatal("progress without an answer is reported as done")
	}
	if _, posts := second.seen(); posts != 2 {
		t.Fatalf("a write that may have arrived is repeated elsewhere: %d posts", posts)
	}
}
