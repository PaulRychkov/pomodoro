//go:build windows

package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	vkControl = 0x11
	vkHome    = 0x24
	vkRight   = 0x27
	vkDigit0  = 0x30
	vkSpace   = 0x20
)

func shortDay(focusSeconds int) func(Settings) {
	return func(s Settings) {
		now := time.Now()
		minute := now.Hour()*60 + now.Minute()
		start := max(0, minute-1)
		end := min(1440, start+45)
		if end-start < 30 {
			start = end - 30
		}
		s["day_start_minutes"] = start
		s["day_end_minutes"] = end
		s["focus_duration_seconds"] = focusSeconds
		s["short_break_seconds"] = 60
		s["long_break_seconds"] = 120
	}
}

func withActivity(track, autoFocus, autoBreak bool) func(Settings) {
	return func(s Settings) {
		a := sub(s, "activity")
		a["track"] = track
		a["auto_focus"] = autoFocus
		a["auto_break"] = autoBreak
		a["browser_history"] = false
	}
}

func combine(fs ...func(Settings)) func(Settings) {
	return func(s Settings) {
		for _, f := range fs {
			if f != nil {
				f(s)
			}
		}
	}
}

func (b *Bench) overlayFrame(size int) Rect {
	w := b.px(float64(max(size, 240)))
	h := b.px(float64(size + 6 + 520))
	x := b.Screen.X + (b.Screen.W-w)/2
	y := b.Screen.Y - int32(math.Round(float64(b.px(float64(size)))*overlayTopCut))
	return Rect{X: x, Y: y, W: w, H: h}
}

func (b *Bench) circleCentre(size int) (int32, int32) {
	c := b.OverlayRect(size)
	return c.CX(), max(b.Screen.Y+10, (b.Screen.Y+c.Bottom())/2)
}

func (a *App) ToMain() {
	t := a.t
	x, y := t.b.circleCentre(a.overlaySize())
	if err := t.b.Agent.Click(x, y, 2); err != nil {
		t.Fatalf("double click on the circle: %v", err)
	}
	a.WaitMode("main", 8*time.Second)
	t.Eventually(5*time.Second, "main window geometry", func() (bool, string) {
		w, ok := a.Window()
		return ok && w.W >= t.b.px(600) && !w.Topmost, fmt.Sprintf("%+v", w)
	})
}

func (a *App) overlaySize() int {
	s, err := a.REST.Settings()
	if err != nil {
		return 180
	}
	if o, ok := s["overlay"].(map[string]any); ok {
		if v, ok := o["size"].(float64); ok && v > 0 {
			return int(v)
		}
	}
	return 180
}

func (a *App) InstallAudioProbe() {
	err := a.CDP.Eval(`(() => { window.__plays = window.__plays || []; if (!window.__probe) { window.__probe = true;
		HTMLMediaElement.prototype.play = function () { window.__plays.push(String(this.src || "")); return Promise.resolve(); }; } return true; })()`, nil)
	if err != nil {
		a.t.Errorf("audio probe: %v", err)
	}
}

func (a *App) Plays() []string {
	var out []string
	if err := a.CDP.Eval(`window.__plays || []`, &out); err != nil {
		a.t.Logf("plays: %v", err)
	}
	return out
}

func (a *App) Reveal(selector string) {
	_ = a.CDP.Eval(`(() => { const e = document.querySelector(`+jsString(selector)+`); if (e) e.scrollIntoView({block: "center", inline: "center"}); return !!e; })()`, nil)
	time.Sleep(150 * time.Millisecond)
}

func (a *App) TypeText(text string) {
	var keys []uint16
	for _, r := range strings.ToUpper(text) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			keys = append(keys, uint16(r))
		case r == ' ':
			keys = append(keys, vkSpace)
		}
	}
	if err := a.t.b.Agent.Keys(keys...); err != nil {
		a.t.Fatalf("type %q: %v", text, err)
	}
}

func (a *App) SelectAll() {
	if err := a.t.b.Agent.Chord(vkControl, vkA); err != nil {
		a.t.Fatalf("select all: %v", err)
	}
}

func (a *App) Attr(id, name string) string {
	v, err := a.CDP.Attr(tid(id), name)
	if err != nil {
		a.t.Logf("attr %s.%s: %v", id, name, err)
	}
	return v
}

func (a *App) SettingsBecome(what string, cond func(Settings) bool) {
	a.t.Eventually(3*time.Second, what+" saved", func() (bool, string) {
		s, err := a.REST.Settings()
		if err != nil {
			return false, err.Error()
		}
		return cond(s), fmt.Sprintf("%v %s", s, a.Text("settings-error"))
	})
}

func withPlaque(on bool) func(Settings) {
	return func(s Settings) { sub(s, "activity")["plaque"] = on }
}

func (a *App) Sessions() []Session {
	list, err := a.REST.SessionsToday()
	if err != nil {
		a.t.Fatalf("sessions: %v", err)
	}
	return list
}

func (a *App) SessionByID(id string) (Session, bool) {
	for _, s := range a.Sessions() {
		if s.ID == id {
			return s, true
		}
	}
	return Session{}, false
}

func (a *App) Kill() {
	if err := a.t.b.Agent.Kill(a.Pid); err != nil {
		a.t.Logf("kill app: %v", err)
	}
	if a.CDP != nil {
		a.CDP.Close()
		a.CDP = nil
	}
	a.t.Eventually(15*time.Second, "app gone", func() (bool, string) {
		return !a.REST.Healthy(), ""
	})
}

func (t *T) Foreground() Window {
	info, err := t.b.Agent.Info()
	if err != nil {
		t.Logf("info: %v", err)
		return Window{}
	}
	return info.Foreground
}

func (t *T) StaysOverlay(app *App, d time.Duration, what string) bool {
	return t.Holds(d, "only the overlay "+what, func() (bool, string) {
		w, ok := app.Window()
		mode := app.Mode()
		return mode == "overlay" && ok && w.Visible && w.Topmost && w.W < t.b.px(600), fmt.Sprintf("mode %s window %+v", mode, w)
	})
}

func (t *T) KeepsForeground(pid int, d time.Duration, what string) bool {
	return t.Holds(d, what, func() (bool, string) {
		fg := t.Foreground()
		return int(fg.Pid) == pid, fmt.Sprintf("foreground is pid %d %q (%s)", fg.Pid, fg.Title, fg.Class)
	})
}

func (t *T) BlueIn(r Rect, pid int) BlueBox {
	full := Rect{X: 0, Y: 0, W: r.W, H: r.H}
	obs, err := t.b.Agent.Observe(ObserveReq{X: r.X, Y: r.Y, W: r.W, H: r.H, Ms: 80, Pids: strconv.Itoa(pid), Blue: &full})
	if err != nil || len(obs.Frames) == 0 || obs.Frames[len(obs.Frames)-1].Blue == nil {
		return BlueBox{}
	}
	box := *obs.Frames[len(obs.Frames)-1].Blue
	box.X0 += r.X
	box.X1 += r.X
	box.Y0 += r.Y
	box.Y1 += r.Y
	return box
}

func (t *T) Grab(r Rect, name string) *image.RGBA {
	path := filepath.Join(t.dir, "grab-"+name+".png")
	if err := t.b.Agent.Capture(r, path); err != nil {
		t.Errorf("capture %s: %v", name, err)
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		t.Errorf("open capture %s: %v", name, err)
		return nil
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Errorf("decode capture %s: %v", name, err)
		return nil
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

func countPixels(img *image.RGBA, keep func(r, g, b uint8) bool) int {
	if img == nil {
		return 0
	}
	n := 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if keep(img.Pix[i], img.Pix[i+1], img.Pix[i+2]) {
			n++
		}
	}
	return n
}

func meanRGB(img *image.RGBA) (float64, float64, float64) {
	if img == nil || len(img.Pix) == 0 {
		return 0, 0, 0
	}
	var r, g, b float64
	n := 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		r += float64(img.Pix[i])
		g += float64(img.Pix[i+1])
		b += float64(img.Pix[i+2])
		n++
	}
	return r / float64(n), g / float64(n), b / float64(n)
}

func dark(r, g, b uint8) bool { return r < 90 && g < 90 && b < 110 }

func (t *T) ExpectOverlayFrame(app *App, size int) {
	want := t.b.overlayFrame(size)
	t.Eventually(8*time.Second, "overlay window frame", func() (bool, string) {
		w, ok := app.Window()
		ok = ok && w.Visible && !w.Iconic && w.Topmost && abs32(w.X-want.X) <= 2 && abs32(w.Y-want.Y) <= 2 && abs32(w.W-want.W) <= 2 && abs32(w.H-want.H) <= 2
		return ok, fmt.Sprintf("window %+v, want %v topmost", w, want)
	})
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (t *T) StartedFocus(app *App, label string) State {
	st, err := app.REST.StartFocus(label)
	if err != nil {
		t.Fatalf("start focus: %v", err)
	}
	app.WaitMode("overlay", 10*time.Second)
	return st
}

func (t *T) Elapsed(st State) int { return st.PlannedSeconds - st.RemainingSeconds }

func (t *T) WaitElapsed(app *App, seconds int) State {
	return app.WaitState(time.Duration(seconds+20)*time.Second, fmt.Sprintf("%ds of focus", seconds), func(s State) bool {
		return s.Phase == "focus" && s.PlannedSeconds-s.RemainingSeconds >= seconds
	})
}

func (t *T) FindApp(exclude int) int {
	var pid int
	t.Eventually(60*time.Second, "restarted app process with a window", func() (bool, string) {
		procs, err := t.b.Agent.Processes()
		if err != nil {
			return false, err.Error()
		}
		var seen []string
		for _, p := range procs {
			if p.Pid == exclude || !strings.HasSuffix(strings.ToLower(p.Path), "pomodoro-real.exe") {
				continue
			}
			seen = append(seen, strconv.Itoa(p.Pid))
			list, err := t.b.Agent.Windows(strconv.Itoa(p.Pid))
			if err != nil {
				continue
			}
			for _, w := range list {
				if w.Class == mainClass && w.Visible {
					pid = p.Pid
					return true, ""
				}
			}
		}
		return false, "candidates " + strings.Join(seen, ",")
	})
	return pid
}

func (a *App) Adopt(pid int) {
	a.Pid = pid
	if a.CDP != nil {
		a.CDP.Close()
		a.CDP = nil
	}
	a.t.Eventually(60*time.Second, "REST of the new process", func() (bool, string) {
		_, err := a.REST.State()
		return err == nil, fmt.Sprint(err)
	})
	a.connectCDP()
}

func (a *App) LogHas(sub string) bool { return strings.Contains(a.Log(), sub) }
