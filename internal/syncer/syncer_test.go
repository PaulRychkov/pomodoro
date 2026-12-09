package syncer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"go.uber.org/zap"
	"gorm.io/gorm"

	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
)

func TestIncomingSettingsKeepLocalActivityTracking(t *testing.T) {
	db, err := gorm.Open(gormlite.Open("file:"+filepath.Join(t.TempDir(), "s.db")), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
		t.Fatal(err)
	}
	var local models.Settings
	if err := db.First(&local).Error; err != nil {
		t.Fatal(err)
	}
	local.Activity = models.ActivityConfig{Track: true, AutoFocus: true}
	if err := db.Save(&local).Error; err != nil {
		t.Fatal(err)
	}

	var phone map[string]any
	raw, _ := json.Marshal(local)
	_ = json.Unmarshal(raw, &phone)
	delete(phone, "activity")
	phone["window_share_percent"] = 50
	phone["updated_at"] = time.Now().UTC().Add(time.Hour)
	payload, _ := json.Marshal(map[string]any{"settings": []any{phone}})
	var in Changes
	if err := json.Unmarshal(payload, &in); err != nil {
		t.Fatalf("unmarshal %s: %v", payload, err)
	}

	svc := &Service{DB: db, Log: zap.NewNop()}
	res, err := svc.Apply(context.Background(), in, false)
	if err != nil || res.Upserted != 1 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	var got models.Settings
	if err := db.First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.WindowSharePercent != 50 {
		t.Fatalf("the newer phone settings must apply: %+v", got)
	}
	if !got.Activity.Track || !got.Activity.AutoFocus {
		t.Fatalf("activity tracking is a local setting and must survive sync: %+v", got.Activity)
	}
}

func TestSettingsPayloadCarriesUpdatedAt(t *testing.T) {
	s := models.DefaultSettings()
	s.WindowSharePercent = 34
	s.UpdatedAt = time.Date(2026, 7, 29, 12, 30, 0, 0, time.UTC)

	raw, err := json.Marshal(Changes{Settings: []SettingsPayload{{Settings: s, UpdatedAt: s.UpdatedAt}}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var back Changes
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Settings) != 1 {
		t.Fatalf("настройки потеряны при передаче: %s", raw)
	}
	got := back.Settings[0].settings()
	if !got.UpdatedAt.Equal(s.UpdatedAt) {
		t.Fatalf("updated_at потерян: got %v want %v (%s)", got.UpdatedAt, s.UpdatedAt, raw)
	}
	if got.WindowSharePercent != 34 {
		t.Fatalf("window_share_percent потерян: %+v", got)
	}
	if got.ID != 1 {
		t.Fatalf("id настроек должен быть 1, получено %d", got.ID)
	}
}
