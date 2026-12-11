package activity

import (
	"context"
	"errors"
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

func at(h, m int) time.Time {
	return time.Date(2026, 12, 11, h, m, 0, 0, time.UTC)
}

func laptopSeg(kind, activity string, from, to time.Time) models.ActivitySegment {
	return models.ActivitySegment{ID: uuid.New(), StartedAt: from, EndedAt: to, Kind: kind, Activity: activity, App: "code", Source: SourceLaptop}
}

func gymBatch() OfflineBatch {
	return OfflineBatch{
		Source: "bot-gym", From: at(0, 0), To: at(24, 0),
		Segments: []OfflineSegment{
			{StartedAt: at(15, 59), EndedAt: at(16, 29), Kind: models.ActivityUnplanned, Category: "logistics", Activity: "Дорога в зал"},
			{StartedAt: at(16, 29), EndedAt: at(17, 16), Kind: models.ActivityUseful, Category: "sport", Activity: "Тренировка: силовая", App: "Mi Fitness", TaskID: "task-gym"},
			{StartedAt: at(17, 16), EndedAt: at(17, 46), Kind: models.ActivityUnplanned, Category: "logistics", Activity: "Дорога из зала"},
		},
	}
}

func TestReportCountsTheWorkoutAsUsefulAndTheRoadAsUnplanned(t *testing.T) {
	sid := uuid.New()
	idle := laptopSeg(models.ActivityIdle, "", at(16, 0), at(18, 0))
	idle.SessionID = &sid
	idle.PausedSession = true
	segs := append([]models.ActivitySegment{
		laptopSeg(models.ActivityUseful, "Код", at(15, 0), at(16, 0)),
		idle,
	}, gymBatch().segments()...)

	r := BuildReport("2026-12-11", at(0, 0), at(24, 0), segs)

	if r.Totals.Useful != (60+47)*60 {
		t.Fatalf("useful %d", r.Totals.Useful)
	}
	if r.Totals.Unplanned != (29+30)*60 {
		t.Fatalf("road must count as unplanned and yield to the laptop work before 16:00: %d", r.Totals.Unplanned)
	}
	if r.Totals.Idle != 14*60 {
		t.Fatalf("only the time after the trip stays an inactive screen: %d", r.Totals.Idle)
	}
	if len(r.InactiveScreen) != 1 || !r.InactiveScreen[0].From.Equal(at(17, 46)) || !r.InactiveScreen[0].To.Equal(at(18, 0)) {
		t.Fatalf("inactive screen %+v", r.InactiveScreen)
	}
	if r.Segments != 5 {
		t.Fatalf("segments %d", r.Segments)
	}
	found := false
	for _, a := range r.Activities {
		if a.Activity == "Тренировка: силовая" && a.Kind == models.ActivityUseful && a.Seconds == 47*60 {
			found = true
		}
	}
	if !found {
		t.Fatalf("workout missing from activities: %+v", r.Activities)
	}
	for _, a := range r.Apps {
		if a.App == "Mi Fitness" || a.App == "" {
			t.Fatalf("offline segments are not apps: %+v", r.Apps)
		}
	}
}

func TestOverlayKeepsLaptopWorkOverOfflineSegments(t *testing.T) {
	segs := []models.ActivitySegment{
		laptopSeg(models.ActivityUseful, "Код", at(10, 0), at(10, 30)),
		{ID: uuid.New(), StartedAt: at(10, 15), EndedAt: at(11, 0), Kind: models.ActivityUnplanned, Activity: "Дорога в зал", Source: "bot-gym"},
	}
	out := Overlay(segs)
	if len(out) != 2 || out[1].Source != "bot-gym" || !out[1].StartedAt.Equal(at(10, 30)) {
		t.Fatalf("overlay %+v", out)
	}
}

func TestLiveStatusIgnoresOfflineSegments(t *testing.T) {
	now := at(17, 0)
	segs := []models.ActivitySegment{
		laptopSeg(models.ActivityIdle, "", at(16, 0), now),
		{ID: uuid.New(), StartedAt: at(16, 29), EndedAt: now.Add(time.Minute), Kind: models.ActivityUseful, Activity: "Тренировка", Source: "bot-gym"},
	}
	st := statusFromSegments(segs, now)
	if st.Kind != models.ActivityIdle {
		t.Fatalf("live status must come from the laptop: %+v", st)
	}
}

func TestReplaceOfflineOnSQLite(t *testing.T) {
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
	st := GormStore{DB: db}
	ctx := context.Background()
	laptop := laptopSeg(models.ActivityIdle, "", at(16, 0), at(18, 0))
	if err := st.SaveSegment(ctx, &laptop); err != nil {
		t.Fatal(err)
	}
	open := OfflineBatch{Source: "bot-gym", From: at(0, 0), To: at(24, 0), Segments: []OfflineSegment{
		{StartedAt: at(15, 59), EndedAt: at(16, 40), Kind: models.ActivityUnplanned, Activity: "Сборы и тренировка"},
	}}
	if n, err := st.ReplaceOffline(ctx, open); err != nil || n != 1 {
		t.Fatalf("first replace %d %v", n, err)
	}
	if n, err := st.ReplaceOffline(ctx, gymBatch()); err != nil || n != 3 {
		t.Fatalf("second replace %d %v", n, err)
	}
	if n, err := st.ReplaceOffline(ctx, gymBatch()); err != nil || n != 3 {
		t.Fatalf("repeated replace %d %v", n, err)
	}
	segs, err := st.ListSegments(ctx, at(0, 0), at(24, 0))
	if err != nil {
		t.Fatal(err)
	}
	var offline, laptopCount int
	for _, s := range segs {
		if IsLaptopSegment(s) {
			laptopCount++
			continue
		}
		offline++
		if s.Activity == "Сборы и тренировка" {
			t.Fatal("the provisional segment must be replaced")
		}
		if s.Activity == "Тренировка: силовая" && (s.TaskExternalID == nil || *s.TaskExternalID != "task-gym") {
			t.Fatalf("the workout keeps its task: %+v", s)
		}
	}
	if offline != 3 || laptopCount != 1 {
		t.Fatalf("offline %d laptop %d", offline, laptopCount)
	}
}

func TestOfflineBatchValidation(t *testing.T) {
	cases := map[string]struct {
		b    OfflineBatch
		want error
	}{
		"laptop source": {OfflineBatch{Source: SourceLaptop, From: at(0, 0), To: at(24, 0)}, ErrOfflineSource},
		"empty source":  {OfflineBatch{From: at(0, 0), To: at(24, 0)}, ErrOfflineSource},
		"reversed":      {OfflineBatch{Source: "x", From: at(24, 0), To: at(0, 0)}, ErrOfflineWindow},
		"outside": {OfflineBatch{Source: "x", From: at(10, 0), To: at(12, 0), Segments: []OfflineSegment{
			{StartedAt: at(9, 0), EndedAt: at(10, 30), Kind: models.ActivityUseful},
		}}, ErrOfflineSegment},
		"idle kind": {OfflineBatch{Source: "x", From: at(10, 0), To: at(12, 0), Segments: []OfflineSegment{
			{StartedAt: at(10, 0), EndedAt: at(10, 30), Kind: models.ActivityIdle},
		}}, ErrOfflineSegment},
	}
	for name, c := range cases {
		if err := c.b.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v want %v", name, err, c.want)
		}
	}
	if err := gymBatch().Validate(); err != nil {
		t.Fatal(err)
	}
}
