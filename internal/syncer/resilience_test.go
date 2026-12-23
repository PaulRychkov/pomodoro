package syncer

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestPausesGrowAndStayBounded(t *testing.T) {
	cases := []struct {
		failed   int
		interval time.Duration
		want     time.Duration
	}{
		{0, time.Minute, 2 * time.Second},
		{1, time.Minute, 4 * time.Second},
		{3, time.Minute, 16 * time.Second},
		{10, time.Minute, 2 * time.Minute},
		{1000, time.Minute, 2 * time.Minute},
		{1000, 10 * time.Minute, 10 * time.Minute},
	}
	for _, c := range cases {
		if got := pause(c.failed, c.interval); got != c.want {
			t.Errorf("after %d failures with %s: %s, want %s", c.failed, c.interval, got, c.want)
		}
	}
}

func TestOnlyABadLineMakesPagesSmaller(t *testing.T) {
	ctx := context.Background()
	carried := func(err error) error { return &url.Error{Op: "Post", URL: "https://example.org", Err: err} }
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"connection closed without an answer", carried(io.EOF), true},
		{"answer cut in the middle", io.ErrUnexpectedEOF, true},
		{"connection reset", carried(&net.OpError{Op: "read", Err: errors.New("reset")}), true},
		{"http2 gave up", carried(errors.New("http2: client connection lost")), true},
		{"too large for the server", &answerError{code: http.StatusRequestEntityTooLarge}, true},
		{"the proxy gave up", &answerError{code: http.StatusBadGateway}, true},
		{"no route", carried(&net.OpError{Op: "dial", Err: errors.New("refused")}), false},
		{"wrong key", &answerError{code: http.StatusUnauthorized}, false},
		{"broken server", &answerError{code: http.StatusInternalServerError}, false},
		{"local trouble", errors.New("database is locked"), false},
	}
	for _, c := range cases {
		if got := tooMuch(c.err, ctx); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSessionsOfOneMomentStayInOnePage(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	sessions := make([]models.Session, 7)
	for i := range sessions {
		sessions[i] = models.Session{ID: uuid.New(), UpdatedAt: now.Add(time.Duration(i/3) * time.Second)}
	}
	page, rest := cutSessions(sessions, 4)
	if len(page) != 6 || len(rest) != 1 {
		t.Fatalf("page of %d, rest of %d", len(page), len(rest))
	}
}

func quietServer(t *testing.T) string {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	return srv.URL
}

func oneEvent() []models.OutboxEvent {
	return []models.OutboxEvent{{ID: uuid.New(), EventType: "pomodoro.started", AggregateID: uuid.New(), CreatedAt: time.Now()}}
}

func TestADeadServerFailsQuickly(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	local := openService(t, "laptop.db")
	manySegments(t, local, 3, time.Now().UTC().Add(-time.Hour))
	hub := NewHTTPHub(srv.URL, "key")
	began := time.Now()
	if err := NewClient(local, hub, time.Minute, zap.NewNop()).Now(ctx); err == nil {
		t.Fatal("an exchange with nobody succeeded")
	}
	if err := (&Mirror{Local: local, Hub: hub, Log: zap.NewNop()}).Once(ctx); err == nil {
		t.Fatal("activity was mirrored to nobody")
	}
	if sent, err := (&Forwarder{Hub: hub, Log: zap.NewNop()}).Send(ctx, oneEvent()); err == nil || sent != 0 {
		t.Fatalf("events left for nobody: %d %v", sent, err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Fatalf("a dead server took %s", took)
	}
}

func TestASlowServerHoldsNeitherTheStatusNorAnImpatientCaller(t *testing.T) {
	ctx := context.Background()
	local := openService(t, "laptop.db")
	hub := NewHTTPHub(quietServer(t), "key")
	client := NewClient(local, hub, time.Minute, zap.NewNop())
	client.Patience(700 * time.Millisecond)

	done := make(chan error, 1)
	go func() { done <- client.Now(ctx) }()
	time.Sleep(100 * time.Millisecond)

	began := time.Now()
	client.Status(ctx)
	client.Soon()
	client.Soon()
	if took := time.Since(began); took > 300*time.Millisecond {
		t.Fatalf("the status waited %s for the exchange", took)
	}
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	began = time.Now()
	if err := client.Now(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for the running exchange: %v", err)
	}
	if took := time.Since(began); took > 400*time.Millisecond {
		t.Fatalf("the caller was held for %s", took)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a silent server is reported as synced")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the exchange with a silent server never ends")
	}
}

func TestASilentServerDoesNotHoldTheActivityOrTheEvents(t *testing.T) {
	local := openService(t, "laptop.db")
	manySegments(t, local, 30, time.Now().UTC().Add(-time.Hour))
	hub := NewHTTPHub(quietServer(t), "key")
	mirror := &Mirror{Local: local, Hub: hub, Log: zap.NewNop()}
	mirror.Patience(300 * time.Millisecond)
	forwarder := &Forwarder{Hub: hub, Log: zap.NewNop()}
	forwarder.Patience(300 * time.Millisecond)
	began := time.Now()
	if err := mirror.Once(context.Background()); err == nil {
		t.Fatal("activity was mirrored to a silent server")
	}
	if _, err := forwarder.Send(context.Background(), oneEvent()); err == nil {
		t.Fatal("events left for a silent server")
	}
	if took := time.Since(began); took > 15*time.Second {
		t.Fatalf("a silent server took %s", took)
	}
	if at := local.GetState(context.Background(), segmentsPushed); !at.IsZero() {
		t.Fatalf("the cursor moved without an answer: %s", at)
	}
}
