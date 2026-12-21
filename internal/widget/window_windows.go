//go:build windows

package widget

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"go.uber.org/zap"
)

const (
	timerOpen = iota + 1
	timerClose
	timerWatch
)

const (
	openDwellMs     = 260
	closeDwellMs    = 340
	watchEveryMs    = 500
	dragStart       = 4
	hiddenTopShare  = 0.2
	restartDelay    = 2 * time.Second
	busyShift       = 48
	busyClock       = 1<<busyShift - 1
	handlerBacklog  = 32
	windowStyleBase = wsExLayered | wsExTopmost | wsExToolWindow | wsExNoActivate
)

type Window struct {
	log      *zap.Logger
	handlers Handlers
	calls    chan func()
	hwnd     atomic.Uintptr
	closed   atomic.Bool
	epoch    time.Time
	busy     atomic.Uint64

	mu      sync.Mutex
	want    View
	spots   Spots
	shown   Snapshot
	shownAt Point
	anchor  Point

	renderMu   sync.Mutex
	job        frameJob
	jobWaiting bool
	done       frame
	doneReady  bool
	wake       chan struct{}
}

type frameJob struct {
	view   View
	state  Interaction
	room   Room
	scale  float64
	anchor Point
}

type frame struct {
	job   frameJob
	scene Scene
	shown Snapshot
}

type press struct {
	down    bool
	target  Element
	at      Point
	from    Point
	dragged bool
}

type panel struct {
	owner   *Window
	hwnd    uintptr
	fonts   *Fonts
	view    View
	state   Interaction
	scene   Scene
	anchor  Point
	screen  Box
	scale   float64
	inside  bool
	press   press
	visible bool
	depth   int
	cursor  uintptr
	arrow   uintptr
	hand    uintptr
	move    uintptr
}

func New(log *zap.Logger, spots Spots, handlers Handlers) *Window {
	return &Window{log: log, spots: spots, handlers: handlers, calls: make(chan func(), handlerBacklog), wake: make(chan struct{}, 1), shown: Snapshot{Elements: []Spot{}}, epoch: time.Now()}
}

func (w *Window) Show(v View) {
	w.mu.Lock()
	same := reflect.DeepEqual(v, w.want)
	w.want = v
	w.mu.Unlock()
	if !same {
		w.post(wmRefresh)
	}
}

func (w *Window) Snapshot() Snapshot {
	w.mu.Lock()
	shown, dx, dy := w.shown, w.anchor.X-w.shownAt.X, w.anchor.Y-w.shownAt.Y
	w.mu.Unlock()
	if (dx == 0 && dy == 0) || shown.Mode == ModeHidden {
		return shown
	}
	out := shown
	out.Window.X, out.Window.Y = out.Window.X+dx, out.Window.Y+dy
	out.Elements = make([]Spot, len(shown.Elements))
	for i, e := range shown.Elements {
		e.X, e.Y = e.X+dx, e.Y+dy
		out.Elements[i] = e
	}
	return out
}

func (w *Window) request(job frameJob) {
	w.renderMu.Lock()
	w.job, w.jobWaiting = job, true
	w.renderMu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Window) render(fonts *Fonts) {
	for range w.wake {
		w.renderMu.Lock()
		job, waiting := w.job, w.jobWaiting
		w.jobWaiting = false
		w.renderMu.Unlock()
		if !waiting {
			continue
		}
		scene := Compose(job.view, job.state, job.room, job.scale, fonts)
		done := frame{job: job, scene: scene, shown: describe(job.view, job.state, scene, job.anchor, job.scale)}
		w.renderMu.Lock()
		w.done, w.doneReady = done, true
		w.renderMu.Unlock()
		w.post(wmFrame)
	}
}

func (w *Window) takeFrame() (frame, bool) {
	w.renderMu.Lock()
	defer w.renderMu.Unlock()
	done, ready := w.done, w.doneReady
	w.done, w.doneReady = frame{}, false
	return done, ready
}

func (w *Window) Responds(timeout time.Duration) bool {
	hwnd := w.hwnd.Load()
	if hwnd == 0 {
		return true
	}
	var result uintptr
	ok, _, _ := procSendMessageTimeout.Call(hwnd, wmNull, 0, 0, abortIfHung|errorOnExit, uintptr(timeout/time.Millisecond), uintptr(unsafe.Pointer(&result)))
	return ok != 0
}

func (w *Window) enter(message uint32) {
	w.busy.Store(uint64(message&0xFFFF)<<busyShift | uint64(time.Since(w.epoch).Milliseconds()+1)&busyClock)
}

func (w *Window) leave() { w.busy.Store(0) }

func (w *Window) Busy() (string, time.Duration) {
	v := w.busy.Load()
	if v == 0 {
		return "", 0
	}
	since := time.Duration(int64(v&busyClock)-1) * time.Millisecond
	return messageName(uint32(v >> busyShift)), time.Since(w.epoch) - since
}

func (w *Window) Close() {
	w.closed.Store(true)
	w.post(wmClose)
}

func (w *Window) post(message uintptr) {
	if hwnd := w.hwnd.Load(); hwnd != 0 {
		_, _, _ = procPostMessage.Call(hwnd, message, 0, 0)
	}
}

func (w *Window) call(f func()) {
	select {
	case w.calls <- f:
	default:
		w.log.Warn("очередь действий оверлея переполнена, действие пропущено")
	}
}

func (w *Window) Run() {
	go func() {
		for f := range w.calls {
			f()
		}
	}()
	go func() {
		fonts, err := LoadFonts(systemFonts())
		if err != nil {
			w.log.Warn("шрифты кадров оверлея", zap.Error(err))
		}
		w.render(fonts)
	}()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		for !w.closed.Load() {
			if err := w.live(); err != nil {
				w.log.Warn("окно оверлея", zap.Error(err))
			}
			if !w.closed.Load() {
				time.Sleep(restartDelay)
			}
		}
	}()
}

func (w *Window) live() error {
	if procSetThreadDpiAwareness.Find() == nil {
		_, _, _ = procSetThreadDpiAwareness.Call(perMonitorAwareV2)
	}
	fonts, err := LoadFonts(systemFonts())
	if err != nil {
		w.log.Warn("шрифты оверлея", zap.Error(err))
	}
	s := &panel{owner: w, fonts: fonts, scale: 1, arrow: loadCursor(cursorArrow), hand: loadCursor(cursorHand), move: loadCursor(cursorMove)}
	s.cursor = s.arrow
	class, err := syscall.UTF16PtrFromString(widgetClass)
	if err != nil {
		return err
	}
	instance, _, _ := procGetModuleHandle.Call(0)
	wc := windowClass{Style: csDoubleClicks, Proc: syscall.NewCallback(s.proc), Instance: instance, Cursor: s.arrow, Name: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if atom, _, callErr := procRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return errors.Join(errors.New("register the widget class"), callErr)
	}
	defer procUnregisterClass.Call(uintptr(unsafe.Pointer(class)), instance)
	hwnd, _, callErr := procCreateWindow.Call(windowStyleBase, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)),
		wsPopup, 0, 0, 1, 1, 0, 0, instance, 0)
	if hwnd == 0 {
		return errors.Join(errors.New("create the widget window"), callErr)
	}
	s.hwnd = hwnd
	w.hwnd.Store(hwnd)
	defer w.hwnd.Store(0)
	s.refresh()
	var m threadMessage
	for {
		got, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(got) <= 0 {
			return nil
		}
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

var messageNames = map[uint32]string{
	wmNull:           "null",
	wmDestroy:        "destroy",
	wmClose:          "close",
	wmSettingChange:  "setting-change",
	wmSetCursor:      "set-cursor",
	wmMouseActivate:  "mouse-activate",
	wmDisplayChange:  "display-change",
	wmTimer:          "timer",
	wmMouseMove:      "mouse-move",
	wmLeftDown:       "left-down",
	wmLeftUp:         "left-up",
	wmLeftDouble:     "left-double",
	wmCaptureChanged: "capture-changed",
	wmMouseLeave:     "mouse-leave",
	wmDpiChanged:     "dpi-changed",
	wmRefresh:        "refresh",
	wmFrame:          "frame",
}

func messageName(m uint32) string {
	if name, ok := messageNames[m]; ok {
		return name
	}
	return fmt.Sprintf("0x%04X", m)
}

func systemFonts() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		return filepath.Join(root, "Fonts")
	}
	return systemFontsFallback
}

func loadCursor(id uintptr) uintptr {
	c, _, _ := procLoadCursor.Call(0, id)
	return c
}

func (s *panel) proc(hwnd, message, wParam, lParam uintptr) uintptr {
	if s.depth == 0 {
		s.owner.enter(uint32(message))
	}
	s.depth++
	r := s.handle(hwnd, message, wParam, lParam)
	s.depth--
	if s.depth == 0 {
		s.owner.leave()
	}
	return r
}

func (s *panel) handle(hwnd, message, wParam, lParam uintptr) uintptr {
	if s.hwnd == 0 {
		s.hwnd = hwnd
	}
	switch uint32(message) {
	case wmRefresh:
		s.refresh()
		return 0
	case wmFrame:
		s.present()
		return 0
	case wmMouseActivate:
		return mouseActivateNone
	case wmSetCursor:
		_, _, _ = procSetCursor.Call(s.cursor)
		return 1
	case wmMouseMove:
		s.mouseMove()
		return 0
	case wmMouseLeave:
		s.mouseLeave()
		return 0
	case wmLeftDown, wmLeftDouble:
		s.mouseDown(uint32(message) == wmLeftDouble)
		return 0
	case wmLeftUp:
		s.mouseUp()
		return 0
	case wmCaptureChanged:
		s.press = press{}
		return 0
	case wmTimer:
		s.tick(wParam)
		return 0
	case wmDpiChanged, wmDisplayChange, wmSettingChange:
		s.replace()
		return 0
	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

func (s *panel) refresh() {
	s.owner.mu.Lock()
	next := s.owner.want
	s.owner.mu.Unlock()
	if next.Mode != s.view.Mode {
		s.setOpen(false)
		s.endPress()
		s.kill(timerOpen)
		s.kill(timerClose)
		s.state = Interaction{}
		s.inside = false
		s.view = next
		s.settle(s.home(next))
	} else if next.Pill.wider(s.view.Pill) && !s.press.down {
		s.view = next
		s.settle(s.home(next))
	}
	s.view = next
	s.draw()
}

func (s *panel) home(v View) Point {
	s.owner.mu.Lock()
	spots := s.owner.spots
	s.owner.mu.Unlock()
	type candidate struct {
		at   *Point
		mode Mode
	}
	order := []candidate{{spots.Circle, ModeCircle}}
	if v.Mode == ModePill {
		order = []candidate{{spots.Pill, ModePill}, {spots.Circle, ModeCircle}}
	}
	for _, c := range order {
		if c.at == nil {
			continue
		}
		_, scale, _ := screenAt(*c.at, monitorNearest)
		if _, _, ok := screenAt(Point{X: c.at.X, Y: c.at.Y + int32(math.Round(v.depth(c.mode)*scale/2))}, monitorNone); ok {
			return *c.at
		}
	}
	start := Point{}
	if s.owner.handlers.Home != nil {
		start = s.owner.handlers.Home()
	}
	box, scale, _ := screenAt(start, monitorNearest)
	top := box.Top
	if v.Mode == ModeCircle {
		top -= int32(math.Round(math.Round(v.depth(v.Mode)*scale) * hiddenTopShare))
	}
	return Point{X: box.Left + box.Width()/2, Y: top}
}

func (s *panel) settle(p Point) {
	middle := Point{X: p.X, Y: p.Y + int32(math.Round(s.view.depth(s.view.Mode)*s.scale/2))}
	box, scale, ok := screenAt(middle, monitorNearest)
	if !ok {
		return
	}
	s.screen, s.scale = box, scale
	if s.view.Mode == ModePill {
		body := Body(s.view, scale, s.fonts)
		p.X, p.Y = box.keep(int32(math.Round(body.W*scale)), int32(math.Round(body.H*scale)), p.X, p.Y)
	} else {
		half := int32(math.Round(s.view.depth(s.view.Mode) * scale / 2))
		p.X = max(box.Left, min(p.X, box.Right-1))
		p.Y = max(box.Top-half, min(p.Y, box.Bottom-half-1))
	}
	s.anchor = p
}

func (s *panel) replace() {
	if s.view.Mode == ModeHidden || s.press.dragged {
		return
	}
	s.settle(s.home(s.view))
	s.draw()
}

func (s *panel) draw() {
	s.owner.request(frameJob{view: s.view, state: s.state, room: s.screen.room(s.anchor, s.scale), scale: s.scale, anchor: s.anchor})
}

func (s *panel) present() {
	done, ready := s.owner.takeFrame()
	if !ready {
		return
	}
	s.scene = done.scene
	if s.scene.Image == nil {
		if s.visible {
			s.visible = false
			s.kill(timerWatch)
			_, _, _ = procShowWindow.Call(s.hwnd, swHide)
		}
		s.publish(done)
		return
	}
	if !s.paint(s.scene.Image) {
		s.owner.log.Warn("оверлей не нарисован", zap.String("mode", string(s.view.Mode)))
	}
	if !s.visible {
		s.visible = true
		_, _, _ = procSetTimer.Call(s.hwnd, timerWatch, watchEveryMs, 0)
		_, _, _ = procShowWindow.Call(s.hwnd, swShowNoActivate)
		s.raise()
	}
	s.publish(done)
}

func (s *panel) publish(done frame) {
	s.owner.mu.Lock()
	s.owner.shown, s.owner.shownAt, s.owner.anchor = done.shown, done.job.anchor, s.anchor
	s.owner.mu.Unlock()
}

func (s *panel) moved() {
	s.owner.mu.Lock()
	s.owner.anchor = s.anchor
	s.owner.mu.Unlock()
}

func (s *panel) corner() Point {
	return Point{X: s.anchor.X + s.scene.Origin.X, Y: s.anchor.Y + s.scene.Origin.Y}
}

func (s *panel) paint(img *image.RGBA) bool {
	size := img.Bounds()
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return false
	}
	defer procDeleteDC.Call(dc)
	info := bitmapInfo{Width: int32(size.Dx()), Height: -int32(size.Dy()), Planes: 1, BitCount: 32}
	info.Size = uint32(unsafe.Offsetof(info.Colors))
	var bits unsafe.Pointer
	bitmap, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&info)), dibRgbColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return false
	}
	defer procDeleteObject.Call(bitmap)
	swapRedAndBlue(unsafe.Slice((*byte)(bits), size.Dx()*size.Dy()*4), img)
	old, _, _ := procSelectObject.Call(dc, bitmap)
	defer procSelectObject.Call(dc, old)
	at, from := s.corner(), Point{}
	area := extent{CX: int32(size.Dx()), CY: int32(size.Dy())}
	blend := blendFunction{Alpha: 255, Format: acSrcAlpha}
	ok, _, _ := procUpdateLayered.Call(s.hwnd, 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&area)), dc,
		uintptr(unsafe.Pointer(&from)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	return ok != 0
}

func swapRedAndBlue(dst []byte, img *image.RGBA) {
	size := img.Bounds()
	for y := range size.Dy() {
		row := img.Pix[y*img.Stride : y*img.Stride+size.Dx()*4]
		out := dst[y*size.Dx()*4:]
		for i := 0; i < len(row); i += 4 {
			out[i], out[i+1], out[i+2], out[i+3] = row[i+2], row[i+1], row[i], row[i+3]
		}
	}
}

func (s *panel) raise() {
	_, _, _ = procSetWindowPos.Call(s.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpNoOwnerZOrder)
}

func (s *panel) kill(timer uintptr) { _, _, _ = procKillTimer.Call(s.hwnd, timer) }

func (s *panel) under(p Point) (Element, bool) {
	return s.scene.hit(float64(p.X-s.anchor.X)/s.scale, float64(p.Y-s.anchor.Y)/s.scale)
}

func (s *panel) overWidget(p Point) bool {
	x, y := float64(p.X-s.anchor.X)/s.scale, float64(p.Y-s.anchor.Y)/s.scale
	for _, e := range s.scene.Elements {
		if e.Rect.contains(x, y) {
			return true
		}
	}
	return false
}

func (s *panel) mouseMove() {
	p, ok := cursorAt()
	if !ok || s.view.Mode == ModeHidden {
		return
	}
	if s.press.down {
		s.drag(p)
		return
	}
	if !s.inside {
		s.inside = true
		event := trackEvent{Flags: trackLeave, Hwnd: s.hwnd}
		event.Size = uint32(unsafe.Sizeof(event))
		_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&event)))
		s.kill(timerClose)
		if !s.state.Open {
			_, _, _ = procSetTimer.Call(s.hwnd, timerOpen, openDwellMs, 0)
		}
	}
	s.point(p)
}

func (s *panel) point(p Point) {
	target, found := s.under(p)
	hover, cursor := "", s.arrow
	switch {
	case found && target.Action:
		hover, cursor = target.ID, s.hand
	case found && target.Drag:
		cursor = s.move
	}
	if cursor != s.cursor {
		s.cursor = cursor
		_, _, _ = procSetCursor.Call(cursor)
	}
	if hover != s.state.Hover {
		s.state.Hover = hover
		s.draw()
	}
}

func (s *panel) mouseLeave() {
	if !s.inside {
		return
	}
	s.inside = false
	s.kill(timerOpen)
	if s.state.Open {
		_, _, _ = procSetTimer.Call(s.hwnd, timerClose, closeDwellMs, 0)
	}
	if s.state.Hover != "" {
		s.state.Hover = ""
		s.draw()
	}
}

func (s *panel) mouseDown(double bool) {
	p, ok := cursorAt()
	if !ok {
		return
	}
	target, found := s.under(p)
	if !found {
		return
	}
	if double && target.ID == idCircle {
		s.endPress()
		s.owner.act(ActOpen)
		return
	}
	s.press = press{down: true, target: target, at: p, from: s.anchor}
	_, _, _ = procSetCapture.Call(s.hwnd)
}

func (s *panel) drag(p Point) {
	dx, dy := p.X-s.press.at.X, p.Y-s.press.at.Y
	if !s.press.dragged {
		if !s.press.target.Drag || max(dx, -dx, dy, -dy) < dragStart {
			return
		}
		s.press.dragged = true
		s.kill(timerOpen)
		s.setOpen(false)
	}
	s.anchor = Point{X: s.press.from.X + dx, Y: s.press.from.Y + dy}
	at := s.corner()
	_, _, _ = procSetWindowPos.Call(s.hwnd, 0, uintptr(int(at.X)), uintptr(int(at.Y)), 0, 0, swpNoSize|swpNoZOrder|swpNoOwnerZOrder|swpNoActivate)
	s.moved()
}

func (s *panel) mouseUp() {
	done := s.press
	if !done.down {
		return
	}
	s.endPress()
	if done.dragged {
		s.dropped()
		return
	}
	p, ok := cursorAt()
	if !ok {
		return
	}
	if target, found := s.under(p); found && target.Action && target.ID == done.target.ID {
		s.owner.act(target.ID)
	}
}

func (s *panel) dropped() {
	s.settle(s.anchor)
	s.draw()
	at, mode := s.anchor, s.view.Mode
	s.owner.mu.Lock()
	if mode == ModePill {
		s.owner.spots.Pill = &at
	} else {
		s.owner.spots.Circle = &at
	}
	s.owner.mu.Unlock()
	if moved := s.owner.handlers.Moved; moved != nil {
		s.owner.call(func() { moved(mode, at) })
	}
}

func (s *panel) endPress() {
	if s.press.down {
		s.press = press{}
		_, _, _ = procReleaseCapture.Call()
	}
}

func (w *Window) act(id string) {
	if w.handlers.Act != nil {
		w.call(func() { w.handlers.Act(id) })
	}
}

func (s *panel) setOpen(open bool) {
	if s.state.Open == open {
		return
	}
	s.state.Open = open
	s.draw()
	if told := s.owner.handlers.Open; told != nil {
		s.owner.call(func() { told(open) })
	}
}

func (s *panel) tick(timer uintptr) {
	switch timer {
	case timerOpen:
		s.kill(timerOpen)
		if s.inside && !s.press.down {
			s.setOpen(true)
		}
	case timerClose:
		s.kill(timerClose)
		if !s.inside {
			s.setOpen(false)
		}
	case timerWatch:
		s.watch()
	}
}

func (s *panel) watch() {
	if s.view.Mode == ModeHidden || s.press.down {
		return
	}
	if p, ok := cursorAt(); ok && s.inside && !s.overWidget(p) {
		s.mouseLeave()
	}
	body := s.scene.Body
	box := Box{Left: s.anchor.X + int32(body.X*s.scale), Top: s.anchor.Y + int32(body.Y*s.scale)}
	box.Right, box.Bottom = box.Left+int32(body.W*s.scale), box.Top+int32(body.H*s.scale)
	if coveredByTopmost(s.hwnd, box, s.screen) {
		s.raise()
	}
}
