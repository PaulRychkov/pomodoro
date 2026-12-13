package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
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

type HTTPHub struct {
	BaseURL string
	Token   string
	http    *http.Client
}

func NewHTTPHub(baseURL, token string) *HTTPHub {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = answerTimeout
	return &HTTPHub{BaseURL: baseURL, Token: token, http: &http.Client{Timeout: exchangeTimeout, Transport: transport}}
}

func (h *HTTPHub) Address() string { return h.BaseURL }

func (h *HTTPHub) BetweenPages() { h.http.CloseIdleConnections() }

func (h *HTTPHub) Push(ctx context.Context, changes Changes) error {
	body, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("marshal changes: %w", err)
	}
	_, err = h.exchange(ctx, http.MethodPost, "", bytes.NewReader(body))
	return err
}

func (h *HTTPHub) Pull(ctx context.Context, since time.Time, limit int) (Changes, error) {
	query := url.Values{"since": {since.UTC().Format(time.RFC3339Nano)}, "limit": {strconv.Itoa(limit)}}
	raw, err := h.exchange(ctx, http.MethodGet, "?"+query.Encode(), nil)
	if err != nil {
		return Changes{}, err
	}
	var changes Changes
	if err := json.Unmarshal(raw, &changes); err != nil {
		return Changes{}, fmt.Errorf("parse changes: %w", err)
	}
	return changes, nil
}

func (h *HTTPHub) exchange(ctx context.Context, method, query string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, h.BaseURL+"/api/v1/sync/changes"+query, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if h.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.Token)
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d: %.200s", resp.StatusCode, raw)
	}
	return raw, nil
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
