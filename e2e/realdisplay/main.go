//go:build windows

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Case struct {
	ID    string
	Title string
	Run   func(t *T)
}

var registry []Case

func register(id, title string, run func(t *T)) {
	registry = append(registry, Case{ID: id, Title: title, Run: run})
}

type T struct {
	b       *Bench
	c       Case
	slug    string
	dir     string
	start   time.Time
	mu      sync.Mutex
	fails   []string
	notes   []string
	metrics map[string]any
	app     *App
	fakes   []*FakeWin
	shots   int

	hubReady bool
}

type failNow struct{}

func (t *T) Logf(format string, args ...any) {
	msg := fmt.Sprintf("%6.1fs ", time.Since(t.start).Seconds()) + fmt.Sprintf(format, args...)
	t.mu.Lock()
	t.notes = append(t.notes, msg)
	t.mu.Unlock()
	fmt.Println("    " + msg)
}

func (t *T) Errorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	t.mu.Lock()
	t.fails = append(t.fails, msg)
	t.mu.Unlock()
	fmt.Println("    FAIL: " + msg)
	t.Shot("fail")
}

func (t *T) Fatalf(format string, args ...any) {
	t.Errorf(format, args...)
	panic(failNow{})
}

func (t *T) Check(ok bool, format string, args ...any) bool {
	if !ok {
		t.Errorf(format, args...)
	}
	return ok
}

func (t *T) Metric(key string, v any) {
	t.mu.Lock()
	t.metrics[key] = v
	t.mu.Unlock()
}

func (t *T) Failed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.fails) > 0
}

func (t *T) Eventually(timeout time.Duration, what string, cond func() (bool, string)) bool {
	deadline := time.Now().Add(timeout)
	detail := ""
	for {
		ok, d := cond()
		if ok {
			return true
		}
		detail = d
		if time.Now().After(deadline) {
			t.Errorf("timed out after %s waiting for %s: %s", timeout, what, detail)
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (t *T) Holds(d time.Duration, what string, cond func() (bool, string)) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ok, detail := cond(); !ok {
			t.Errorf("%s stopped holding: %s", what, detail)
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
	return true
}

func (t *T) Shot(name string) string {
	t.mu.Lock()
	t.shots++
	n := t.shots
	t.mu.Unlock()
	if n > 6 {
		return ""
	}
	path := filepath.Join(t.dir, fmt.Sprintf("%02d-%s.png", n, name))
	if err := t.b.Agent.Capture(t.b.Screen, path); err != nil {
		fmt.Println("    capture:", err)
		return ""
	}
	return path
}

func (t *T) Sleep(d time.Duration) { time.Sleep(d) }

type CaseResult struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Status   string         `json:"status"`
	Seconds  float64        `json:"seconds"`
	Failures []string       `json:"failures,omitempty"`
	Notes    []string       `json:"notes,omitempty"`
	Metrics  map[string]any `json:"metrics,omitempty"`
	Dir      string         `json:"dir"`
}

type PassResult struct {
	Pass  int          `json:"pass"`
	Cases []CaseResult `json:"cases"`
}

type RunResult struct {
	Started  time.Time    `json:"started"`
	Finished time.Time    `json:"finished"`
	Scale    float64      `json:"scale"`
	Screen   Rect         `json:"screen"`
	Passes   []PassResult `json:"passes"`
}

func slugOf(id string) string {
	return regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(id), "-")
}

func (b *Bench) cleanup() {
	if err := b.Agent.Kill(0); err != nil {
		fmt.Println("    cleanup:", err)
	}
	time.Sleep(700 * time.Millisecond)
}

func waitPastMidnight() {
	for {
		now := time.Now()
		minute := now.Hour()*60 + now.Minute()
		if minute < 23*60+56 && minute >= 2 {
			return
		}
		fmt.Println("    waiting for the day to roll over before the next case")
		time.Sleep(30 * time.Second)
	}
}

func (b *Bench) runCase(c Case, pass int) CaseResult {
	waitPastMidnight()
	slug := slugOf(c.ID)
	t := &T{b: b, c: c, slug: slug, dir: filepath.Join(b.Out, fmt.Sprintf("pass%d", pass), slug), start: time.Now(), metrics: map[string]any{}}
	_ = os.MkdirAll(t.dir, 0o755)
	b.cleanup()
	b.Tasks.Reset()
	b.Hub.Link.Mend()
	fmt.Printf("[pass %d] %s — %s\n", pass, c.ID, c.Title)
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(failNow); !ok {
					t.Errorf("panic: %v", r)
				}
			}
		}()
		c.Run(t)
	}()
	if t.app != nil {
		if t.Failed() {
			_ = os.WriteFile(filepath.Join(t.dir, "app.log"), []byte(t.app.Log()), 0o644)
		}
		if t.app.CDP != nil {
			t.app.CDP.Close()
		}
	}
	b.cleanup()
	if t.hubReady {
		b.Hub.Drop(t.hubDatabase(true, ""))
	}
	res := CaseResult{ID: c.ID, Title: c.Title, Status: "pass", Seconds: time.Since(t.start).Seconds(), Failures: t.fails, Notes: t.notes, Metrics: t.metrics, Dir: t.dir}
	if len(t.fails) > 0 {
		res.Status = "fail"
	}
	fmt.Printf("[pass %d] %s %s in %.1fs\n", pass, strings.ToUpper(res.Status), c.ID, res.Seconds)
	return res
}

func main() {
	root := flag.String("root", `C:\Users\pavel\pomotest\real`, "bench root")
	agentAddr := flag.String("agent", "127.0.0.1:18099", "desk agent address")
	passes := flag.Int("passes", 1, "full passes over the selected cases")
	only := flag.String("only", "", "regexp of case ids to run")
	skip := flag.String("skip", "", "regexp of case ids to skip")
	list := flag.Bool("list", false, "list the cases and exit")
	outName := flag.String("out", "", "output folder name under root\\out")
	flag.Parse()

	if *list {
		for _, c := range registry {
			fmt.Printf("%-40s %s\n", c.ID, c.Title)
		}
		return
	}
	name := *outName
	if name == "" {
		name = time.Now().Format("20060102-150405")
	}
	out := filepath.Join(*root, "out", name)
	if err := os.MkdirAll(out, 0o755); err != nil {
		fmt.Println(err)
		os.Exit(2)
	}
	b, err := NewBench(*root, out, *agentAddr)
	if err != nil {
		fmt.Println("bench:", err)
		os.Exit(2)
	}
	var onlyRe, skipRe *regexp.Regexp
	if *only != "" {
		onlyRe = regexp.MustCompile(*only)
	}
	if *skip != "" {
		skipRe = regexp.MustCompile(*skip)
	}
	run := RunResult{Started: time.Now(), Scale: b.Scale, Screen: b.Screen}
	save := func() {
		run.Finished = time.Now()
		raw, _ := json.MarshalIndent(run, "", "  ")
		_ = os.WriteFile(filepath.Join(out, "results.json"), raw, 0o644)
	}
	failed := 0
	for pass := 1; pass <= *passes; pass++ {
		pr := PassResult{Pass: pass}
		run.Passes = append(run.Passes, pr)
		for _, c := range registry {
			if onlyRe != nil && !onlyRe.MatchString(c.ID) || skipRe != nil && skipRe.MatchString(c.ID) {
				continue
			}
			res := b.runCase(c, pass)
			if res.Status != "pass" {
				failed++
			}
			run.Passes[len(run.Passes)-1].Cases = append(run.Passes[len(run.Passes)-1].Cases, res)
			save()
		}
	}
	save()
	fmt.Println("results:", filepath.Join(out, "results.json"))
	for _, p := range run.Passes {
		ok := 0
		for _, c := range p.Cases {
			if c.Status == "pass" {
				ok++
			}
		}
		fmt.Printf("pass %d: %d/%d passed\n", p.Pass, ok, len(p.Cases))
		for _, c := range p.Cases {
			if c.Status != "pass" {
				fmt.Printf("  FAIL %s: %s\n", c.ID, strings.Join(c.Failures, " | "))
			}
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
}
