package mobile

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
)

type state struct {
	Phase     string `json:"phase"`
	SessionID string `json:"session_id"`
	Elsewhere *struct {
		Device string `json:"device"`
	} `json:"elsewhere"`
}

func getState(t *testing.T) state {
	t.Helper()
	var st state
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		resp, err := http.Get(BaseURL() + "api/v1/state")
		if err == nil {
			err = json.NewDecoder(resp.Body).Decode(&st)
			_ = resp.Body.Close()
			if err == nil {
				return st
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("state: %v", err)
		}
	}
}

func laptopServer(t *testing.T) (*httptest.Server, *syncer.Service) {
	t.Helper()
	db, err := openDB(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localdb.Close(db) })
	svc := &syncer.Service{DB: db, Log: zap.NewNop()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var in syncer.Changes
			_ = json.NewDecoder(r.Body).Decode(&in)
			res, _ := svc.Apply(r.Context(), in, true)
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		since, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
		out, _ := svc.Collect(r.Context(), since, limitOf(r))
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv, svc
}

func TestRunningPomodoroSurvivesAKilledProcess(t *testing.T) {
	dir := t.TempDir()
	if msg := Start(dir, "", "", ""); msg != "" {
		t.Fatal(msg)
	}
	defer Stop()
	getState(t)
	resp, err := http.Post(BaseURL()+"api/v1/rpc/start-focus", "application/json", strings.NewReader(`{"label":"Английский","task":null}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("start: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	before := getState(t)
	Stop()
	if msg := Start(dir, "", "", ""); msg != "" {
		t.Fatal(msg)
	}
	if after := getState(t); after.Phase != "focus" || after.SessionID != before.SessionID {
		t.Fatalf("before %+v, after %+v", before, after)
	}
}

func TestSyncWithoutTheApp(t *testing.T) {
	srv, server := laptopServer(t)
	running := models.Session{ID: uuid.New(), Kind: models.KindFocus, StartedAt: time.Now().UTC(), PlannedDurationSeconds: 1500}
	if err := server.DB.WithContext(context.Background()).Create(&running).Error; err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if msg := SyncOnce(dir, srv.URL, ""); msg != "" {
		t.Fatal(msg)
	}
	if msg := Start(dir, "", srv.URL, ""); msg != "" {
		t.Fatal(msg)
	}
	defer Stop()
	if msg := SyncOnce(dir, srv.URL, ""); msg != "" {
		t.Fatalf("with the app running: %s", msg)
	}
	for deadline := time.Now().Add(10 * time.Second); getState(t).Elsewhere == nil; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the pomodoro of the laptop is not shown")
		}
	}
	var kept models.Session
	if err := server.DB.First(&kept, "id = ?", running.ID).Error; err != nil || kept.EndedAt != nil {
		t.Fatalf("the pomodoro of the laptop was closed: %+v %v", kept, err)
	}
}

func TestBrokenServerAddressIsReported(t *testing.T) {
	if msg := SyncOnce(t.TempDir(), "http://127.0.0.1:1", ""); msg == "" {
		t.Fatal("no error")
	}
}

func limitOf(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return n
}
