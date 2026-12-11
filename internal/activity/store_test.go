package activity

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"

	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
)

func TestGormStoreOnSQLite(t *testing.T) {
	db, err := gorm.Open(gormlite.Open("file:"+filepath.Join(t.TempDir(), "p.db")), &gorm.Config{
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
	var settings models.Settings
	if err := db.First(&settings).Error; err != nil {
		t.Fatal(err)
	}
	settings.Activity = models.ActivityConfig{Track: true, AutoFocus: true}
	if err := db.Save(&settings).Error; err != nil {
		t.Fatal(err)
	}
	var reloaded models.Settings
	if err := db.First(&reloaded).Error; err != nil || !reloaded.Activity.Track || !reloaded.Activity.AutoFocus || reloaded.Activity.AutoBreak {
		t.Fatalf("activity settings round trip: %+v %v", reloaded.Activity, err)
	}

	st := GormStore{DB: db}
	ctx := context.Background()
	sid := uuid.New()
	seg := &models.ActivitySegment{
		ID: uuid.New(), StartedAt: t0, EndedAt: t0.Add(3 * time.Minute), Kind: models.ActivityIdle,
		Activity: "Работа с ИИ и другое", App: "code", SessionID: &sid, PausedSession: true, Source: "laptop",
	}
	if err := st.SaveSegment(ctx, seg); err != nil {
		t.Fatal(err)
	}
	seg.EndedAt = t0.Add(5 * time.Minute)
	if err := st.SaveSegment(ctx, seg); err != nil {
		t.Fatal(err)
	}
	old := &models.ActivitySegment{ID: uuid.New(), StartedAt: t0.AddDate(-1, 0, 0), EndedAt: t0.AddDate(-1, 0, 0).Add(time.Minute), Kind: models.ActivityRest, Source: "laptop"}
	if err := st.SaveSegment(ctx, old); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListSegments(ctx, t0.Add(-time.Hour), t0.Add(time.Hour))
	if err != nil || len(got) != 1 || got[0].Seconds() != 300 || !got[0].PausedSession || *got[0].SessionID != sid {
		t.Fatalf("list: %+v %v", got, err)
	}
	if err := st.PruneSegments(ctx, t0.AddDate(0, -6, 0)); err != nil {
		t.Fatal(err)
	}
	all, _ := st.ListSegments(ctx, t0.AddDate(-2, 0, 0), t0.Add(time.Hour))
	if len(all) != 1 {
		t.Fatalf("prune must remove old segments, left %d", len(all))
	}
	svc := Service{Store: st, Now: func() time.Time { return t0 }}
	r, err := svc.Report(ctx, t0.Local().Format("2006-01-02"))
	if err != nil || r.Totals.Idle != 300 || len(r.InactiveScreen) != 1 {
		t.Fatalf("report %+v %v", r, err)
	}
	if _, err := svc.Report(ctx, "09.12.2026"); err != ErrBadDate {
		t.Fatalf("bad date must be rejected, got %v", err)
	}
	work := &models.ActivitySegment{
		ID: uuid.New(), StartedAt: t0.Add(5 * time.Minute), EndedAt: t0.Add(12 * time.Minute), Kind: models.ActivityRemote,
		Activity: "Работа", App: "msrdc", SessionID: &sid, Source: "laptop",
	}
	if err := st.SaveSegment(ctx, work); err != nil {
		t.Fatal(err)
	}
	mine, err := st.ListSessionSegments(ctx, sid)
	if err != nil || len(mine) != 2 {
		t.Fatalf("segments of the session: %+v %v", mine, err)
	}
	sa, err := svc.Session(ctx, sid)
	if err != nil || sa.Useful != 420 || len(sa.Activities) != 1 || sa.Activities[0].Activity != "Работа" {
		t.Fatalf("session activity must hold only useful time: %+v %v", sa, err)
	}
	science := &models.ActivitySegment{
		ID: uuid.New(), StartedAt: t0.Add(20 * time.Minute), EndedAt: t0.Add(30 * time.Minute), Kind: models.ActivityUnplanned,
		Category: CategoryScience, Activity: "Научпоп", Topic: "Спортивная медицина / Реабилитация плеча",
		Detail: "Просмотр на YouTube полезного видео: Плечо", App: "chrome", Source: "laptop",
	}
	if err := st.SaveSegment(ctx, science); err != nil {
		t.Fatal(err)
	}
	back, err := st.ListSegments(ctx, t0.Add(20*time.Minute), t0.Add(30*time.Minute))
	if err != nil || len(back) != 1 || back[0].Kind != models.ActivityUnplanned || back[0].Topic != science.Topic || back[0].Detail != science.Detail {
		t.Fatalf("unplanned segment with topic and detail round trip: %+v %v", back, err)
	}
}
