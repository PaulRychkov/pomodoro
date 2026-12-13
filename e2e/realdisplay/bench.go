//go:build windows

package main

import (
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	appPort       = 18095
	cdpPort       = 18097
	tasksAddr     = "127.0.0.1:18096"
	deadURL       = "http://127.0.0.1:1"
	mainClass     = "wailsWindow"
	fakeClass     = "PomoFakeWindow"
	s4uUser       = "pavel"
	vkA           = 0x41
	vkEscape      = 0x1B
	vkF9          = 0x78
	overlayTopCut = 0.2
)

type Bench struct {
	Root   string
	Out    string
	Agent  *Agent
	Tasks  *FakeTasks
	Hub    *Hub
	Scale  float64
	Screen Rect
}

func NewBench(root, out, agentAddr string) (*Bench, error) {
	ag, err := NewAgent(agentAddr, filepath.Join(root, "agent.token"))
	if err != nil {
		return nil, err
	}
	info, err := ag.Info()
	if err != nil {
		return nil, err
	}
	if len(info.Monitors) == 0 {
		return nil, fmt.Errorf("agent sees no monitors")
	}
	m := info.Monitors[0]
	tasks, err := StartFakeTasks(tasksAddr)
	if err != nil {
		return nil, fmt.Errorf("fake tasks: %w", err)
	}
	hub, err := OpenHub(filepath.Join(root, "hub.dsn"))
	if err != nil {
		return nil, fmt.Errorf("hub: %w", err)
	}
	return &Bench{
		Root: root, Out: out, Agent: ag, Tasks: tasks, Hub: hub, Scale: m.Scale,
		Screen: Rect{X: m.X, Y: m.Y, W: m.W, H: m.H},
	}, nil
}

func (b *Bench) px(css float64) int32 { return int32(math.Round(css * b.Scale)) }

type AppOpts struct {
	Tasks    bool
	Keep     bool
	NoWait   bool
	Hidden   bool
	Closed   bool
	AsIs     bool
	HubFrom  string
	Args     []string
	Env      map[string]string
	Settings func(Settings)
}

type App struct {
	t    *T
	Pid  int
	Dir  string
	REST *REST
	CDP  *CDP
	env  map[string]string
}

func (t *T) hubDatabase(keep bool, from string) string {
	name := "bench_" + strings.ReplaceAll(t.slug, "-", "_")
	if keep && t.hubReady {
		return name
	}
	if from == "" {
		from = hubTemplate
	}
	if err := t.b.Hub.create(name, from); err != nil {
		t.Fatalf("hub database: %v", err)
	}
	t.hubReady = true
	return name
}

func (t *T) runDir() string { return filepath.Join(t.b.Root, "run", t.slug) }

func (t *T) Launch(opts AppOpts) *App {
	b := t.b
	dir := t.runDir()
	if !opts.Keep {
		_ = os.RemoveAll(dir)
	}
	for _, d := range []string{dir, filepath.Join(dir, "appdata"), filepath.Join(dir, "logs")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("run dir: %v", err)
		}
	}
	tasksURL := deadURL
	if opts.Tasks {
		tasksURL = b.Tasks.URL()
	}
	env := map[string]string{
		"POMO_HTTP_PORT": strconv.Itoa(appPort), "POMO_SYNC_INTERVAL_SECONDS": "5",
		"POMO_TASKS_URL": tasksURL, "POMO_KAFKA_BROKERS": "127.0.0.1:1", "POMO_AGENT_URL": deadURL, "POMO_AGENT_KEY": "",
		"OPENROUTER_API_KEY": "", "POMO_AGENT_SCREENSHOTS": "false", "POMO_LOG_DIR": filepath.Join(dir, "logs"), "POMO_LOG_LEVEL": "debug",
		"APPDATA": filepath.Join(dir, "appdata"), "LOCALAPPDATA": filepath.Join(dir, "appdata"),
		"POMO_TEST_WEBVIEW_ARGS": fmt.Sprintf("--remote-debugging-port=%d", cdpPort),
	}
	for k, v := range b.Hub.Env(t.hubDatabase(opts.Keep, opts.HubFrom)) {
		env[k] = v
	}
	for k, v := range opts.Env {
		env[k] = v
	}
	t.waitFreePort(cdpPort)
	pid := t.spawnApp(dir, env, opts.Args)
	if t.app != nil && t.app.CDP != nil {
		t.app.CDP.Close()
		t.app.CDP = nil
	}
	app := &App{t: t, Pid: pid, Dir: dir, REST: NewREST(appPort), env: env}
	t.app = app
	if opts.NoWait {
		t.Eventually(20*time.Second, "window visible", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Visible && w.W > 100, fmt.Sprintf("%+v", w)
		})
		cdp, err := DialCDP(cdpPort, 30*time.Second)
		if err != nil {
			t.Fatalf("cdp: %v", err)
		}
		app.CDP = cdp
		return app
	}
	t.Eventually(40*time.Second, "REST answers", func() (bool, string) {
		_, err := app.REST.State()
		return err == nil, fmt.Sprint(err)
	})
	if !opts.Hidden {
		t.Eventually(20*time.Second, "main window visible", func() (bool, string) {
			w, ok := app.Window()
			return ok && w.Visible && w.W > 100, fmt.Sprintf("%+v", w)
		})
	}
	app.connectCDP()
	if opts.AsIs {
		t.Logf("app pid %d started as it is", pid)
		return app
	}
	_, err := app.REST.Patch(func(s Settings) {
		s["day_start_minutes"] = 0
		s["day_end_minutes"] = 1440
		if opts.Settings != nil {
			opts.Settings(s)
		}
	})
	if err != nil {
		t.Fatalf("base settings: %v", err)
	}
	if opts.Closed {
		app.CloseMain()
	}
	t.Logf("app pid %d started", pid)
	return app
}

func (t *T) spawnApp(dir string, env map[string]string, args []string) int {
	pid, err := t.b.Agent.Spawn(SpawnReq{
		AsPid: os.Getpid(), S4UUser: s4uUser, Exe: filepath.Join(t.b.Root, "app", "pomodoro-real.exe"), Args: args,
		Dir: dir, Env: env, Out: filepath.Join(dir, "logs", fmt.Sprintf("stdout-%d.log", time.Now().UnixMilli())),
	})
	if err != nil {
		t.Fatalf("spawn app: %v", err)
	}
	return pid
}

func (t *T) waitFreePort(port int) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	t.Eventually(20*time.Second, "the debugging port is free", func() (bool, string) {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return false, err.Error()
		}
		return l.Close() == nil, ""
	})
}

func (a *App) LaunchAgain(args ...string) {
	pid := a.t.spawnApp(a.Dir, a.env, args)
	a.t.Eventually(15*time.Second, "the second process leaves", func() (bool, string) {
		return !a.t.alive(pid), fmt.Sprint(pid)
	})
}

func (a *App) CloseMain() {
	a.Click("btn-close")
	a.waitHidden(5 * time.Second)
}

func (t *T) alive(pid int) bool {
	procs, err := t.b.Agent.Processes()
	if err != nil {
		t.Logf("processes: %v", err)
		return true
	}
	for _, p := range procs {
		if p.Pid == pid {
			return true
		}
	}
	return false
}

func (a *App) connectCDP() {
	t := a.t
	cdp, err := DialCDP(cdpPort, 30*time.Second)
	if err != nil {
		t.Fatalf("cdp: %v", err)
	}
	a.CDP = cdp
	t.Eventually(30*time.Second, "page rendered", func() (bool, string) {
		var ok bool
		err := cdp.Eval(`!!(document.querySelector('[data-testid="nav-timer"]') || document.querySelector('[data-testid="overlay"]') || document.querySelector('[data-testid="rest-timer"]'))`, &ok)
		return ok, fmt.Sprint(err)
	})
}

func (a *App) Reconnect() {
	if a.CDP != nil {
		a.CDP.Close()
	}
	a.connectCDP()
}

func (a *App) Windows() []Window {
	list, err := a.t.b.Agent.Windows(strconv.Itoa(a.Pid))
	if err != nil {
		a.t.Logf("windows: %v", err)
		return nil
	}
	var out []Window
	for _, w := range list {
		if w.Class == mainClass {
			out = append(out, w)
		}
	}
	return out
}

func (a *App) Window() (Window, bool) {
	ws := a.Windows()
	for _, w := range ws {
		if w.Visible {
			return w, true
		}
	}
	if len(ws) > 0 {
		return ws[0], true
	}
	return Window{}, false
}

func (a *App) MustWindow() Window {
	w, ok := a.Window()
	if !ok {
		a.t.Fatalf("app window not found")
	}
	return w
}

func (a *App) State() State {
	st, err := a.REST.State()
	if err != nil {
		a.t.Fatalf("state: %v", err)
	}
	return st
}

func (a *App) Mode() string {
	var mode string
	if err := a.CDP.Eval(`document.querySelector('[data-testid="overlay"]') ? "overlay" : document.querySelector('[data-testid="rest-timer"]') ? "rest" : document.querySelector('[data-testid="nav-timer"]') ? "main" : "loading"`, &mode); err != nil {
		return "error: " + err.Error()
	}
	return mode
}

func (a *App) DPR() float64 {
	var dpr float64
	if err := a.CDP.Eval(`window.devicePixelRatio`, &dpr); err != nil || dpr == 0 {
		return a.t.b.Scale
	}
	return dpr
}

func (a *App) ScreenPoint(selector string) (int32, int32, bool) {
	r, err := a.CDP.Rect(selector)
	if err != nil || !r.Found {
		return 0, 0, false
	}
	w, ok := a.Window()
	if !ok {
		return 0, 0, false
	}
	dpr := a.DPR()
	return w.X + int32(math.Round((r.X+r.W/2)*dpr)), w.Y + int32(math.Round((r.Y+r.H/2)*dpr)), true
}

func (a *App) Click(id string) {
	a.ClickSel(tid(id))
}

func (a *App) ClickSel(selector string) {
	t := a.t
	var x, y int32
	a.Reveal(selector)
	t.Eventually(10*time.Second, "element "+selector+" clickable on screen", func() (bool, string) {
		g, err := a.CDP.Target(selector)
		if err != nil || !g.Found {
			return false, fmt.Sprint("not found ", err)
		}
		if !g.Hit {
			a.Reveal(selector)
			return false, fmt.Sprintf("not under its centre %+v", g)
		}
		w, ok := a.Window()
		if !ok {
			return false, "no window"
		}
		dpr := a.DPR()
		x = w.X + int32(math.Round(g.X*dpr))
		y = w.Y + int32(math.Round(g.Y*dpr))
		inside := x >= w.X && y >= w.Y && x < w.X+w.W && y < w.Y+w.H
		return inside, fmt.Sprintf("point %d,%d window %+v target %+v", x, y, w, g)
	})
	if err := t.b.Agent.Click(x, y, 1); err != nil {
		t.Fatalf("click %s at %d,%d: %v", selector, x, y, err)
	}
}

func (a *App) Text(id string) string {
	s, err := a.CDP.Text(tid(id))
	if err != nil {
		a.t.Logf("text %s: %v", id, err)
	}
	return strings.TrimSpace(s)
}

func (a *App) Has(id string) bool {
	ok, err := a.CDP.Exists(tid(id))
	return err == nil && ok
}

func (a *App) WaitMode(mode string, timeout time.Duration) bool {
	return a.t.Eventually(timeout, "mode "+mode, func() (bool, string) {
		m := a.Mode()
		return m == mode, m
	})
}

func (a *App) WaitState(timeout time.Duration, what string, cond func(State) bool) State {
	var st State
	a.t.Eventually(timeout, what, func() (bool, string) {
		var err error
		st, err = a.REST.State()
		if err != nil {
			return false, err.Error()
		}
		return cond(st), fmt.Sprintf("phase=%s paused=%v session=%s title=%q resumes=%v completed=%d", st.Phase, st.Paused, st.Session(), st.Title(), st.ResumesFocus, st.CompletedToday)
	})
	return st
}

func (a *App) Log() string {
	matches, _ := filepath.Glob(filepath.Join(a.Dir, "logs", "pomodoro-*.log"))
	var sb strings.Builder
	for _, m := range matches {
		raw, err := os.ReadFile(m)
		if err == nil {
			sb.Write(raw)
		}
	}
	matches, _ = filepath.Glob(filepath.Join(a.Dir, "logs", "stdout-*.log"))
	for _, m := range matches {
		raw, err := os.ReadFile(m)
		if err == nil {
			sb.Write(raw)
		}
	}
	return sb.String()
}

func (b *Bench) OverlayRect(size int) Rect {
	w := b.px(float64(size))
	x := b.Screen.X + (b.Screen.W-w)/2
	y := b.Screen.Y - int32(math.Round(float64(w)*overlayTopCut))
	return Rect{X: x, Y: y, W: w, H: w}
}

type FakeWin struct {
	t     *T
	Pid   int
	App   string
	Title string
	Rect  Rect
}

func (t *T) Spawn(app, title string, r Rect, extra ...string) *FakeWin {
	b := t.b
	args := append([]string{"-title", title, "-x", fmt.Sprint(r.X), "-y", fmt.Sprint(r.Y), "-w", fmt.Sprint(r.W), "-h", fmt.Sprint(r.H)}, extra...)
	pid, err := b.Agent.Spawn(SpawnReq{AsPid: os.Getpid(), S4UUser: s4uUser, Exe: filepath.Join(b.Root, "bin", "fake", app+".exe"), Args: args})
	if err != nil {
		t.Fatalf("spawn %s: %v", app, err)
	}
	w := &FakeWin{t: t, Pid: pid, App: app, Title: title, Rect: r}
	t.Eventually(10*time.Second, app+" window", func() (bool, string) {
		list, err := b.Agent.Windows(strconv.Itoa(pid))
		if err != nil {
			return false, err.Error()
		}
		for _, x := range list {
			if x.Visible && x.W > 50 {
				w.Rect = x.Rect()
				return true, ""
			}
		}
		return false, fmt.Sprint(len(list))
	})
	t.fakes = append(t.fakes, w)
	return w
}

func (w *FakeWin) Point() (int32, int32) {
	return w.Rect.X + w.Rect.W/2, w.Rect.Y + w.Rect.H*3/4
}

func (w *FakeWin) Focus() {
	x, y := w.Point()
	if err := w.t.b.Agent.Click(x, y, 1); err != nil {
		w.t.Fatalf("focus %s: %v", w.App, err)
	}
}

func (w *FakeWin) IsForeground() bool {
	info, err := w.t.b.Agent.Info()
	return err == nil && int(info.Foreground.Pid) == w.Pid
}

func (w *FakeWin) Type(n int) {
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

func (w *FakeWin) WorkFor(d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		w.Type(2)
		time.Sleep(800 * time.Millisecond)
	}
}

func (w *FakeWin) WorkUntil(timeout time.Duration, cond func() bool) bool {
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

func (w *FakeWin) Close() {
	_ = w.t.b.Agent.Kill(w.Pid)
}

func (a *App) PlannedFocusSeconds(settingsSeconds int) int {
	for _, s := range a.PlanNow() {
		if s.Done || s.Overflow {
			continue
		}
		if s.FocusMinutes != nil && *s.FocusMinutes*60 < settingsSeconds {
			return *s.FocusMinutes * 60
		}
		break
	}
	return settingsSeconds
}
