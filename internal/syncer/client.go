package syncer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	pullOverlap = 15 * time.Minute
	pullCursor  = "pull_cursor"
	pullPage    = "pull_page"
	pushCursor  = "push_cursor"
	pushPage    = "push_page"

	pulledSchema = "pulled_schema"

	answerTimeout   = time.Minute
	exchangeTimeout = 4 * time.Minute
	pageSize        = 100

	retryFirst = 2 * time.Second
	retryMost  = 2 * time.Minute
)

type Client struct {
	Service   *Service
	Hub       Hub
	Interval  time.Duration
	Log       *zap.Logger
	AfterPull func(context.Context)
	Also      func(context.Context) error
	soon      chan struct{}
	turn      chan struct{}
	mu        sync.Mutex
	lastErr   error
	pages     pager
	patient   time.Duration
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
		turn:     make(chan struct{}, 1),
	}
}

func (c *Client) Run(ctx context.Context) {
	failed := 0
	for {
		before := c.answered()
		wait := c.Interval
		if err := c.Now(ctx); err == nil {
			failed = 0
		} else {
			if c.answered() > before {
				failed = 0
			}
			wait = pause(failed, c.Interval)
			failed++
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-c.soon:
			timer.Stop()
		}
	}
}

func pause(failed int, interval time.Duration) time.Duration {
	return min(retryFirst<<min(failed, 16), max(interval, retryMost))
}

func (c *Client) answered() int64 {
	if h, ok := c.Hub.(interface{ Answered() int64 }); ok {
		return h.Answered()
	}
	return 0
}

func (c *Client) Soon() {
	select {
	case c.soon <- struct{}{}:
	default:
	}
}

func (c *Client) Now(ctx context.Context) error {
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.turn }()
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

func (c *Client) pace() *pager {
	c.pages.largest, c.pages.patient = pageSize, c.patient
	return &c.pages
}

func (c *Client) push(ctx context.Context) error {
	cursor := c.Service.GetState(ctx, pushCursor)
	delivered := c.Service.GetState(ctx, pushPage)
	started := time.Now().UTC()
	changes, err := c.Service.Collect(ctx, cursor, 0)
	if err != nil {
		return err
	}
	sessions := changes.Sessions
	for len(sessions) > 0 && !sessions[0].UpdatedAt.After(delivered) {
		sessions = sessions[1:]
	}
	head := Changes{Settings: changes.Settings, Presets: changes.Presets, Schedule: changes.Schedule, Days: changes.Days}
	if len(sessions) == 0 && head.empty() && len(changes.Tombstones) == 0 {
		if cursor.IsZero() || !delivered.IsZero() {
			c.Service.SetState(ctx, pushCursor, started)
			c.Service.SetState(ctx, pushPage, time.Time{})
		}
		return nil
	}
	sent, first := 0, true
	for {
		page, rest := cutSessions(sessions, c.pace().limit())
		batch := Changes{}
		if first {
			batch = head
		}
		batch.Sessions = page
		if len(rest) == 0 {
			batch.Tombstones = changes.Tombstones
		}
		again, err := c.pace().deliver(ctx, c.Log, func(one context.Context) error { return c.Hub.Push(one, batch) })
		if err != nil {
			return err
		}
		if again {
			continue
		}
		sent, first = sent+len(page), false
		if len(rest) == 0 {
			break
		}
		c.Service.SetState(ctx, pushPage, page[len(page)-1].UpdatedAt)
		sessions = rest
	}
	c.Service.SetState(ctx, pushCursor, started)
	c.Service.SetState(ctx, pushPage, time.Time{})
	c.Log.Info("sync push ok",
		zap.Int("sessions", sent), zap.Int("presets", len(changes.Presets)),
		zap.Int("tombstones", len(changes.Tombstones)))
	return nil
}

func cutSessions(sessions []models.Session, size int) (page, rest []models.Session) {
	if len(sessions) <= size {
		return sessions, nil
	}
	end := size
	for end < len(sessions) && sessions[end].UpdatedAt.Equal(sessions[end-1].UpdatedAt) {
		end++
	}
	return sessions[:end], sessions[end:]
}

func (c *Client) pull(ctx context.Context) error {
	cursor, err := c.Service.PullCursor(ctx)
	if err != nil {
		return err
	}
	since := c.Service.GetState(ctx, pullPage)
	if since.IsZero() && !cursor.IsZero() {
		since = cursor.Add(-pullOverlap)
	}
	var changed bool
	defer func() {
		if changed && c.AfterPull != nil && ctx.Err() == nil {
			c.AfterPull(ctx)
		}
	}()
	for {
		var changes Changes
		again, err := c.pace().deliver(ctx, c.Log, func(one context.Context) error {
			var err error
			changes, err = c.Hub.Pull(one, since, c.pace().limit())
			return err
		})
		if err != nil {
			return err
		}
		if again {
			continue
		}
		res, err := c.Service.Apply(ctx, changes, false)
		if err != nil {
			return err
		}
		if res.Upserted > 0 || res.Deleted > 0 {
			changed = true
			c.Log.Info("sync pull ok", zap.Int("upserted", res.Upserted), zap.Int("deleted", res.Deleted), zap.Bool("more", changes.More))
		}
		if !changes.More {
			c.Service.SetState(ctx, pullCursor, changes.ServerTime)
			c.Service.SetState(ctx, pullPage, time.Time{})
			return nil
		}
		if !changes.ServerTime.After(since) {
			return fmt.Errorf("%w: %s at %s", errStuck, pullCursor, since)
		}
		since = changes.ServerTime
		c.Service.SetState(ctx, pullPage, since)
		c.Hub.BetweenPages()
	}
}
