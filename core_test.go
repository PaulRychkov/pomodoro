package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/config"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/link"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/pgtest"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
)

func desktopAgainst(t *testing.T, address, token string) (*App, *core) {
	t.Helper()
	db, err := localdb.Open(filepath.Join(t.TempDir(), "laptop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localdb.Close(db) })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	st := store.NewWithDB(db)
	eng := engine.New(st, engine.SystemClock())
	calendar := &days.Calendar{DB: db}
	eng.SetDays(calendar)
	if err := eng.Init(ctx); err != nil {
		t.Fatal(err)
	}
	a := &App{
		ctx:    ctx,
		cfg:    config.Config{SyncURL: address, SyncToken: token, SyncInterval: time.Hour},
		log:    zap.NewNop(),
		engine: eng,
		store:  st,
		days:   calendar,
		ready:  make(chan struct{}),
	}
	c := &core{db: db, cancel: cancel}
	c.connectHub(a, &syncer.Service{DB: db, Log: zap.NewNop()})
	c.startRelay(ctx, a, st)
	a.core = c
	close(a.ready)
	return a, c
}

func TestTheDesktopSendsEverythingThroughTheAddress(t *testing.T) {
	hub, err := syncer.OpenDatabaseHub(pgtest.Database(t), "hub", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler.Exchange(router, hub.Service, "key")
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	a, c := desktopAgainst(t, srv.URL, "key")
	if _, err := a.engine.StartFocus(context.Background(), engine.Binding{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	segment := models.ActivitySegment{ID: uuid.New(), StartedAt: now.Add(-time.Minute), EndedAt: now, Kind: models.ActivityUseful,
		Source: models.SourceLaptop, CreatedAt: now, UpdatedAt: now}
	visit := models.BrowserVisit{VisitedAt: now, URLHash: uuid.NewString(), URL: "https://example.org", Origin: "local", CreatedAt: now}
	if err := c.db.Create(&segment).Error; err != nil {
		t.Fatal(err)
	}
	if err := c.db.Create(&visit).Error; err != nil {
		t.Fatal(err)
	}
	c.sendWhatIsLeft(zap.NewNop())

	for what, query := range map[string]string{
		"sessions": "SELECT count(*) FROM sessions",
		"segments": "SELECT count(*) FROM activity_segments",
		"visits":   "SELECT count(*) FROM browser_visits",
		"events":   "SELECT count(*) FROM events_outbox WHERE relay_seq IS NOT NULL",
	} {
		var n int
		if err := hub.Service.DB.Raw(query).Scan(&n).Error; err != nil || n != 1 {
			t.Errorf("%s on the server: %d %v", what, n, err)
		}
	}
	if st := a.GetSyncStatus(); st == nil || st.URL != srv.URL || st.LastError != "" || st.LastOK.IsZero() {
		t.Fatalf("the status of the exchange: %+v", st)
	}
}

func TestWithASilentServerThePomodoroObeysAtOnce(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	a, c := desktopAgainst(t, srv.URL, "key")
	ctx := context.Background()
	exchanged := make(chan struct{})
	go func() {
		defer close(exchanged)
		c.sync.Run(a.ctx)
	}()
	time.Sleep(300 * time.Millisecond)

	began := time.Now()
	for _, act := range []func() (engine.State, error){
		func() (engine.State, error) { return a.engine.StartFocus(ctx, engine.Binding{}) },
		func() (engine.State, error) { return a.engine.Pause(ctx) },
		func() (engine.State, error) { return a.engine.Resume(ctx) },
		func() (engine.State, error) { return a.engine.Stop(ctx, models.OutcomeAbandoned) },
	} {
		if _, err := act(); err != nil {
			t.Fatal(err)
		}
		c.sync.Soon()
	}
	a.GetSyncStatus()
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the timer waited %s for the server", took)
	}

	c.cancel()
	select {
	case <-exchanged:
	case <-time.After(5 * time.Second):
		t.Fatal("the exchange does not stop on the way out")
	}
	began = time.Now()
	c.sendWhatIsLeft(zap.NewNop())
	if took := time.Since(began); took > lastSyncWait+2*time.Second {
		t.Fatalf("leaving took %s", took)
	}
}

func TestTheBotReachesTheDesktopThroughTheLink(t *testing.T) {
	hub, err := link.NewHub("", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET(link.Path, handler.TokenAuth("key"), gin.WrapF(hub.ServeLink))
	srv := httptest.NewServer(router)
	proxy := httptest.NewServer(hub.Proxy())
	t.Cleanup(srv.Close)
	t.Cleanup(proxy.Close)
	t.Cleanup(hub.Close)

	a, c := desktopAgainst(t, srv.URL, "key")
	c.startLink(a.ctx, a, handler.New(a.engine, a.store, nil, a.log).Router())
	for end := time.Now().Add(10 * time.Second); !hub.State().Connected; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the desktop does not connect")
		}
	}
	resp, err := http.Post(proxy.URL+"/api/v1/sessions", "application/json", strings.NewReader(`{"kind":"focus"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("start through the link: %d", resp.StatusCode)
	}
	if got := a.engine.Snapshot(); got.Phase != engine.PhaseFocus {
		t.Fatalf("the pomodoro did not start: %s", got.Phase)
	}
	c.cancel()
	for end := time.Now().Add(5 * time.Second); hub.State().Connected; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the link stays after the app is closed")
		}
	}
}
