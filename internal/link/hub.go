package link

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"
	"golang.org/x/net/http2"
)

const (
	bridgeDial   = 5 * time.Second
	bridgeAnswer = time.Minute
)

var errOffline = errors.New("the laptop is not connected")

type bridgeError struct{ error }

func (e bridgeError) Unwrap() error { return e.error }

type Hub struct {
	log      *zap.Logger
	fallback *url.URL
	bridge   http.RoundTripper
	down     http2.Transport
	upgrader websocket.Upgrader

	ping, silent time.Duration

	mu      sync.Mutex
	current *session
}

type session struct {
	conn  *conn
	h2    *http2.ClientConn
	since time.Time
}

type State struct {
	Connected bool       `json:"connected"`
	Since     *time.Time `json:"since,omitempty"`
}

func NewHub(fallback string, log *zap.Logger) (*Hub, error) {
	h := &Hub{log: log, ping: pingEvery, silent: silentFor, down: http2.Transport{AllowHTTP: true, DisableCompression: true, StrictMaxConcurrentStreams: true}}
	if fallback = strings.TrimSpace(fallback); fallback != "" {
		address, err := url.Parse(strings.TrimRight(fallback, "/"))
		if err != nil || address.Host == "" || address.Scheme != "http" && address.Scheme != "https" {
			return nil, fmt.Errorf("the fallback address %q is not an http address", fallback)
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		transport.DialContext = (&net.Dialer{Timeout: bridgeDial}).DialContext
		transport.ResponseHeaderTimeout = bridgeAnswer
		transport.DisableCompression = true
		h.fallback, h.bridge = address, transport
	}
	return h, nil
}

func (h *Hub) State() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current == nil || !h.current.conn.alive() {
		return State{}
	}
	since := h.current.since
	return State{Connected: true, Since: &since}
}

func (h *Hub) ServeLink(w http.ResponseWriter, r *http.Request) {
	if !websocket.IsWebSocketUpgrade(r) {
		reply(w, http.StatusOK, h.State())
		return
	}
	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Warn("link upgrade", zap.Error(err))
		return
	}
	c := newConn(ws, h.ping, h.silent)
	h2, err := h.down.NewClientConn(c)
	if err != nil {
		h.log.Warn("link handshake", zap.Error(err))
		_ = c.Close()
		return
	}
	next := &session{conn: c, h2: h2, since: time.Now().UTC()}
	if old := h.swap(next); old != nil {
		go old.conn.dismiss(replaced, "a newer connection took over")
	}
	h.log.Info("laptop connected")
	go func() {
		<-c.ended
		h.forget(next)
		h.log.Info("laptop disconnected", zap.Error(c.cause))
	}()
}

func (h *Hub) swap(next *session) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	old := h.current
	h.current = next
	return old
}

func (h *Hub) forget(gone *session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current == gone {
		h.current = nil
	}
}

func (h *Hub) Close() {
	if old := h.swap(nil); old != nil {
		old.conn.dismiss(websocket.CloseGoingAway, "the server is stopping")
	}
}

func (h *Hub) reserve() *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current == nil || !h.current.conn.alive() || !h.current.h2.ReserveNewRequest() {
		return nil
	}
	return h.current
}

func (h *Hub) RoundTrip(req *http.Request) (*http.Response, error) {
	if s := h.reserve(); s != nil {
		req.URL.Scheme, req.URL.Host, req.Host = "http", localHost, localHost
		return s.h2.RoundTrip(req)
	}
	if h.fallback == nil {
		return nil, errOffline
	}
	req.URL.Scheme, req.URL.Host, req.Host = h.fallback.Scheme, h.fallback.Host, h.fallback.Host
	req.URL.Path = h.fallback.Path + req.URL.Path
	req.URL.RawPath = ""
	resp, err := h.bridge.RoundTrip(req)
	if err != nil {
		return nil, bridgeError{err}
	}
	return resp, nil
}

func (h *Hub) Proxy() http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite:       func(p *httputil.ProxyRequest) { p.Out.URL.Scheme, p.Out.URL.Host = "http", localHost },
		Transport:     h,
		FlushInterval: -1,
		ErrorHandler:  h.failed,
		ErrorLog:      zap.NewStdLog(h.log),
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Allowed(r.URL.Path) {
			refuse(w, http.StatusNotFound, "not_found", "this path is not available over the link")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func (h *Hub) failed(w http.ResponseWriter, r *http.Request, err error) {
	var bridge bridgeError
	switch {
	case errors.Is(err, errOffline):
		refuse(w, http.StatusBadGateway, "laptop_offline", "the laptop is not connected, nothing was done")
	case errors.As(err, &bridge):
		refuse(w, http.StatusBadGateway, "bridge_unreachable", "the laptop is not connected and the fallback address does not answer")
	default:
		refuse(w, http.StatusBadGateway, "laptop_unreachable", "the link broke before the laptop answered, the request may have been carried out")
	}
	h.log.Debug("link request failed", zap.String("method", r.Method), zap.String("path", r.URL.Path), zap.Error(err))
}
