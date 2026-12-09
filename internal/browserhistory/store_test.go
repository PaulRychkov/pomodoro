package browserhistory

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"

	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
)

func openMigratedSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(gormlite.Open("file:"+filepath.Join(t.TempDir(), "p.db")), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestGormStoreDedupesVisitsAcrossComputers(t *testing.T) {
	db := openMigratedSQLite(t)
	var settings models.Settings
	if err := db.First(&settings).Error; err != nil || !settings.Activity.BrowserHistory {
		t.Fatalf("an existing settings row without the flag must read browser_history=true: %+v %v", settings.Activity, err)
	}

	st := GormStore{DB: db}
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 6, 15, 30, 250000000, time.UTC)
	phoneVisit := func(device, profile string) models.BrowserVisit {
		v, ok := Normalize(models.BrowserVisit{
			VisitedAt: at, URL: "https://youtu.be/abc", Title: "Talk", OriginDevice: "guid-phone",
			DeviceID: device, Browser: "chrome", Profile: profile, Transition: "link",
		})
		if !ok {
			t.Fatal("fixture rejected")
		}
		return v
	}
	saved, err := st.SaveVisits(ctx, []models.BrowserVisit{phoneVisit("LAPTOP", "Profile 1")})
	if err != nil || saved != 1 {
		t.Fatalf("first save: %d %v", saved, err)
	}
	saved, err = st.SaveVisits(ctx, []models.BrowserVisit{phoneVisit("DESKTOP", "Default"), phoneVisit("LAPTOP", "Profile 1")})
	if err != nil || saved != 0 {
		t.Fatalf("the same synced visit seen on another computer must be ignored: %d %v", saved, err)
	}
	other, _ := Normalize(models.BrowserVisit{VisitedAt: at.Add(time.Second), URL: "https://go.dev/", DeviceID: "LAPTOP", Browser: "edge", Profile: "Default"})
	old, _ := Normalize(models.BrowserVisit{VisitedAt: at.AddDate(0, 0, -2), URL: "https://go.dev/", DeviceID: "LAPTOP", Browser: "edge", Profile: "Default"})
	if saved, err := st.SaveVisits(ctx, []models.BrowserVisit{other, old}); err != nil || saved != 2 {
		t.Fatalf("new visits: %d %v", saved, err)
	}
	if saved, err := st.SaveVisits(ctx, nil); err != nil || saved != 0 {
		t.Fatalf("empty batch: %d %v", saved, err)
	}

	day, err := st.ListVisits(ctx, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
	if err != nil || len(day) != 2 {
		t.Fatalf("visits of the day: %+v %v", day, err)
	}
	first := day[0]
	if !first.VisitedAt.Equal(at) || first.DeviceID != "LAPTOP" || first.Origin != models.BrowserVisitSynced || first.OriginDevice != "guid-phone" || first.Domain != "youtu.be" {
		t.Fatalf("stored visit: %+v", first)
	}
	if day[1].URL != "https://go.dev/" || day[1].Origin != models.BrowserVisitLocal {
		t.Fatalf("second visit: %+v", day[1])
	}

	key := SourceKey{DeviceID: "LAPTOP", Browser: "chrome", Profile: "Profile 1"}
	if c, err := st.Cursor(ctx, key); err != nil || c != (Cursor{}) {
		t.Fatalf("missing cursor: %+v %v", c, err)
	}
	if err := st.SaveCursor(ctx, key, Cursor{VisitTime: 100, VisitID: 7}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCursor(ctx, key, Cursor{VisitTime: 200, VisitID: 9}); err != nil {
		t.Fatal(err)
	}
	if c, err := st.Cursor(ctx, key); err != nil || c != (Cursor{VisitTime: 200, VisitID: 9}) {
		t.Fatalf("updated cursor: %+v %v", c, err)
	}
	if c, err := st.Cursor(ctx, SourceKey{DeviceID: "LAPTOP", Browser: "edge", Profile: "Profile 1"}); err != nil || c != (Cursor{}) {
		t.Fatalf("cursors are kept per browser and profile: %+v %v", c, err)
	}
}
