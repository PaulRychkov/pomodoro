//go:build windows

package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"image/png"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const (
	deskOpTimeout = 150 * time.Second
	dragSample    = 4 * time.Millisecond
)

type agent struct {
	desktop  string
	grants   map[string]*grant
	token    string
	root     string
	mu       sync.Mutex
	children map[int]*exec.Cmd
	last     atomic.Int64
	quit     chan struct{}
	quitOnce sync.Once
	log      *log.Logger
}

func main() {
	listen := flag.String("listen", "127.0.0.1:18099", "listen address")
	token := flag.String("token", "", "shared secret for X-Agent-Token")
	root := flag.String("root", "", "directory where spawned executables and output files must live")
	idle := flag.Duration("idle", 30*time.Minute, "exit after this long without requests")
	relaunch := flag.Bool("relaunch", false, "start a copy in the active console session and exit")
	desktop := flag.String("desktop", `winsta0\winlogon`, "desktop for the relaunched copy")
	logPath := flag.String("log", "", "log file")
	ownDesktop := flag.String("own-desktop", "", "create this desktop in the console session, run on it and make it the input desktop")
	flag.Parse()

	out := os.Stderr
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			out = f
		}
	}
	lg := log.New(out, "", log.LstdFlags|log.Lmicroseconds)

	if *token == "" || *root == "" {
		lg.Fatal("-token and -root are required")
	}
	rootAbs, err := filepath.Abs(*root)
	if err != nil {
		lg.Fatal(err)
	}

	if *relaunch {
		session := consoleSession()
		args := []string{"-listen", *listen, "-token", *token, "-root", rootAbs, "-idle", idle.String(), "-log", *logPath, "-own-desktop", *ownDesktop}
		pid, err := relaunchIntoSession(session, *desktop, args)
		if err != nil {
			lg.Fatalf("relaunch into session %d on %s: %v", session, *desktop, err)
		}
		lg.Printf("relaunched as pid %d in session %d on %s", pid, session, *desktop)
		return
	}

	if *ownDesktop != "" && !strings.EqualFold(ownDesktopName(), *ownDesktop) {
		created, err := createDesktop(*ownDesktop)
		if err != nil {
			lg.Fatalf("create desktop %s: %v", *ownDesktop, err)
		}
		args := []string{"-listen", *listen, "-token", *token, "-root", rootAbs, "-idle", idle.String(), "-log", *logPath, "-own-desktop", *ownDesktop}
		pid, err := relaunchIntoSession(consoleSession(), `winsta0\`+*ownDesktop, args)
		if err == nil {
			time.Sleep(15 * time.Second)
		}
		closeDesktop(created)
		if err != nil {
			lg.Fatalf("relaunch onto %s: %v", *ownDesktop, err)
		}
		lg.Printf("relaunched as pid %d on desktop %s", pid, *ownDesktop)
		return
	}

	setDpiAware()
	keepAwake(true)
	defer keepAwake(false)

	if *ownDesktop != "" {
		restore, err := switchToOwnDesktop()
		if err != nil {
			lg.Printf("switch input desktop to %s: %v", *ownDesktop, err)
		} else {
			lg.Printf("input desktop switched to %s", *ownDesktop)
			defer func() {
				if err := restore(); err != nil {
					lg.Printf("restore input desktop: %v", err)
				} else {
					lg.Printf("input desktop restored")
				}
			}()
		}
	}

	a := &agent{
		token:    *token,
		root:     strings.ToLower(filepath.Clean(rootAbs)) + string(filepath.Separator),
		children: map[int]*exec.Cmd{},
		quit:     make(chan struct{}),
		log:      lg,
	}
	a.desktop = ownDesktopName()
	a.grants = map[string]*grant{}
	a.last.Store(time.Now().UnixNano())

	srv := &http.Server{Addr: *listen, Handler: a.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			lg.Printf("listen: %v", err)
			a.stop()
		}
	}()
	lg.Printf("agent pid %d listening on %s, session %d", os.Getpid(), *listen, consoleSession())

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
loop:
	for {
		select {
		case <-a.quit:
			break loop
		case <-ticker.C:
			if time.Since(time.Unix(0, a.last.Load())) > *idle {
				lg.Printf("idle for %s, exiting", *idle)
				break loop
			}
		}
	}
	a.killAll()
	a.revokeAll()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	lg.Printf("agent exit")
}

func (a *agent) stop() {
	a.quitOnce.Do(func() { close(a.quit) })
}

func (a *agent) onDesk(fn func(*inputDesk) error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		desk := &inputDesk{}
		if err := attachInputDesktop(desk); err != nil {
			a.log.Printf("attach input desktop: %v", err)
		}
		done <- fn(desk)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(deskOpTimeout):
		return fmt.Errorf("desktop operation did not finish in %s", deskOpTimeout)
	}
}

func (a *agent) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", a.handleInfo)
	mux.HandleFunc("GET /windows", a.handleWindows)
	mux.HandleFunc("POST /move", a.handleMove)
	mux.HandleFunc("POST /click", a.handleClick)
	mux.HandleFunc("POST /drag", a.handleDrag)
	mux.HandleFunc("POST /wheel", a.handleWheel)
	mux.HandleFunc("POST /key", a.handleKey)
	mux.HandleFunc("POST /capture", a.handleCapture)
	mux.HandleFunc("POST /record", a.handleRecord)
	mux.HandleFunc("POST /spawn", a.handleSpawn)
	mux.HandleFunc("POST /kill", a.handleKill)
	mux.HandleFunc("POST /observe", a.handleObserve)
	mux.HandleFunc("POST /thread", a.handleThread)
	mux.HandleFunc("POST /post", a.handlePost)
	mux.HandleFunc("POST /suspend", a.handleSuspend)
	mux.HandleFunc("POST /topmost", a.handleTopmost)
	mux.HandleFunc("GET /processes", a.handleProcesses)
	mux.HandleFunc("GET /stacks", func(w http.ResponseWriter, _ *http.Request) {
		buf := make([]byte, 1<<20)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(buf[:runtime.Stack(buf, true)])
	})
	mux.HandleFunc("POST /quit", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		go a.stop()
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Agent-Token")), []byte(a.token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		a.last.Store(time.Now().UnixNano())
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func (a *agent) childPids() map[uint32]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[uint32]bool{}
	for pid := range a.children {
		out[uint32(pid)] = true
	}
	return out
}

func (a *agent) ownsPoint(x, y int32) (Window, bool) {
	h := rootWindowAt(x, y)
	if h == 0 {
		return Window{}, false
	}
	w := describe(h)
	return w, a.isTest(w.Pid)
}

func (a *agent) handleInfo(w http.ResponseWriter, _ *http.Request) {
	var out map[string]any
	err := a.onDesk(func(d *inputDesk) error {
		p, cerr := cursor()
		vs := virtualScreen()
		fg := foreground()
		out = map[string]any{
			"pid":            os.Getpid(),
			"session":        consoleSession(),
			"input_desktop":  d.name,
			"virtual_screen": map[string]int32{"x": vs.Left, "y": vs.Top, "w": vs.Right - vs.Left, "h": vs.Bottom - vs.Top},
			"monitors":       monitors(),
			"cursor":         p,
			"cursor_error":   errString(cerr),
			"foreground":     describe(fg),
			"children":       a.childPids(),
		}
		return nil
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *agent) pidFilter(r *http.Request) map[uint32]bool {
	return a.pidSet(r.URL.Query().Get("pid"))
}

func (a *agent) pidSet(q string) map[uint32]bool {
	if q == "all" {
		return nil
	}
	if q == "" {
		return a.childPids()
	}
	out := map[uint32]bool{}
	for _, part := range strings.Split(q, ",") {
		if v, err := strconv.ParseUint(strings.TrimSpace(part), 10, 32); err == nil {
			out[uint32(v)] = true
		}
	}
	return out
}

func (a *agent) handleWindows(w http.ResponseWriter, r *http.Request) {
	filter := a.pidFilter(r)
	var list []Window
	_ = a.onDesk(func(d *inputDesk) error {
		list = desktopWindows(d.handle, filter)
		return nil
	})
	writeJSON(w, http.StatusOK, list)
}

type moveReq struct {
	X     int32 `json:"x"`
	Y     int32 `json:"y"`
	Steps int   `json:"steps"`
	Ms    int   `json:"ms"`
}

func (a *agent) glide(x, y int32, steps, ms int) error {
	from, err := cursor()
	if err != nil {
		from = point{X: x, Y: y}
	}
	if steps < 1 {
		steps = 1
	}
	for i := 1; i <= steps; i++ {
		nx := from.X + int32(float64(x-from.X)*float64(i)/float64(steps))
		ny := from.Y + int32(float64(y-from.Y)*float64(i)/float64(steps))
		if err := sendMouse(nx, ny, 0, 0); err != nil {
			if serr := setCursor(nx, ny); serr != nil {
				return errors.Join(err, serr)
			}
		}
		if ms > 0 && i < steps {
			time.Sleep(time.Duration(ms/steps) * time.Millisecond)
		}
	}
	return nil
}

func (a *agent) handleMove(w http.ResponseWriter, r *http.Request) {
	var req moveReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	err := a.onDesk(func(*inputDesk) error { return a.glide(req.X, req.Y, req.Steps, req.Ms) })
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type clickReq struct {
	X      int32  `json:"x"`
	Y      int32  `json:"y"`
	Button string `json:"button"`
	Count  int    `json:"count"`
	Steps  int    `json:"steps"`
	Ms     int    `json:"ms"`
}

func (a *agent) handleClick(w http.ResponseWriter, r *http.Request) {
	var req clickReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if req.Count < 1 {
		req.Count = 1
	}
	down, up := uint32(mouseLeftDown), uint32(mouseLeftUp)
	if req.Button == "right" {
		down, up = mouseRightDown, mouseRightUp
	}
	var target Window
	err := a.onDesk(func(*inputDesk) error {
		win, ok := a.ownsPoint(req.X, req.Y)
		target = win
		if !ok {
			return fmt.Errorf("refusing to click at %d,%d: window %s pid %d %q is not a test process", req.X, req.Y, win.Hwnd, win.Pid, win.Class)
		}
		if err := a.glide(req.X, req.Y, req.Steps, req.Ms); err != nil {
			return err
		}
		for i := 0; i < req.Count; i++ {
			if err := sendMouse(req.X, req.Y, down, 0); err != nil {
				return err
			}
			time.Sleep(15 * time.Millisecond)
			if err := sendMouse(req.X, req.Y, up, 0); err != nil {
				return err
			}
			if i+1 < req.Count {
				time.Sleep(60 * time.Millisecond)
			}
		}
		return nil
	})
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "window": target})
}

type dragReq struct {
	X1    int32 `json:"x1"`
	Y1    int32 `json:"y1"`
	X2    int32 `json:"x2"`
	Y2    int32 `json:"y2"`
	Steps int   `json:"steps"`
	Ms    int   `json:"ms"`
	Hold  int   `json:"hold"`
}

type dragPoint struct {
	T  float64 `json:"t"`
	CX int32   `json:"cx"`
	CY int32   `json:"cy"`
	X  int32   `json:"x"`
	Y  int32   `json:"y"`
}

func trailOf(h uintptr, stop <-chan struct{}) <-chan []dragPoint {
	out := make(chan []dragPoint, 1)
	go func() {
		var trail []dragPoint
		_ = onInputDesktop(func() error {
			start := time.Now()
			for {
				select {
				case <-stop:
					return nil
				case <-time.After(dragSample):
				}
				p, err := cursor()
				if err != nil {
					continue
				}
				w := describeFast(h)
				trail = append(trail, dragPoint{T: sinceMs(start), CX: p.X, CY: p.Y, X: w.X, Y: w.Y})
			}
		})
		out <- trail
	}()
	return out
}

func (a *agent) handleDrag(w http.ResponseWriter, r *http.Request) {
	var req dragReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var trail []dragPoint
	err := a.onDesk(func(*inputDesk) error {
		win, ok := a.ownsPoint(req.X1, req.Y1)
		if !ok {
			return fmt.Errorf("refusing to drag from %d,%d: window pid %d %q is not a test process", req.X1, req.Y1, win.Pid, win.Class)
		}
		if err := a.glide(req.X1, req.Y1, 4, 40); err != nil {
			return err
		}
		held := rootWindowAt(req.X1, req.Y1)
		if err := sendMouse(req.X1, req.Y1, mouseLeftDown, 0); err != nil {
			return err
		}
		time.Sleep(time.Duration(max(req.Hold, 50)) * time.Millisecond)
		stop := make(chan struct{})
		seen := trailOf(held, stop)
		moveErr := a.glide(req.X2, req.Y2, max(req.Steps, 2), max(req.Ms, 100))
		time.Sleep(50 * time.Millisecond)
		close(stop)
		trail = <-seen
		upErr := sendMouse(req.X2, req.Y2, mouseLeftUp, 0)
		return errors.Join(moveErr, upErr)
	})
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "trail": trail})
}

type wheelReq struct {
	X     int32 `json:"x"`
	Y     int32 `json:"y"`
	Delta int32 `json:"delta"`
}

func (a *agent) handleWheel(w http.ResponseWriter, r *http.Request) {
	var req wheelReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	err := a.onDesk(func(*inputDesk) error {
		win, ok := a.ownsPoint(req.X, req.Y)
		if !ok {
			return fmt.Errorf("refusing to scroll at %d,%d: window pid %d is not a test process", req.X, req.Y, win.Pid)
		}
		if err := a.glide(req.X, req.Y, 1, 0); err != nil {
			return err
		}
		return sendMouse(req.X, req.Y, mouseWheel, uint32(req.Delta))
	})
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type keyReq struct {
	Vk    []uint16 `json:"vk"`
	Chord bool     `json:"chord"`
}

func (a *agent) handleKey(w http.ResponseWriter, r *http.Request) {
	var req keyReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	err := a.onDesk(func(*inputDesk) error {
		fg := describe(foreground())
		if !a.isTest(fg.Pid) {
			return fmt.Errorf("refusing to type: foreground window pid %d %q is not a test process", fg.Pid, fg.Class)
		}
		if req.Chord {
			for _, vk := range req.Vk {
				if err := sendKey(vk, false); err != nil {
					return err
				}
			}
			for i := len(req.Vk) - 1; i >= 0; i-- {
				if err := sendKey(req.Vk[i], true); err != nil {
					return err
				}
			}
			return nil
		}
		for _, vk := range req.Vk {
			if err := sendKey(vk, false); err != nil {
				return err
			}
			time.Sleep(20 * time.Millisecond)
			if err := sendKey(vk, true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type region struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
	W int32 `json:"w"`
	H int32 `json:"h"`
}

func (a *agent) checkPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(strings.ToLower(abs), a.root) {
		return "", fmt.Errorf("path %s is outside %s", abs, a.root)
	}
	return abs, nil
}

func (a *agent) program(name string, args []string) (string, error) {
	switch name {
	case "msedge":
		const profile = "--user-data-dir="
		for _, arg := range args {
			if dir, ok := strings.CutPrefix(arg, profile); ok {
				if _, err := a.checkPath(dir); err != nil {
					return "", err
				}
				return filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"), nil
			}
		}
		return "", errors.New("a browser needs its own profile folder")
	case "winver", "mstsc":
		return filepath.Join(os.Getenv("SystemRoot"), "System32", name+".exe"), nil
	}
	return a.checkPath(name)
}

func (a *agent) region(r region) region {
	if r.W > 0 && r.H > 0 {
		return r
	}
	vs := virtualScreen()
	return region{X: vs.Left, Y: vs.Top, W: vs.Right - vs.Left, H: vs.Bottom - vs.Top}
}

type captureReq struct {
	region
	Path string `json:"path"`
}

func savePNG(path string, g *grabber) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, g.image()); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (a *agent) handleCapture(w http.ResponseWriter, r *http.Request) {
	var req captureReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	path, err := a.checkPath(req.Path)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var reg region
	err = a.onDesk(func(*inputDesk) error {
		reg = a.region(req.region)
		g, err := newGrabber(int(reg.W), int(reg.H))
		if err != nil {
			return err
		}
		defer g.close()
		if err := g.grab(reg.X, reg.Y); err != nil {
			return err
		}
		return savePNG(path, g)
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "region": reg})
}

type recordReq struct {
	region
	Dir       string `json:"dir"`
	Ms        int    `json:"ms"`
	MaxFrames int    `json:"max_frames"`
	Pids      string `json:"pids"`
}

type frame struct {
	T       int64    `json:"t"`
	Hash    uint64   `json:"hash"`
	Changed bool     `json:"changed"`
	File    string   `json:"file,omitempty"`
	Cursor  point    `json:"cursor"`
	Windows []Window `json:"windows"`
}

type recordResp struct {
	Region   region  `json:"region"`
	Frames   int     `json:"frames"`
	Distinct int     `json:"distinct"`
	Saved    int     `json:"saved"`
	Timeline []frame `json:"timeline"`
}

func (a *agent) handleRecord(w http.ResponseWriter, r *http.Request) {
	var req recordReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	dir, err := a.checkPath(req.Dir)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if req.Ms <= 0 || req.Ms > 120000 {
		req.Ms = 3000
	}
	if req.MaxFrames <= 0 {
		req.MaxFrames = 300
	}
	filter := a.pidSet(req.Pids)
	var resp recordResp
	err = a.onDesk(func(d *inputDesk) error {
		reg := a.region(req.region)
		resp.Region = reg
		g, err := newGrabber(int(reg.W), int(reg.H))
		if err != nil {
			return err
		}
		defer g.close()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		start := time.Now()
		deadline := start.Add(time.Duration(req.Ms) * time.Millisecond)
		var prev uint64
		seen := map[uint64]bool{}
		for time.Now().Before(deadline) {
			if err := g.grab(reg.X, reg.Y); err != nil {
				return err
			}
			h := fnv.New64a()
			_, _ = h.Write(g.pixels())
			sum := h.Sum64()
			p, _ := cursor()
			f := frame{T: time.Since(start).Milliseconds(), Hash: sum, Changed: resp.Frames == 0 || sum != prev, Cursor: p, Windows: desktopWindows(d.handle, filter)}
			if f.Changed && resp.Saved < req.MaxFrames {
				name := fmt.Sprintf("f%05d_%06dms.png", resp.Frames, f.T)
				if err := savePNG(filepath.Join(dir, name), g); err != nil {
					return err
				}
				f.File = name
				resp.Saved++
			}
			if !seen[sum] {
				seen[sum] = true
				resp.Distinct++
			}
			prev = sum
			resp.Timeline = append(resp.Timeline, f)
			resp.Frames++
		}
		return nil
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if raw, err := json.Marshal(resp); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "timeline.json"), raw, 0o644)
	}
	writeJSON(w, http.StatusOK, resp)
}

type spawnReq struct {
	AsPid   uint32            `json:"as_pid"`
	S4UUser string            `json:"s4u_user"`
	Limited bool              `json:"limited"`
	Exe     string            `json:"exe"`
	Args    []string          `json:"args"`
	Dir     string            `json:"dir"`
	Env     map[string]string `json:"env"`
	Out     string            `json:"out"`
}

func (a *agent) handleSpawn(w http.ResponseWriter, r *http.Request) {
	var req spawnReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	exe, err := a.program(req.Exe, req.Args)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	cmd := exec.Command(exe, req.Args...)
	cmd.Dir = filepath.Dir(exe)
	if req.Dir != "" {
		if cmd.Dir, err = a.checkPath(req.Dir); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	env := os.Environ()
	if req.AsPid != 0 {
		tok, sid, err := userTokenFromPid(req.AsPid, consoleSession(), req.Limited)
		if req.S4UUser != "" {
			tok.Close()
			tok, sid, err = s4uSessionToken(req.S4UUser, ".", consoleSession(), req.Limited)
		}
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		defer tok.Close()
		if err := a.allow(sid); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		if userEnv, err := tok.Environ(false); err == nil {
			env = userEnv
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(tok)}
	}
	for k, v := range req.Env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	if req.Out != "" {
		outPath, err := a.checkPath(req.Out)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
		f, err := os.Create(outPath)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		cmd.Stdout, cmd.Stderr = f, f
		defer func() { _ = f.Close() }()
	}
	if err := cmd.Start(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	a.mu.Lock()
	a.children[cmd.Process.Pid] = cmd
	a.mu.Unlock()
	pid := cmd.Process.Pid
	go func() {
		err := cmd.Wait()
		a.mu.Lock()
		delete(a.children, pid)
		a.mu.Unlock()
		a.log.Printf("child %d exited: %v", pid, err)
	}()
	a.log.Printf("spawned %s pid %d", exe, cmd.Process.Pid)
	writeJSON(w, http.StatusOK, map[string]int{"pid": cmd.Process.Pid})
}

type killReq struct {
	Pid int `json:"pid"`
}

func killTree(pid int) error {
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

func (a *agent) handleKill(w http.ResponseWriter, r *http.Request) {
	var req killReq
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if req.Pid != 0 && !a.isTest(uint32(req.Pid)) {
		fail(w, http.StatusBadRequest, fmt.Errorf("pid %d was not spawned by the agent", req.Pid))
		return
	}
	if req.Pid == 0 {
		a.killAll()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	err := killTree(req.Pid)
	writeJSON(w, http.StatusOK, map[string]any{"ok": err == nil, "error": errString(err)})
}

func (a *agent) killAll() {
	a.mu.Lock()
	pids := make([]int, 0, len(a.children))
	for pid := range a.children {
		pids = append(pids, pid)
	}
	a.mu.Unlock()
	for _, pid := range a.testProcesses() {
		pids = append(pids, int(pid))
	}
	for _, pid := range pids {
		_ = killTree(pid)
	}
}

func (a *agent) allow(sid *windows.SID) error {
	key := sid.String()
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.grants["winsta|"+key]; ok {
		return nil
	}
	ws, err := grantAccess("winsta", "WinSta0", sid, winstaAll)
	if err != nil {
		return err
	}
	desk, err := grantAccess("desktop", a.desktop, sid, desktopAll|readControl)
	if err != nil {
		_ = ws.revoke()
		return err
	}
	bno := fmt.Sprintf(`\Sessions\%d\BaseNamedObjects`, consoleSession())
	dir, err := grantAccess("directory", bno, sid, directoryAll)
	if err != nil {
		_ = ws.revoke()
		_ = desk.revoke()
		return err
	}
	a.grants["winsta|"+key] = ws
	a.grants["desktop|"+key] = desk
	a.grants["bno|"+key] = dir
	a.log.Printf("granted %s access to WinSta0, %s and %s", key, a.desktop, bno)
	return nil
}

func (a *agent) revokeAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, g := range a.grants {
		if err := g.revoke(); err != nil {
			a.log.Printf("revoke %s: %v", k, err)
		} else {
			a.log.Printf("revoked %s", k)
		}
		delete(a.grants, k)
	}
}
