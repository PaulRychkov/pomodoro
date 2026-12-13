package plan

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

const refreshEvery = time.Minute

type Refresher struct {
	Plan    *Service
	Log     *zap.Logger
	Changed func()

	mu      sync.Mutex
	rebuild bool
	wake    chan struct{}
	seen    int
}

func NewRefresher(svc *Service, log *zap.Logger, changed func()) *Refresher {
	return &Refresher{Plan: svc, Log: log, Changed: changed, wake: make(chan struct{}, 1)}
}

func (r *Refresher) Soon(rebuild bool) {
	r.mu.Lock()
	r.rebuild = r.rebuild || rebuild
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Refresher) Run(ctx context.Context) {
	ticker := time.NewTicker(refreshEvery)
	defer ticker.Stop()
	for {
		r.pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-r.wake:
		}
	}
}

func (r *Refresher) pass(ctx context.Context) {
	r.mu.Lock()
	rebuild := r.rebuild
	r.rebuild = false
	r.mu.Unlock()
	if err := r.bring(ctx, rebuild); err != nil {
		if ctx.Err() == nil {
			r.Log.Warn("обновление плана дня", zap.Error(err))
		}
		return
	}
	if version := r.Plan.Version(); version != r.seen {
		r.seen = version
		r.Changed()
	}
}

func (r *Refresher) bring(ctx context.Context, rebuild bool) error {
	if !rebuild {
		_, err := r.Plan.Day(ctx, false)
		return err
	}
	complete, err := r.Plan.Rebuild(ctx)
	if err != nil || !complete {
		r.mu.Lock()
		r.rebuild = true
		r.mu.Unlock()
	}
	return err
}
