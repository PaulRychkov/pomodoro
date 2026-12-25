package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"
)

const (
	hangFilesKept      = 12
	frontendErrorLimit = 4000
	windowQueueSize    = 64

	pageReloadsBeforeRestart = 1
)

type health struct {
	mu       sync.Mutex
	lastPong time.Time
	seq      int
}

func (h *health) pong(at time.Time) {
	h.mu.Lock()
	h.lastPong = at
	h.mu.Unlock()
}

func (h *health) refresh(at time.Time) {
	h.mu.Lock()
	if !h.lastPong.IsZero() {
		h.lastPong = at
	}
	h.mu.Unlock()
}

func (h *health) arm(at time.Time) {
	h.mu.Lock()
	if h.lastPong.IsZero() {
		h.lastPong = at
	}
	h.mu.Unlock()
}

func (h *health) last() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastPong
}

func (h *health) nextSeq() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	return h.seq
}

func (a *App) Pong(int) {
	a.health.pong(time.Now())
}

func (a *App) ReportFrontendError(message string) {
	if len(message) > frontendErrorLimit {
		message = message[:frontendErrorLimit]
	}
	a.log.Warn("ошибка интерфейса", zap.String("error", message))
}

func (a *App) window(op func()) {
	select {
	case a.winq <- op:
	default:
		a.log.Warn("очередь операций с окном переполнена, операция пропущена")
	}
}

func (a *App) runWindowOps() {
	for op := range a.winq {
		op()
	}
}

func (a *App) watchHealth(ctx context.Context) {
	policy := newHangPolicy()
	ticker := time.NewTicker(healthTick)
	defer ticker.Stop()
	last := time.Now()
	var lastPing time.Time
	stalled := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := time.Now()
		if now.Sub(last) > healthSleepGap {
			policy.reset()
			a.health.refresh(now)
		}
		last = now
		probe := a.probe()
		if !probe.mainKnown {
			continue
		}
		responsive := probe.own()
		if !responsive && probe.systemStalled() {
			if !stalled {
				stalled = true
				a.log.Warn("не отвечает вся система, а не только помидор: зависание не засчитано", append(probe.fields(), memoryFields()...)...)
			}
			policy.reset()
			a.health.refresh(time.Now())
			continue
		}
		if probe.main && !probe.overlay {
			busy, busyFor := a.widget.Busy()
			a.log.Warn("оверлей не отвечает", append(append(probe.fields(), overlayBusyFields(busy, busyFor)...), memoryFields()...)...)
			a.overlayBack.await(a.log, "оверлей", a.widget.Responds)
		}
		if !probe.main {
			a.mainBack.await(a.log, "главное окно", func(d time.Duration) bool {
				ok, _ := uiResponds(uint32(d / time.Millisecond))
				return ok
			})
		}
		if stalled && responsive {
			stalled = false
			a.log.Info("система снова отвечает", memoryFields()...)
		}
		now = time.Now()
		switch policy.ui(now, responsive) {
		case hangReport:
			a.log.Warn("окно приложения не отвечает", zap.Time("since", policy.hungSince))
			a.snapshotHang("ui")
		case hangRestart:
			a.restartAfterHang("окно не отвечает дольше минуты")
		}
		if !responsive {
			continue
		}
		if !a.watchPageLoad(now) {
			a.health.refresh(now)
			continue
		}
		if now.Sub(lastPing) >= healthPingEvery {
			lastPing = now
			a.health.arm(now)
			runtime.EventsEmit(a.ctx, healthPingEvent, a.health.nextSeq())
		}
		switch policy.page(now, a.health.last()) {
		case hangReload:
			a.log.Warn("интерфейс не отвечает на пинг, перезагружаю страницу", zap.Time("last_pong", a.health.last()))
			a.snapshotHang("page")
			runtime.WindowReloadApp(a.ctx)
		case hangRestart:
			a.restartAfterHang("интерфейс не ожил после перезагрузки страницы")
		}
	}
}

func (a *App) watchPageLoad(now time.Time) bool {
	report, reloads, stuck := a.page.due(now)
	switch {
	case stuck && reloads == pageReloadsBeforeRestart+1:
		a.log.Warn("страница не загрузилась и после перезагрузки", append(memoryFields(), zap.String("state", report))...)
		a.restartAfterHang("страница так и не загрузилась")
	case stuck:
		a.log.Warn("страница не загрузилась, перезагружаю", append(memoryFields(), zap.String("state", report))...)
		a.snapshotHang("page")
		runtime.WindowReloadApp(a.ctx)
	case !a.page.isDrawn():
		runtime.WindowExecJS(a.ctx, pageProbe)
	}
	return a.page.isDrawn()
}

func (a *App) PageSeen(state string, elements int) {
	if report, first := a.page.seen(time.Now(), state, elements); first {
		a.log.Info("страница загрузилась", zap.String("state", report))
	}
}

func overlayBusyFields(message string, busy time.Duration) []zap.Field {
	if message == "" {
		return []zap.Field{zap.String("overlay_thread", "ждёт сообщений")}
	}
	return []zap.Field{zap.String("overlay_thread", message), zap.Duration("overlay_busy", busy)}
}

func (a *App) snapshotHang(kind string) {
	dir := a.cfg.LogDir
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.log.Warn("каталог журналов", zap.Error(err))
		return
	}
	stamp := time.Now().Format("20060102-150405")
	buf := make([]byte, 8<<20)
	n := goruntime.Stack(buf, true)
	stacks := filepath.Join(dir, fmt.Sprintf("hang-%s-%s-goroutines.txt", stamp, kind))
	if err := os.WriteFile(stacks, buf[:n], 0o644); err != nil {
		a.log.Warn("запись стеков зависания", zap.Error(err))
	}
	pruneOldest(dir, "hang-*", hangFilesKept)
	a.log.Warn("снимок зависания записан", append([]zap.Field{zap.String("goroutines", stacks)}, memoryFields()...)...)
}

func (a *App) restartAfterHang(reason string) {
	if a.gaveUp.Load() {
		return
	}
	next, ok := nextRestart(a.restarts, time.Since(a.startedAt))
	if !ok {
		a.gaveUp.Store(true)
		a.log.Error("перезапуск после зависания пропущен: слишком много перезапусков подряд",
			zap.String("reason", reason), zap.Int("restarts", a.restarts))
		return
	}
	a.log.Error("перезапускаю приложение после зависания", zap.String("reason", reason), zap.Int("restart", next))
	a.snapshotHang("restart")
	if err := relaunchSelf(next, a.windowClosed()); err != nil {
		a.gaveUp.Store(true)
		a.log.Error("перезапуск после зависания не удался", zap.Error(err))
		return
	}
	_ = a.log.Sync()
	os.Exit(3)
}

func pruneOldest(dir, pattern string, keep int) {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(matches) <= keep {
		return
	}
	sort.Strings(matches)
	for _, m := range matches[:len(matches)-keep] {
		_ = os.Remove(m)
	}
}
