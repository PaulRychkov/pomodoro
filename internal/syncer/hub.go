package syncer

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	hubConnections = 2
	hubIdleTime    = time.Minute
)

type Hub interface {
	Address() string
	Push(ctx context.Context, changes Changes) error
	Pull(ctx context.Context, since time.Time, limit int) (Changes, error)
	BetweenPages()
}

const (
	syncPath         = "/api/v1/sync"
	compressFrom     = 1 << 10
	maxAnswer        = 32 << 20
	dialTimeout      = 10 * time.Second
	handshakeTimeout = 15 * time.Second
	pingAfter        = 15 * time.Second
	pingWait         = 10 * time.Second
)

type HTTPHub struct {
	BaseURL  string
	Token    string
	owner    bool
	http     *http.Client
	answered atomic.Int64
}

func NewHTTPHub(baseURL, token string) *HTTPHub {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = handshakeTimeout
	transport.ResponseHeaderTimeout = answerTimeout
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: pingAfter, PingTimeout: pingWait}
	return &HTTPHub{BaseURL: strings.TrimRight(baseURL, "/"), Token: token, http: &http.Client{Timeout: exchangeTimeout, Transport: transport}}
}

func (h *HTTPHub) Owning() *HTTPHub {
	h.owner = true
	return h
}

func (h *HTTPHub) Address() string { return h.BaseURL }

func (h *HTTPHub) BetweenPages() { h.http.CloseIdleConnections() }

func (h *HTTPHub) Answered() int64 { return h.answered.Load() }

func (h *HTTPHub) Push(ctx context.Context, changes Changes) error {
	if h.owner {
		for i := range changes.Settings {
			changes.Settings[i].ActivityOwner = true
		}
	}
	return h.call(ctx, http.MethodPost, "/changes", nil, changes, nil)
}

func (h *HTTPHub) Pull(ctx context.Context, since time.Time, limit int) (Changes, error) {
	query := url.Values{"since": {since.UTC().Format(time.RFC3339Nano)}, "limit": {strconv.Itoa(limit)}}
	var changes Changes
	err := h.call(ctx, http.MethodGet, "/changes", query, nil, &changes)
	return changes, err
}

type NewestAnswer struct {
	At time.Time `json:"at"`
}

type SegmentsAnswer struct {
	ServerTime time.Time    `json:"server_time"`
	Segments   []SegmentRow `json:"segments"`
	Next       *Position    `json:"next,omitempty"`
}

type SegmentsBody struct {
	Segments []SegmentRow `json:"segments"`
}

type VisitsBody struct {
	Visits []VisitRow `json:"visits"`
}

type EventsBody struct {
	Events []EventRow `json:"events"`
}

func (h *HTTPHub) NewestSegment(ctx context.Context) (time.Time, error) {
	return h.newest(ctx, "segments")
}

func (h *HTTPHub) NewestVisit(ctx context.Context) (time.Time, error) {
	return h.newest(ctx, "visits")
}

func (h *HTTPHub) newest(ctx context.Context, of string) (time.Time, error) {
	var out NewestAnswer
	err := h.call(ctx, http.MethodGet, "/newest", url.Values{"of": {of}}, nil, &out)
	return out.At, err
}

func (h *HTTPHub) Segments(ctx context.Context, q SegmentQuery) (SegmentPage, error) {
	query := url.Values{"limit": {strconv.Itoa(q.Limit)}}
	if !q.Since.IsZero() {
		query.Set("since", q.Since.UTC().Format(time.RFC3339Nano))
	}
	if q.After != nil {
		query.Set("after_at", q.After.At.UTC().Format(time.RFC3339Nano))
		query.Set("after_id", q.After.ID.String())
	}
	var out SegmentsAnswer
	if err := h.call(ctx, http.MethodGet, "/segments", query, nil, &out); err != nil {
		return SegmentPage{}, err
	}
	return SegmentPage{ServerTime: out.ServerTime, Segments: SegmentsOf(out.Segments), Next: out.Next}, nil
}

func (h *HTTPHub) KeepSegments(ctx context.Context, rows []models.ActivitySegment) error {
	return h.call(ctx, http.MethodPost, "/segments", nil, SegmentsBody{Segments: SegmentRows(rows)}, nil)
}

func (h *HTTPHub) KeepVisits(ctx context.Context, rows []models.BrowserVisit) error {
	return h.call(ctx, http.MethodPost, "/visits", nil, VisitsBody{Visits: VisitRows(rows)}, nil)
}

func (h *HTTPHub) Forward(ctx context.Context, events []models.OutboxEvent) error {
	return h.call(ctx, http.MethodPost, "/events", nil, EventsBody{Events: EventRows(events)}, nil)
}

func (h *HTTPHub) call(ctx context.Context, method, path string, query url.Values, in, out any) error {
	var body io.Reader
	packed := false
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", path, err)
		}
		if len(raw) >= compressFrom {
			if raw, err = gzipped(raw); err != nil {
				return fmt.Errorf("compress %s: %w", path, err)
			}
			packed = true
		}
		body = bytes.NewReader(raw)
	}
	address := h.BaseURL + syncPath + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if packed {
		req.Header.Set("Content-Encoding", "gzip")
	}
	if h.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.Token)
	}
	resp, err := h.http.Do(req)
	if err != nil {
		h.http.CloseIdleConnections()
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		h.http.CloseIdleConnections()
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &answerError{code: resp.StatusCode, body: raw}
	}
	h.answered.Add(1)
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

func gzipped(raw []byte) ([]byte, error) {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(raw); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type DatabaseHub struct {
	Service *Service
	Name    string
}

func OpenDatabaseHub(dsn, name string, log *zap.Logger) (DatabaseHub, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger:               gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc:              func() time.Time { return time.Now().UTC() },
		DisableAutomaticPing: true,
	})
	if err != nil {
		return DatabaseHub{}, fmt.Errorf("open the hub: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return DatabaseHub{}, fmt.Errorf("unwrap the hub: %w", err)
	}
	sqlDB.SetMaxOpenConns(hubConnections)
	sqlDB.SetConnMaxIdleTime(hubIdleTime)
	return DatabaseHub{Service: &Service{DB: db, Log: log, Hub: true}, Name: name}, nil
}

func (h DatabaseHub) Close() {
	if sqlDB, err := h.Service.DB.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

func (h DatabaseHub) Address() string { return h.Name }

func (h DatabaseHub) BetweenPages() {}

func (h DatabaseHub) Push(ctx context.Context, changes Changes) error {
	for i := range changes.Settings {
		changes.Settings[i].ActivityOwner = true
	}
	ctx, done := context.WithTimeout(ctx, exchangeTimeout)
	defer done()
	_, err := h.Service.Apply(ctx, changes, true)
	return err
}

func (h DatabaseHub) Pull(ctx context.Context, since time.Time, limit int) (Changes, error) {
	ctx, done := context.WithTimeout(ctx, exchangeTimeout)
	defer done()
	return h.Service.Collect(ctx, since, limit)
}
