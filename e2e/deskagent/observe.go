//go:build windows

package main

import (
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

type moveStep struct {
	X  int32 `json:"x"`
	Y  int32 `json:"y"`
	At int   `json:"at"`
}

type observeReq struct {
	region
	Ms      int        `json:"ms"`
	Pids    string     `json:"pids"`
	Moves   []moveStep `json:"moves"`
	Dir     string     `json:"dir"`
	Save    int        `json:"save"`
	Blue    *region    `json:"blue"`
	Light   *region    `json:"light"`
	FrameMs int        `json:"frame_ms"`
}

type blueBox struct {
	X0 int32 `json:"x0"`
	Y0 int32 `json:"y0"`
	X1 int32 `json:"x1"`
	Y1 int32 `json:"y1"`
	N  int   `json:"n"`
}

type obsFrame struct {
	T     float64  `json:"t"`
	Hash  uint64   `json:"hash"`
	Blue  *blueBox `json:"blue,omitempty"`
	Light int      `json:"light"`
	File  string   `json:"file,omitempty"`
}

type obsRect struct {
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

type obsMove struct {
	T float64 `json:"t"`
	X int32   `json:"x"`
	Y int32   `json:"y"`
}

type obsForeground struct {
	T    float64 `json:"t"`
	Hwnd string  `json:"hwnd"`
	Pid  uint32  `json:"pid"`
}

type observeResp struct {
	Region     region          `json:"region"`
	Frames     []obsFrame      `json:"frames"`
	Rects      []obsRect       `json:"rects"`
	Moves      []obsMove       `json:"moves"`
	Foreground []obsForeground `json:"foreground"`
	Saved      int             `json:"saved"`
	Error      string          `json:"error,omitempty"`
}

type keptFrame struct {
	name string
	pix  []byte
}

func sinceMs(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000
}

func onInputDesktop(fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		desk := &inputDesk{}
		if err := attachInputDesktop(desk); err != nil {
			done <- err
			return
		}
		done <- fn()
	}()
	return <-done
}

func isCircleBlue(b, g, r byte) bool {
	return int(b) >= int(r)+30 && int(g) >= int(r)+15
}

func blueBounds(pix []byte, stride int, area region) *blueBox {
	box := &blueBox{X0: 1 << 30, Y0: 1 << 30, X1: -1, Y1: -1}
	for y := area.Y; y < area.Y+area.H; y++ {
		row := int(y) * stride
		for x := area.X; x < area.X+area.W; x++ {
			i := row + int(x)*4
			if i+2 >= len(pix) {
				continue
			}
			if isCircleBlue(pix[i], pix[i+1], pix[i+2]) {
				box.N++
				box.X0 = min(box.X0, x)
				box.Y0 = min(box.Y0, y)
				box.X1 = max(box.X1, x)
				box.Y1 = max(box.Y1, y)
			}
		}
	}
	if box.N == 0 {
		return &blueBox{}
	}
	return box
}

func lightPixels(pix []byte, stride int, area region) int {
	n := 0
	for y := area.Y; y < area.Y+area.H; y++ {
		row := int(y) * stride
		for x := area.X; x < area.X+area.W; x++ {
			i := row + int(x)*4
			if i+2 < len(pix) && pix[i] >= 200 && pix[i+1] >= 200 && pix[i+2] >= 200 {
				n++
			}
		}
	}
	return n
}

func clampArea(area region, w, h int32) region {
	x0, y0 := max(area.X, 0), max(area.Y, 0)
	x1, y1 := min(area.X+area.W, w), min(area.Y+area.H, h)
	if x1 <= x0 || y1 <= y0 {
		return region{}
	}
	return region{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func (a *agent) watchedWindows(filter map[uint32]bool) []Window {
	var list []Window
	_ = onInputDesktop(func() error {
		desk := currentThreadDesktop()
		list = desktopWindows(desk, filter)
		return nil
	})
	return list
}

func (a *agent) observe(req observeReq, dir string) observeResp {
	resp := observeResp{}
	filter := a.pidSet(req.Pids)
	start := time.Now()
	deadline := start.Add(time.Duration(req.Ms) * time.Millisecond)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var errs []error
	addErr := func(err error) {
		mu.Lock()
		errs = append(errs, err)
		mu.Unlock()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		err := onInputDesktop(func() error {
			last := map[uintptr]obsRect{}
			var lastFg uintptr
			first := true
			var hwnds []uintptr
			resolvedAt := time.Time{}
			for time.Now().Before(deadline) {
				if time.Since(resolvedAt) > 100*time.Millisecond {
					hwnds = hwnds[:0]
					for _, w := range desktopWindows(currentThreadDesktop(), filter) {
						hwnds = append(hwnds, w.hwnd)
					}
					resolvedAt = time.Now()
				}
				t := sinceMs(start)
				for _, h := range hwnds {
					w := describeFast(h)
					r := obsRect{T: t, Hwnd: w.Hwnd, Pid: w.Pid, X: w.X, Y: w.Y, W: w.W, H: w.H, Visible: w.Visible, Topmost: w.Topmost}
					prev, ok := last[h]
					if !ok || prev.X != r.X || prev.Y != r.Y || prev.W != r.W || prev.H != r.H || prev.Visible != r.Visible || prev.Topmost != r.Topmost {
						last[h] = r
						mu.Lock()
						resp.Rects = append(resp.Rects, r)
						mu.Unlock()
					}
				}
				fg := foreground()
				if first || fg != lastFg {
					first = false
					lastFg = fg
					mu.Lock()
					resp.Foreground = append(resp.Foreground, obsForeground{T: t, Hwnd: fmt.Sprintf("0x%X", fg), Pid: windowPid(fg)})
					mu.Unlock()
				}
				time.Sleep(time.Millisecond)
			}
			return nil
		})
		if err != nil {
			addErr(err)
		}
	}()

	if len(req.Moves) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := onInputDesktop(func() error {
				for _, m := range req.Moves {
					at := start.Add(time.Duration(m.At) * time.Millisecond)
					if d := time.Until(at); d > 0 {
						time.Sleep(d)
					}
					if err := sendMouse(m.X, m.Y, 0, 0); err != nil {
						if serr := setCursor(m.X, m.Y); serr != nil {
							return serr
						}
					}
					mu.Lock()
					resp.Moves = append(resp.Moves, obsMove{T: sinceMs(start), X: m.X, Y: m.Y})
					mu.Unlock()
				}
				return nil
			})
			if err != nil {
				addErr(err)
			}
		}()
	}

	reg := req.region
	var kept []keptFrame
	if reg.W > 0 && reg.H > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := onInputDesktop(func() error {
				g, err := newGrabber(int(reg.W), int(reg.H))
				if err != nil {
					return err
				}
				defer g.close()
				var area, light region
				if req.Blue != nil {
					area = clampArea(*req.Blue, reg.W, reg.H)
				}
				if req.Light != nil {
					light = clampArea(*req.Light, reg.W, reg.H)
				}
				seen := map[uint64]bool{}
				var prev uint64
				n := 0
				for time.Now().Before(deadline) {
					t := sinceMs(start)
					if err := g.grab(reg.X, reg.Y); err != nil {
						return err
					}
					pix := g.pixels()
					h := fnv.New64a()
					_, _ = h.Write(pix)
					sum := h.Sum64()
					f := obsFrame{T: t, Hash: sum}
					if area.W > 0 {
						f.Blue = blueBounds(pix, int(reg.W)*4, area)
					}
					if light.W > 0 {
						f.Light = lightPixels(pix, int(reg.W)*4, light)
					}
					if (n == 0 || sum != prev) && !seen[sum] && len(kept) < req.Save {
						seen[sum] = true
						name := fmt.Sprintf("o%05d_%08.1fms.png", n, t)
						kept = append(kept, keptFrame{name: name, pix: append([]byte(nil), pix...)})
						f.File = name
					}
					prev = sum
					n++
					mu.Lock()
					resp.Frames = append(resp.Frames, f)
					mu.Unlock()
					if req.FrameMs > 0 {
						time.Sleep(time.Duration(req.FrameMs) * time.Millisecond)
					}
				}
				return nil
			})
			if err != nil {
				addErr(err)
			}
		}()
	}
	wg.Wait()
	resp.Region = reg
	if len(kept) > 0 {
		_ = os.MkdirAll(dir, 0o755)
		for _, k := range kept {
			if err := writeBGRA(filepath.Join(dir, k.name), k.pix, int(reg.W), int(reg.H)); err != nil {
				addErr(err)
				break
			}
			resp.Saved++
		}
	}
	if len(errs) > 0 {
		resp.Error = fmt.Sprint(errs)
	}
	return resp
}

func writeBGRA(path string, src []byte, w, h int) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(src); i += 4 {
		img.Pix[i] = src[i+2]
		img.Pix[i+1] = src[i+1]
		img.Pix[i+2] = src[i]
		img.Pix[i+3] = 255
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
