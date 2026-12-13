package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"go.uber.org/zap"
)

const (
	pullOverlap = 15 * time.Minute
	pullCursor  = "pull_cursor"
	pushCursor  = "push_cursor"

	answerTimeout   = time.Minute
	exchangeTimeout = 4 * time.Minute
	pageSize        = 100
)

type Client struct {
	Service   *Service
	BaseURL   string
	Token     string
	Interval  time.Duration
	Log       *zap.Logger
	AfterPull func(context.Context)
	http      *http.Client
	soon      chan struct{}
	turn      sync.Mutex
	mu        sync.Mutex
	lastErr   error
}

type Status struct {
	URL       string    `json:"url"`
	LastOK    time.Time `json:"last_ok"`
	LastError string    `json:"last_error"`
}

func (c *Client) Status(ctx context.Context) Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := Status{URL: c.BaseURL, LastOK: c.Service.GetState(ctx, pullCursor)}
	if c.lastErr != nil {
		out.LastError = c.lastErr.Error()
	}
	return out
}

func newHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = answerTimeout
	return &http.Client{Timeout: exchangeTimeout, Transport: transport}
}

func NewClient(svc *Service, baseURL, token string, interval time.Duration, log *zap.Logger) *Client {
	return &Client{
		Service:  svc,
		BaseURL:  baseURL,
		Token:    token,
		Interval: interval,
		Log:      log,
		http:     newHTTPClient(),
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
	var pushErr, pullErr error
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
	return errors.Join(pushErr, pullErr)
}

func (c *Client) push(ctx context.Context) error {
	cursor := c.Service.GetState(ctx, pushCursor)
	started := time.Now().UTC()
	changes, err := c.Service.Collect(ctx, cursor, 0)
	if err != nil {
		return err
	}
	if len(changes.Sessions) == 0 && len(changes.Settings) == 0 && len(changes.Presets) == 0 && len(changes.Schedule) == 0 && len(changes.Tombstones) == 0 {
		if cursor.IsZero() {
			c.Service.SetState(ctx, pushCursor, started)
		}
		return nil
	}
	body, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("marshal changes: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/sync/changes", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("push status %d: %.200s", resp.StatusCode, raw)
	}
	c.Service.SetState(ctx, pushCursor, started)
	c.Log.Info("sync push ok",
		zap.Int("sessions", len(changes.Sessions)), zap.Int("presets", len(changes.Presets)),
		zap.Int("tombstones", len(changes.Tombstones)))
	return nil
}

func (c *Client) pull(ctx context.Context) error {
	cursor := c.Service.GetState(ctx, pullCursor)
	if !cursor.IsZero() {
		cursor = cursor.Add(-pullOverlap)
	}
	var changed bool
	for {
		changes, err := c.page(ctx, cursor)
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
		c.http.CloseIdleConnections()
	}
	if changed && c.AfterPull != nil {
		c.AfterPull(ctx)
	}
	return nil
}

func (c *Client) page(ctx context.Context, since time.Time) (Changes, error) {
	query := url.Values{"since": {since.UTC().Format(time.RFC3339Nano)}, "limit": {strconv.Itoa(pageSize)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/v1/sync/changes?"+query.Encode(), nil)
	if err != nil {
		return Changes{}, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return Changes{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Changes{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Changes{}, fmt.Errorf("pull status %d: %.200s", resp.StatusCode, raw)
	}
	var changes Changes
	if err := json.Unmarshal(raw, &changes); err != nil {
		return Changes{}, fmt.Errorf("parse changes: %w", err)
	}
	return changes, nil
}
