package syncer

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/migrate"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

const postgresEnv = "POMO_TEST_PG_DSN"

func postgresHub(t *testing.T) DatabaseHub {
	t.Helper()
	dsn := os.Getenv(postgresEnv)
	if dsn == "" {
		t.Skipf("%s is not set", postgresEnv)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	name := "syncer_test_" + uuid.NewString()[:8]
	if err := admin.Exec(fmt.Sprintf(`CREATE DATABASE %q`, name)).Error; err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := migrate.Up(u.String()); err != nil {
		t.Fatal(err)
	}
	hub, err := OpenDatabaseHub(u.String(), "hub", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		hub.Close()
		_ = admin.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, name)).Error
		if raw, err := admin.DB(); err == nil {
			_ = raw.Close()
		}
	})
	return hub
}

func laptopAndHub(t *testing.T) (*Service, DatabaseHub, *Client) {
	t.Helper()
	hub := postgresHub(t)
	laptop := openService(t, "laptop.db")
	client := NewClient(laptop, hub, time.Minute, zap.NewNop())
	client.Also = (&Mirror{Local: laptop, Hub: hub.Service, Log: zap.NewNop()}).Once
	return laptop, hub, client
}

func once(t *testing.T, c *Client) {
	t.Helper()
	if err := c.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func rows[T any](t *testing.T, svc *Service, query string, args ...any) []T {
	t.Helper()
	var out []T
	if err := svc.DB.Where(query, args...).Find(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLateChangesOfAnOfflinePhoneReachTheLaptop(t *testing.T) {
	laptop, hub, client := laptopAndHub(t)
	once(t, client)
	once(t, client)

	old := time.Now().UTC().Truncate(time.Millisecond).Add(-5 * time.Hour)
	ended, outcome := old.Add(25*time.Minute), "completed"
	walk := models.Session{
		ID: uuid.New(), Kind: models.KindFocus, StartedAt: old, EndedAt: &ended, PlannedDurationSeconds: 1500,
		Outcome: &outcome, Device: models.DevicePhone, CreatedAt: old, UpdatedAt: ended,
	}
	if _, err := hub.Service.Apply(context.Background(), Changes{Sessions: []models.Session{walk}}, true); err != nil {
		t.Fatal(err)
	}
	once(t, client)
	got := rows[models.Session](t, laptop, "id = ?", walk.ID)
	if len(got) != 1 || !got[0].UpdatedAt.Equal(walk.UpdatedAt) {
		t.Fatalf("the late pomodoro of the phone: %+v", got)
	}

	deleted := models.SyncTombstone{Table: "sessions", RowID: walk.ID.String(), DeletedAt: time.Now().UTC().Add(-time.Minute)}
	if res, err := hub.Service.Apply(context.Background(), Changes{Tombstones: []models.SyncTombstone{deleted}}, true); err != nil || res.Deleted != 1 {
		t.Fatalf("delete on the server: %+v %v", res, err)
	}
	once(t, client)
	if got := rows[models.Session](t, laptop, "id = ?", walk.ID); len(got) != 0 {
		t.Fatalf("the deleted pomodoro stays on the laptop: %+v", got)
	}
}

func TestLaptopActivityAndServerActivityMeet(t *testing.T) {
	laptop, hub, client := laptopAndHub(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	segment := func(source string, from time.Duration, activity string) models.ActivitySegment {
		return models.ActivitySegment{
			ID: uuid.New(), StartedAt: now.Add(from), EndedAt: now.Add(from + time.Minute), Kind: models.ActivityUseful,
			Activity: activity, Source: source, CreatedAt: now, UpdatedAt: now,
		}
	}
	mine, history, gym := segment(ownSegments, -time.Hour, "Программирование"), segment(ownSegments, -48*time.Hour, "Английский"), segment("offline", -2*time.Hour, "Зал")
	for svc, list := range map[*Service][]models.ActivitySegment{laptop: {mine}, hub.Service: {history}} {
		if err := svc.DB.Create(&list).Error; err != nil {
			t.Fatal(err)
		}
	}
	once(t, client)
	if err := hub.Service.DB.Create(&gym).Error; err != nil {
		t.Fatal(err)
	}
	once(t, client)
	for where, svc := range map[string]*Service{"laptop": laptop, "server": hub.Service} {
		if got := rows[models.ActivitySegment](t, svc, "1 = 1"); len(got) != 3 {
			t.Fatalf("%s has %d segments, want 3: %+v", where, len(got), got)
		}
	}

	if err := laptop.DB.Model(&models.ActivitySegment{}).Where("id = ?", mine.ID).
		Updates(map[string]any{"activity": "Работа", "ended_at": now, "updated_at": now.Add(time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	once(t, client)
	got := rows[models.ActivitySegment](t, hub.Service, "id = ?", mine.ID)
	if len(got) != 1 || got[0].Activity != "Работа" || !got[0].EndedAt.Equal(now) {
		t.Fatalf("the corrected segment on the server: %+v", got)
	}
}

func TestServerSettingsWinOverTheDefaults(t *testing.T) {
	laptop, hub, client := laptopAndHub(t)
	mine := settingsOf(t, hub.Service)
	mine.FocusDurationSeconds, mine.DayBlocks = 1320, models.IntList{3, 3, 2}
	mine.Activity = models.ActivityConfig{Track: true, BrowserHistory: true}
	if err := hub.Service.DB.Save(&mine).Error; err != nil {
		t.Fatal(err)
	}
	once(t, client)
	got := settingsOf(t, laptop)
	if got.FocusDurationSeconds != 1320 || len(got.DayBlocks) != 3 || !got.Activity.Track || got.Activity.AutoFocus {
		t.Fatalf("the laptop started with %+v", got)
	}

	shown := false
	got.Activity.AutoFocus, got.Activity.Plaque = true, &shown
	if err := laptop.DB.Save(&got).Error; err != nil {
		t.Fatal(err)
	}
	once(t, client)
	if at := settingsOf(t, hub.Service); !at.Activity.AutoFocus || at.Activity.Plaque == nil || *at.Activity.Plaque {
		t.Fatalf("the change of the laptop on the server: %+v", at.Activity)
	}
}
