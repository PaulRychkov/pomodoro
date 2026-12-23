package tasksclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	dialWait    = 2 * time.Second
	attemptWait = 4 * time.Second
	firstWait   = 2500 * time.Millisecond
	freshWait   = 400 * time.Millisecond
	downFor     = 15 * time.Second
	probeWait   = 10 * time.Second
	answerLimit = 4 << 20
	probePath   = "/api/v1/topics"
)

var ErrUnreachable = errors.New("источник задач не отвечает")

type statusError struct{ code int }

func (e *statusError) Error() string { return fmt.Sprintf("unexpected status %d", e.code) }

func answered(err error) bool {
	var status *statusError
	return err == nil || errors.As(err, &status) && status.code < http.StatusInternalServerError
}

type unsent struct{ error }

func (u unsent) Unwrap() error { return u.error }

type endpoint struct {
	base      string
	downUntil time.Time
	probing   bool
}

type endpoints struct {
	mu   sync.Mutex
	list []*endpoint
	hold time.Duration
}

func parseEndpoints(addresses string) *endpoints {
	pool := &endpoints{hold: downFor}
	for _, a := range strings.Split(addresses, ",") {
		if a = strings.TrimRight(strings.TrimSpace(a), "/"); a != "" {
			pool.list = append(pool.list, &endpoint{base: a})
		}
	}
	return pool
}

func (p *endpoints) ready() (try, recheck []*endpoint) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	var up, due []*endpoint
	for _, e := range p.list {
		switch {
		case e.downUntil.IsZero():
			up = append(up, e)
		case !now.Before(e.downUntil):
			due = append(due, e)
		}
	}
	if len(up) > 0 {
		return up, due
	}
	return due, nil
}

func (p *endpoints) all() []*endpoint {
	p.mu.Lock()
	defer p.mu.Unlock()
	var up, down []*endpoint
	for _, e := range p.list {
		if e.downUntil.IsZero() {
			up = append(up, e)
		} else {
			down = append(down, e)
		}
	}
	return append(up, down...)
}

func (p *endpoints) mark(e *endpoint, alive bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if alive {
		e.downUntil = time.Time{}
	} else {
		e.downUntil = time.Now().Add(p.hold)
	}
}

func (p *endpoints) claimProbe(e *endpoint) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.probing {
		return false
	}
	e.probing = true
	return true
}

func (p *endpoints) releaseProbe(e *endpoint) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e.probing = false
}

func newHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: dialWait}).DialContext
	return &http.Client{Transport: transport}
}

func (c *Client) get(ctx context.Context, base, path string, wait time.Duration) ([]byte, error) {
	one, done := context.WithTimeout(ctx, wait)
	defer done()
	req, err := http.NewRequestWithContext(one, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{code: resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, answerLimit))
}

func (c *Client) post(ctx context.Context, base, path string, body string) ([]byte, int, error) {
	one, done := context.WithTimeout(ctx, c.attempt)
	defer done()
	req, err := http.NewRequestWithContext(one, http.MethodPost, base+path, strings.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var link *net.OpError
		if errors.As(err, &link) && link.Op == "dial" {
			return nil, 0, unsent{err}
		}
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, answerLimit))
	return raw, resp.StatusCode, err
}

func (c *Client) fetch(ctx context.Context, path string) ([]byte, error) {
	try, recheck := c.pool.ready()
	for _, e := range recheck {
		c.probe(e)
	}
	last := ErrUnreachable
	for _, e := range try {
		body, err := c.get(ctx, e.base, path, c.attempt)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.pool.mark(e, answered(err))
		switch {
		case err == nil:
			c.kept.put(path, body)
			return body, nil
		case answered(err):
			return nil, err
		}
		last = fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return nil, last
}

func (c *Client) probe(e *endpoint) {
	if !c.pool.claimProbe(e) {
		return
	}
	go func() {
		defer c.pool.releaseProbe(e)
		_, err := c.get(context.Background(), e.base, probePath, probeWait)
		c.pool.mark(e, answered(err))
	}()
}

type flight struct {
	done chan struct{}
	body []byte
	err  error
}

func (c *Client) flying(path string) *flight {
	c.mu.Lock()
	defer c.mu.Unlock()
	if f := c.flights[path]; f != nil {
		return f
	}
	f := &flight{done: make(chan struct{})}
	c.flights[path] = f
	go func() {
		f.body, f.err = c.fetch(context.Background(), path)
		c.mu.Lock()
		delete(c.flights, path)
		c.mu.Unlock()
		close(f.done)
	}()
	return f
}

func (c *Client) read(ctx context.Context, path string) ([]byte, error) {
	kept, known := c.kept.get(path)
	wait := c.patience
	if known {
		wait = c.grace
	}
	f := c.flying(path)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-f.done:
		if f.err == nil || !known {
			return f.body, f.err
		}
		return kept, nil
	case <-timer.C:
	case <-ctx.Done():
	}
	if known {
		return kept, nil
	}
	return nil, ErrUnreachable
}

func (c *Client) live(ctx context.Context, path string) ([]byte, error) {
	body, err := c.fetch(ctx, path)
	if err == nil {
		return body, nil
	}
	if kept, known := c.kept.get(path); known {
		return kept, nil
	}
	return nil, err
}

func (c *Client) onOne(ctx context.Context, act func(base string) error) error {
	last := ErrUnreachable
	for _, e := range c.pool.all() {
		err := act(e.base)
		var repeatable unsent
		if !errors.As(err, &repeatable) {
			if err == nil {
				c.pool.mark(e, true)
			}
			return err
		}
		if ctx.Err() != nil {
			return err
		}
		c.pool.mark(e, answered(repeatable.error))
		last = err
	}
	return last
}
