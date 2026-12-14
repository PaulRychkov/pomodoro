//go:build windows

package main

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	workPage      = "Claude — pomodoro"
	gamePage      = "Steam"
	newsPage      = "Lenta.ru — новости дня"
	chatPage      = "Telegram Web"
	mailPage      = "Входящие — Outlook"
	remotePage    = "Подключение к удалённому рабочему столу"
	browser       = "msedge"
	systemProgram = "winver"
	remoteProgram = "mstsc"
	profiles      = 8
	titleBarPoint = 14
)

type PageOption int

const (
	FullScreen PageOption = iota
	Topmost
	Animated
)

type UserWindow struct {
	t       *T
	Pid     int
	App     string
	Title   string
	Rect    Rect
	program bool
}

func (t *T) pageURL(slot int, title string, animated bool) string {
	script := `let n=0;addEventListener("keydown",()=>{document.getElementById("typed").textContent=++n});`
	if animated {
		script += `const colors=["#F8FAFC","#1E293B","#5DC9E2"];let c=0;setInterval(()=>{document.body.style.background=colors[++c%3]},700);`
	}
	page := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><meta name="theme-color" content="#F8FAFC"><title>%s</title><body style="background:#F8FAFC"><p id="typed" style="position:fixed;bottom:0">0</p><script>%s</script>`,
		html.EscapeString(title), script)
	path := filepath.Join(t.b.Root, "pages", fmt.Sprintf("%d.html", slot))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("pages: %v", err)
	}
	if err := os.WriteFile(path, []byte(page), 0o644); err != nil {
		t.Fatalf("page: %v", err)
	}
	return (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path)}).String()
}

func (t *T) Page(title string, r Rect, options ...PageOption) *UserWindow {
	b := t.b
	slot := b.nextProfile
	b.nextProfile = (slot + 1) % profiles
	css := func(v int32) int { return int(float64(v) / b.Scale) }
	args := []string{
		"--app=" + t.pageURL(slot, title, slices.Contains(options, Animated)),
		"--user-data-dir=" + filepath.Join(b.Root, "edge", strconv.Itoa(slot)),
		fmt.Sprintf("--window-position=%d,%d", css(r.X), css(r.Y)),
		fmt.Sprintf("--window-size=%d,%d", css(r.W), css(r.H)),
		"--no-sandbox", "--test-type", "--no-first-run", "--no-default-browser-check", "--do-not-de-elevate", "--hide-crash-restore-bubble",
		"--disable-sync", "--disable-extensions", "--disable-background-networking", "--disable-component-update",
	}
	if slices.Contains(options, FullScreen) {
		args = append(args, "--start-fullscreen")
	}
	w := t.openWindow(browser, args, func(x Window) bool { return strings.HasPrefix(x.Title, title) })
	w.Title = title
	if slices.Contains(options, Topmost) {
		if err := b.Agent.Topmost(w.Pid); err != nil {
			t.Fatalf("topmost %s: %v", title, err)
		}
	}
	return w
}

func (t *T) Program(name string) *UserWindow {
	w := t.openWindow(name, nil, func(Window) bool { return true })
	w.program = true
	return w
}

func (t *T) openWindow(app string, args []string, fits func(Window) bool) *UserWindow {
	pid, err := t.b.Agent.Spawn(SpawnReq{AsPid: os.Getpid(), S4UUser: s4uUser, Exe: app, Args: args})
	if err != nil {
		t.Fatalf("open %s: %v", app, err)
	}
	w := &UserWindow{t: t, Pid: pid, App: app}
	t.Eventually(25*time.Second, app+" window", func() (bool, string) {
		list, err := t.b.Agent.Windows(strconv.Itoa(pid))
		if err != nil {
			return false, err.Error()
		}
		for _, x := range list {
			if x.Visible && x.W > 50 && x.H > 50 && fits(x) {
				w.Rect, w.Title = x.Rect(), x.Title
				return true, ""
			}
		}
		return false, fmt.Sprintf("%+v", list)
	})
	return w
}

func (w *UserWindow) Point() (int32, int32) {
	if w.program {
		return w.Rect.X + w.Rect.W/2, w.Rect.Y + w.t.b.px(titleBarPoint)
	}
	return w.Rect.X + w.Rect.W/2, w.Rect.Y + w.Rect.H*3/4
}

func (w *UserWindow) Focus() {
	x, y := w.Point()
	if err := w.t.b.Agent.Click(x, y, 1); err != nil {
		w.t.Fatalf("focus %s: %v", w.App, err)
	}
}

func (w *UserWindow) IsForeground() bool {
	info, err := w.t.b.Agent.Info()
	return err == nil && int(info.Foreground.Pid) == w.Pid
}

func (w *UserWindow) Type(n int) {
	if !w.IsForeground() {
		w.Focus()
	}
	keys := make([]uint16, n)
	for i := range keys {
		keys[i] = uint16(vkA + i%26)
	}
	if err := w.t.b.Agent.Keys(keys...); err != nil {
		w.t.Logf("type into %s: %v", w.App, err)
	}
}

func (w *UserWindow) WorkFor(d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		w.Type(2)
		time.Sleep(800 * time.Millisecond)
	}
}

func (w *UserWindow) WorkUntil(timeout time.Duration, cond func() bool) bool {
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if cond() {
			return true
		}
		w.Type(2)
		time.Sleep(800 * time.Millisecond)
	}
	return cond()
}

func (w *UserWindow) Close() {
	_ = w.t.b.Agent.Kill(w.Pid)
}
