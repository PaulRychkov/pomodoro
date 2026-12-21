package main

import (
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

const (
	recoveryProbe = 5 * time.Second
	recoveryLimit = 2 * time.Minute
)

type probes struct {
	main       bool
	mainKnown  bool
	overlay    bool
	shell      bool
	shellKnown bool
}

func (p probes) own() bool { return p.main && p.overlay }

func (p probes) systemStalled() bool { return systemStalled(p.own(), p.shell, p.shellKnown) }

func (p probes) fields() []zap.Field {
	out := []zap.Field{zap.Bool("main_responds", p.main), zap.Bool("overlay_responds", p.overlay)}
	if p.shellKnown {
		out = append(out, zap.Bool("taskbar_responds", p.shell))
	}
	return out
}

func probeTogether(main func() (bool, bool), overlay func() bool, shell func() (bool, bool)) probes {
	var p probes
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		p.main, p.mainKnown = main()
	}()
	go func() {
		defer wg.Done()
		p.overlay = overlay()
	}()
	go func() {
		defer wg.Done()
		p.shell, p.shellKnown = shell()
	}()
	wg.Wait()
	return p
}

func (a *App) probe() probes {
	return probeTogether(
		func() (bool, bool) { return uiResponds(healthProbeMs) },
		func() bool { return a.widget.Responds(healthProbeMs * time.Millisecond) },
		func() (bool, bool) { return shellResponds(healthProbeMs) },
	)
}

type recoveryWatch struct {
	running atomic.Bool
}

func (r *recoveryWatch) await(log *zap.Logger, what string, responds func(time.Duration) bool) {
	if !r.running.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer r.running.Store(false)
		start := time.Now()
		for !responds(recoveryProbe) {
			if time.Since(start) >= recoveryLimit {
				log.Warn(what+" так и не ответило", zap.Duration("waited", time.Since(start)))
				return
			}
		}
		log.Info(what+" снова отвечает", append([]zap.Field{zap.Duration("after", time.Since(start))}, memoryFields()...)...)
	}()
}
