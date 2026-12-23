package syncer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"
)

const (
	pullOverlap = 15 * time.Minute
	pullCursor  = "pull_cursor"
	pushCursor  = "push_cursor"

	pulledSchema = "pulled_schema"

	answerTimeout   = time.Minute
	exchangeTimeout = 4 * time.Minute
	pageSize        = 100
)

type Client struct {
	Service   *Service
	Hub       Hub
	Interval  time.Duration
	Log       *zap.Logger
	AfterPull func(context.Context)
	Also      func(context.Context) error
	soon      chan struct{}
	turn      sync.Mutex
	mu        sync.Mutex
	lastErr   error
}

type Status struct {
	URL       string    `json:"url"`
	LastOK    time.Time `json:"last_ok"`
	LastError string    `json:"last_error"`
	Trouble   string    `json:"trouble"`
}

func (c *Client) Status(ctx context.Context) Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := Status{URL: c.Hub.Address(), LastOK: c.Service.GetState(ctx, pullCursor)}
	if c.lastErr != nil {
		out.LastError = c.lastErr.Error()
		out.Trouble = troubleOf(c.lastErr)
	}
	return out
}

func NewClient(svc *Service, hub Hub, interval time.Duration, log *zap.Logger) *Client {
	return &Client{
		Service:  svc,
		Hub:      hub,
		Interval: interval,
		Log:      log,
		soon:     make(chan struct{}, 1),
	}
}

func (c *Client) Run(ctx context.Context) {
	ticker := time.NewTicker(c.Interval)
	defer ticker.Stop()
	_ = c.Now(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = c.Now(ctx)
		case <-c.soon:
			_ = c.Now(ctx)
		}
	}
}

func (c *Client) Soon() {
	select {
	case c.soon <- struct{}{}:
	default:
	}
}

func (c *Client) Now(ctx context.Context) error {
	c.turn.Lock()
	defer c.turn.Unlock()
	err := c.Once(ctx)
	if err != nil {
		c.Log.Warn("sync", zap.Error(err))
	}
	c.mu.Lock()
	c.lastErr = err
	c.mu.Unlock()
	return err
}

func (c *Client) Once(ctx context.Context) error {
	var pushErr, pullErr, alsoErr error
	first := c.Service.GetState(ctx, pushCursor).IsZero()
	if first {
		if err := c.Service.YieldSettings(ctx); err != nil {
			return err
		}
	}
	if err := c.push(ctx); err != nil {
		pushErr = fmt.Errorf("push: %w", err)
		if first {
			return pushErr
		}
	}
	if err := c.pull(ctx); err != nil {
		pullErr = fmt.Errorf("pull: %w", err)
	}
	if c.Also != nil {
		alsoErr = c.Also(ctx)
	}
	return errors.Join(pushErr, pullErr, alsoErr)
}

func (c *Client) push(ctx context.Context) error {
	cursor := c.Service.GetState(ctx, pushCursor)
	started := time.Now().UTC()
	changes, err := c.Service.Collect(ctx, cursor, 0)
	if err != nil {
		return err
	}
	if changes.empty() {
		if cursor.IsZero() {
			c.Service.SetState(ctx, pushCursor, started)
		}
		return nil
	}
	if err := c.Hub.Push(ctx, changes); err != nil {
		return err
	}
	c.Service.SetState(ctx, pushCursor, started)
	c.Log.Info("sync push ok",
		zap.Int("sessions", len(changes.Sessions)), zap.Int("presets", len(changes.Presets)),
		zap.Int("tombstones", len(changes.Tombstones)))
	return nil
}

func (c *Client) pull(ctx context.Context) error {
	cursor, err := c.Service.PullCursor(ctx)
	if err != nil {
		return err
	}
	if !cursor.IsZero() {
		cursor = cursor.Add(-pullOverlap)
	}
	var changed bool
	for {
		changes, err := c.Hub.Pull(ctx, cursor, pageSize)
		if err != nil {
			return err
		}
		res, err := c.Service.Apply(ctx, changes, false)
		if err != nil {
			return err
		}
		cursor = changes.ServerTime
		c.Service.SetState(ctx, pullCursor, cursor)
		if res.Upserted > 0 || res.Deleted > 0 {
			changed = true
			c.Log.Info("sync pull ok", zap.Int("upserted", res.Upserted), zap.Int("deleted", res.Deleted), zap.Bool("more", changes.More))
		}
		if !changes.More {
			break
		}
		c.Hub.BetweenPages()
	}
	if changed && c.AfterPull != nil {
		c.AfterPull(ctx)
	}
	return nil
}
