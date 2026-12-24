package link

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"
	"golang.org/x/net/http2"
)

const (
	retryFirst    = time.Second
	retryMost     = 30 * time.Second
	wakeCheck     = 5 * time.Second
	handshakeWait = 15 * time.Second
)

type Laptop struct {
	address string
	token   string
	handler http.Handler
	log     *zap.Logger

	ping, silent, retry, most, tick time.Duration

	again   chan struct{}
	mu      sync.Mutex
	current *conn
}

func NewLaptop(base, token string, handler http.Handler, log *zap.Logger) *Laptop {
	address := strings.TrimRight(base, "/") + Path
	if rest, ok := strings.CutPrefix(address, "http"); ok {
		address = "ws" + rest
	}
	return &Laptop{
		address: address,
		token:   token,
		handler: handler,
		log:     log,
		ping:    pingEvery,
		silent:  silentFor,
		retry:   retryFirst,
		most:    retryMost,
		tick:    wakeCheck,
		again:   make(chan struct{}, 1),
	}
}

func (l *Laptop) Run(ctx context.Context) {
	go l.watchSleep(ctx)
	wait, failing := l.retry, false
	for ctx.Err() == nil {
		began := time.Now()
		connected, err := l.serve(ctx)
		if ctx.Err() != nil {
			return
		}
		var closed *websocket.CloseError
		switch {
		case errors.As(err, &closed) && closed.Code == replaced:
			wait = l.most
		case connected && time.Since(began) > l.most:
			wait = l.retry
		}
		switch {
		case connected:
			l.log.Info("связь с ботом прервалась, переподключение", zap.Error(err))
		case !failing:
			l.log.Warn("связь с ботом не устанавливается", zap.Error(err))
		default:
			l.log.Debug("связь с ботом не устанавливается", zap.Error(err))
		}
		failing = !connected
		select {
		case <-ctx.Done():
			return
		case <-l.again:
			wait = l.retry
		case <-time.After(wait):
			wait = min(wait*2, l.most)
		}
	}
}

func (l *Laptop) Reconnect() {
	select {
	case l.again <- struct{}{}:
	default:
	}
	l.mu.Lock()
	current := l.current
	l.mu.Unlock()
	if current != nil {
		_ = current.Close()
	}
}

func (l *Laptop) hold(c *conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.current = c
}

func (l *Laptop) serve(ctx context.Context) (connected bool, err error) {
	dialer := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: handshakeWait}
	header := http.Header{}
	header.Set("Authorization", "Bearer "+l.token)
	ws, resp, err := dialer.DialContext(ctx, l.address, header)
	if err != nil {
		if resp != nil {
			return false, fmt.Errorf("status %d: %w", resp.StatusCode, err)
		}
		return false, err
	}
	select {
	case <-l.again:
	default:
	}
	c := newConn(ws, l.ping, l.silent)
	l.hold(c)
	defer l.hold(nil)
	stop := context.AfterFunc(ctx, func() { c.dismiss(websocket.CloseGoingAway, "the app is closing") })
	defer stop()
	l.log.Info("связь с ботом установлена")
	(&http2.Server{}).ServeConn(c, &http2.ServeConnOpts{Context: ctx, Handler: http.HandlerFunc(l.answer)})
	_ = c.Close()
	<-c.ended
	return true, c.cause
}

func (l *Laptop) answer(w http.ResponseWriter, r *http.Request) {
	if !Allowed(r.URL.Path) {
		refuse(w, http.StatusNotFound, "not_found", "this path is not available over the link")
		return
	}
	r.Host = localHost
	l.handler.ServeHTTP(w, r)
}

func (l *Laptop) watchSleep(ctx context.Context) {
	ticker := time.NewTicker(l.tick)
	defer ticker.Stop()
	last := time.Now().Round(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := time.Now().Round(0)
		if slept(last, now, l.tick) {
			l.log.Info("ноутбук проснулся, связь с ботом переподключается")
			l.Reconnect()
		}
		last = now
	}
}

func slept(before, now time.Time, tick time.Duration) bool {
	return now.Sub(before) > 3*tick
}
