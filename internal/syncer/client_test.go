package syncer

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

func openService(t *testing.T, name string) *Service {
	t.Helper()
	db, err := localdb.Open(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localdb.Close(db) })
	return &Service{DB: db, Log: zap.NewNop()}
}

func serve(t *testing.T, svc *Service) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var in Changes
			if err := json.NewDecoder(plainBody(r)).Decode(&in); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			res, _ := svc.Apply(r.Context(), in, true)
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		since, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
		out, _ := svc.Collect(r.Context(), since, limitOf(r))
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func plainBody(r *http.Request) io.Reader {
	if r.Header.Get("Content-Encoding") != "gzip" {
		return r.Body
	}
	plain, err := gzip.NewReader(r.Body)
	if err != nil {
		return r.Body
	}
	return plain
}

func settingsOf(t *testing.T, svc *Service) models.Settings {
	t.Helper()
	var s models.Settings
	if err := svc.DB.First(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFreshPhoneTakesTheServerSettings(t *testing.T) {
	ctx := context.Background()
	server, phone := openService(t, "server.db"), openService(t, "phone.db")
	mine := settingsOf(t, server)
	mine.FocusDurationSeconds = 1320
	if err := server.DB.Save(&mine).Error; err != nil {
		t.Fatal(err)
	}
	if err := server.DB.Model(&models.Settings{}).Where("id = 1").UpdateColumn("updated_at", time.Now().UTC().Add(-240*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	local := models.Session{ID: uuid.New(), Kind: models.KindFocus, StartedAt: time.Now().UTC(), PlannedDurationSeconds: 1500, Device: models.DevicePhone}
	if err := phone.DB.Create(&local).Error; err != nil {
		t.Fatal(err)
	}

	client := NewClient(phone, NewHTTPHub(serve(t, server), ""), time.Minute, zap.NewNop())
	if err := client.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, server).FocusDurationSeconds; got != 1320 {
		t.Fatalf("a fresh phone replaced the settings of the server: %d", got)
	}
	if got := settingsOf(t, phone).FocusDurationSeconds; got != 1320 {
		t.Fatalf("the phone did not take the settings: %d", got)
	}
	var sent models.Session
	if err := server.DB.First(&sent, "id = ?", local.ID).Error; err != nil || sent.Device != models.DevicePhone {
		t.Fatalf("the session of the phone: %+v %v", sent, err)
	}

	changed := settingsOf(t, phone)
	changed.FocusDurationSeconds = 1800
	if err := phone.DB.Save(&changed).Error; err != nil {
		t.Fatal(err)
	}
	if err := client.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if got := settingsOf(t, server).FocusDurationSeconds; got != 1800 {
		t.Fatalf("a later change on the phone must reach the server: %d", got)
	}
}

func TestLaptopAndPhoneMayRunAtOnce(t *testing.T) {
	ctx := context.Background()
	server, phone := openService(t, "server.db"), openService(t, "phone.db")
	now := time.Now().UTC()
	laptop := models.Session{ID: uuid.New(), Kind: models.KindFocus, StartedAt: now, PlannedDurationSeconds: 1500}
	own := models.Session{ID: uuid.New(), Kind: models.KindFocus, StartedAt: now, PlannedDurationSeconds: 1500, Device: models.DevicePhone}
	if err := server.DB.Create(&laptop).Error; err != nil {
		t.Fatal(err)
	}
	if err := phone.DB.Create(&own).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewClient(phone, NewHTTPHub(serve(t, server), ""), time.Minute, zap.NewNop()).Once(ctx); err != nil {
		t.Fatal(err)
	}
	for name, svc := range map[string]*Service{"server": server, "phone": phone} {
		var n int64
		if err := svc.DB.Model(&models.Session{}).Where("ended_at IS NULL").Count(&n).Error; err != nil || n != 2 {
			t.Fatalf("%s: %d running, %v", name, n, err)
		}
	}
	second := models.Session{ID: uuid.New(), Kind: models.KindFocus, StartedAt: now, PlannedDurationSeconds: 1500, Device: models.DevicePhone}
	if err := phone.DB.Create(&second).Error; err == nil {
		t.Fatal("one device must not run two sessions")
	}
}

func limitOf(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return n
}

func TestAnUpdatedAppPullsWhatItsOldVersionCouldNotRead(t *testing.T) {
	ctx := context.Background()
	hub, phone := openService(t, "hub.db"), openService(t, "phone.db")
	morning := time.Now().UTC().Add(-6 * time.Hour)
	day := models.DayStart{Date: "2026-12-14", StartsAt: morning, Source: "sleep", UpdatedAt: morning}
	if err := hub.DB.Create(&day).Error; err != nil {
		t.Fatal(err)
	}
	phone.SetState(ctx, pushCursor, time.Now())
	phone.SetState(ctx, pullCursor, time.Now())

	client := NewClient(phone, NewHTTPHub(serve(t, hub), ""), time.Minute, zap.NewNop())
	if err := client.Once(ctx); err != nil {
		t.Fatal(err)
	}
	var got models.DayStart
	if err := phone.DB.First(&got, "date = ?", day.Date).Error; err != nil || !got.StartsAt.Equal(day.StartsAt) {
		t.Fatalf("the start of the day did not arrive after the update: %+v %v", got, err)
	}
	if cursor, err := phone.PullCursor(ctx); err != nil || time.Since(cursor) > time.Minute {
		t.Fatalf("the next exchange would take everything again: %s %v", cursor, err)
	}
}
