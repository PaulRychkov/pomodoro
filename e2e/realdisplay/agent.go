//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Agent struct {
	base  string
	token string
	http  *http.Client
}

func NewAgent(addr, tokenFile string) (*Agent, error) {
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		return nil, fmt.Errorf("agent token: %w", err)
	}
	return &Agent{base: "http://" + addr, token: strings.TrimSpace(string(raw)), http: &http.Client{Timeout: 200 * time.Second}}, nil
}

func (a *Agent) do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("X-Agent-Token", a.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("agent %s: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("agent %s: %d %s", path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

type Monitor struct {
	X, Y, W, H int32
	Scale      float64 `json:"scale"`
}

type AgentInfo struct {
	Pid          int       `json:"pid"`
	InputDesktop string    `json:"input_desktop"`
	Monitors     []Monitor `json:"monitors"`
	Cursor       Point     `json:"cursor"`
	Foreground   Window    `json:"foreground"`
}

type Point struct {
	X int32 `json:"X"`
	Y int32 `json:"Y"`
}

type Window struct {
	Hwnd       string `json:"hwnd"`
	Pid        uint32 `json:"pid"`
	Class      string `json:"class"`
	Title      string `json:"title"`
	X          int32  `json:"x"`
	Y          int32  `json:"y"`
	W          int32  `json:"w"`
	H          int32  `json:"h"`
	Visible    bool   `json:"visible"`
	Iconic     bool   `json:"iconic"`
	Topmost    bool   `json:"topmost"`
	Layered    bool   `json:"layered"`
	NoActivate bool   `json:"noactivate"`
	Z          int    `json:"z"`
}

func (w Window) Rect() Rect { return Rect{X: w.X, Y: w.Y, W: w.W, H: w.H} }

func (w Window) Bottom() int32 { return w.Y + w.H }

type Rect struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
	W int32 `json:"w"`
	H int32 `json:"h"`
}

func (r Rect) CX() int32 { return r.X + r.W/2 }
func (r Rect) CY() int32 { return r.Y + r.H/2 }
func (r Rect) Bottom() int32 {
	return r.Y + r.H
}
func (r Rect) Right() int32 { return r.X + r.W }
func (r Rect) String() string {
	return fmt.Sprintf("(%d,%d %dx%d)", r.X, r.Y, r.W, r.H)
}
func (r Rect) Contains(x, y int32) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (a *Agent) Info() (AgentInfo, error) {
	var out AgentInfo
	return out, a.do(http.MethodGet, "/info", nil, &out)
}

func (a *Agent) Windows(pid string) ([]Window, error) {
	var out []Window
	return out, a.do(http.MethodGet, "/windows?pid="+pid, nil, &out)
}

func (a *Agent) Move(x, y int32, steps, ms int) error {
	return a.do(http.MethodPost, "/move", map[string]any{"x": x, "y": y, "steps": steps, "ms": ms}, nil)
}

func (a *Agent) Click(x, y int32, count int) error {
	return a.do(http.MethodPost, "/click", map[string]any{"x": x, "y": y, "count": count, "steps": 4, "ms": 60}, nil)
}

func (a *Agent) Wheel(x, y, delta int32) error {
	return a.do(http.MethodPost, "/wheel", map[string]any{"x": x, "y": y, "delta": delta}, nil)
}

func (a *Agent) Drag(x1, y1, x2, y2 int32, holdMs int) error {
	return a.do(http.MethodPost, "/drag", map[string]any{"x1": x1, "y1": y1, "x2": x2, "y2": y2, "steps": 12, "ms": 300, "hold": holdMs}, nil)
}

type DragPoint struct {
	T  float64 `json:"t"`
	CX int32   `json:"cx"`
	CY int32   `json:"cy"`
	X  int32   `json:"x"`
	Y  int32   `json:"y"`
}

func (a *Agent) SlowDrag(x1, y1, x2, y2 int32, ms int) ([]DragPoint, error) {
	var out struct {
		Trail []DragPoint `json:"trail"`
	}
	err := a.do(http.MethodPost, "/drag", map[string]any{"x1": x1, "y1": y1, "x2": x2, "y2": y2, "steps": ms / 8, "ms": ms, "hold": 80}, &out)
	return out.Trail, err
}

func (a *Agent) Keys(vk ...uint16) error {
	return a.do(http.MethodPost, "/key", map[string]any{"vk": vk}, nil)
}

func (a *Agent) Chord(vk ...uint16) error {
	return a.do(http.MethodPost, "/key", map[string]any{"vk": vk, "chord": true}, nil)
}

func (a *Agent) Capture(r Rect, path string) error {
	return a.do(http.MethodPost, "/capture", map[string]any{"x": r.X, "y": r.Y, "w": r.W, "h": r.H, "path": path}, nil)
}

type SpawnReq struct {
	AsPid   int               `json:"as_pid"`
	S4UUser string            `json:"s4u_user"`
	Exe     string            `json:"exe"`
	Args    []string          `json:"args"`
	Dir     string            `json:"dir,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Out     string            `json:"out,omitempty"`
}

func (a *Agent) Spawn(req SpawnReq) (int, error) {
	var out struct {
		Pid int `json:"pid"`
	}
	err := a.do(http.MethodPost, "/spawn", req, &out)
	return out.Pid, err
}

func (a *Agent) Kill(pid int) error {
	return a.do(http.MethodPost, "/kill", map[string]any{"pid": pid}, nil)
}

func (a *Agent) Thread(pid int, class string, resume bool) error {
	return a.do(http.MethodPost, "/thread", map[string]any{"pid": pid, "class": class, "resume": resume}, nil)
}

func (a *Agent) Post(pid int, class string, msg uint32, wparam, lparam uint64) error {
	return a.do(http.MethodPost, "/post", map[string]any{"pid": pid, "class": class, "msg": msg, "wparam": wparam, "lparam": lparam}, nil)
}

func (a *Agent) Topmost(pid int) error {
	return a.do(http.MethodPost, "/topmost", map[string]any{"pid": pid}, nil)
}

func (a *Agent) Suspend(pid int, resume bool) error {
	return a.do(http.MethodPost, "/suspend", map[string]any{"pid": pid, "resume": resume}, nil)
}

type TestProcess struct {
	Pid  int    `json:"pid"`
	Path string `json:"path"`
}

func (a *Agent) Processes() ([]TestProcess, error) {
	var out []TestProcess
	return out, a.do(http.MethodGet, "/processes", nil, &out)
}

type MoveStep struct {
	X  int32 `json:"x"`
	Y  int32 `json:"y"`
	At int   `json:"at"`
}

type ObserveReq struct {
	X       int32      `json:"x"`
	Y       int32      `json:"y"`
	W       int32      `json:"w"`
	H       int32      `json:"h"`
	Ms      int        `json:"ms"`
	Pids    string     `json:"pids"`
	Moves   []MoveStep `json:"moves"`
	Dir     string     `json:"dir,omitempty"`
	Save    int        `json:"save"`
	Blue    *Rect      `json:"blue,omitempty"`
	Light   *Rect      `json:"light,omitempty"`
	FrameMs int        `json:"frame_ms"`
}

type BlueBox struct {
	X0 int32 `json:"x0"`
	Y0 int32 `json:"y0"`
	X1 int32 `json:"x1"`
	Y1 int32 `json:"y1"`
	N  int   `json:"n"`
}

type ObsFrame struct {
	T     float64  `json:"t"`
	Hash  uint64   `json:"hash"`
	Blue  *BlueBox `json:"blue"`
	Light int      `json:"light"`
	File  string   `json:"file"`
}

type ObsRect struct {
	T       float64 `json:"t"`
	Hwnd    string  `json:"hwnd"`
	Pid     uint32  `json:"pid"`
	X       int32   `json:"x"`
	Y       int32   `json:"y"`
	W       int32   `json:"w"`
	H       int32   `json:"h"`
	Visible bool    `json:"visible"`
	Topmost bool    `json:"topmost"`
}

type ObsMove struct {
	T float64 `json:"t"`
	X int32   `json:"x"`
	Y int32   `json:"y"`
}

type ObsForeground struct {
	T    float64 `json:"t"`
	Hwnd string  `json:"hwnd"`
	Pid  uint32  `json:"pid"`
}

type Observation struct {
	Frames     []ObsFrame      `json:"frames"`
	Rects      []ObsRect       `json:"rects"`
	Moves      []ObsMove       `json:"moves"`
	Foreground []ObsForeground `json:"foreground"`
	Saved      int             `json:"saved"`
	Error      string          `json:"error"`
}

func (a *Agent) Observe(req ObserveReq) (Observation, error) {
	var out Observation
	if err := a.do(http.MethodPost, "/observe", req, &out); err != nil {
		return out, err
	}
	if out.Error != "" {
		return out, fmt.Errorf("observe: %s", out.Error)
	}
	return out, nil
}
