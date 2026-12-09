package chromium

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	migrationssqlite "github.com/PaulRychkov/pomodoro/internal/migrate/migrations_sqlite"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/sqlitemigrate"
)

type countingStore struct {
	browserhistory.GormStore
	cursorReads int
}

func (s *countingStore) Cursor(ctx context.Context, key browserhistory.SourceKey) (browserhistory.Cursor, error) {
	s.cursorReads++
	return s.GormStore.Cursor(ctx, key)
}

func openStore(t *testing.T) *countingStore {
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
	return &countingStore{GormStore: browserhistory.GormStore{DB: db}}
}

func chromeProfileDir(localAppData, profile string) string {
	return filepath.Join(localAppData, "Google", "Chrome", "User Data", profile)
}

func TestFindProfilesOfChromeAndEdge(t *testing.T) {
	root := t.TempDir()
	newFixtureHistory(t, chromeProfileDir(root, "Profile 1"), true)
	newFixtureHistory(t, chromeProfileDir(root, "Default"), true)
	newFixtureHistory(t, chromeProfileDir(root, "System Profile"), true)
	newFixtureHistory(t, filepath.Join(root, "Microsoft", "Edge", "User Data", "Default"), true)
	if err := os.MkdirAll(chromeProfileDir(root, "Profile 3"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := FindProfiles(DefaultBrowsers(root))
	want := []Profile{
		{Browser: "chrome", Name: "Default", HistoryPath: filepath.Join(chromeProfileDir(root, "Default"), "History")},
		{Browser: "chrome", Name: "Profile 1", HistoryPath: filepath.Join(chromeProfileDir(root, "Profile 1"), "History")},
		{Browser: "edge", Name: "Default", HistoryPath: filepath.Join(root, "Microsoft", "Edge", "User Data", "Default", "History")},
	}
	if len(got) != len(want) {
		t.Fatalf("profiles: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("profile %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if DefaultBrowsers("") != nil || FindProfiles(DefaultBrowsers(filepath.Join(root, "nowhere"))) != nil {
		t.Fatal("no local app data means no browsers")
	}
}

func TestCollectorStoresVisitsOnceAcrossComputers(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	phoneVideo := fixtureVisit{url: "https://m.youtube.com/watch?v=phone1", title: "(1) Phone video - YouTube", at: now.Add(-4 * time.Hour), duration: 5 * time.Minute, originator: "guid-phone"}

	laptopRoot := t.TempDir()
	laptop := newFixtureHistory(t, chromeProfileDir(laptopRoot, "Profile 1"), true)
	video := phoneVideo
	video.id = 4
	laptop.add(
		fixtureVisit{id: 1, url: "https://go.dev/doc/", title: "Documentation", at: now.Add(-6 * time.Hour), duration: 2 * time.Minute, transition: transitionTyped | qualifierChainEnd},
		fixtureVisit{id: 2, url: "chrome://settings/", at: now.Add(-5 * time.Hour)},
		fixtureVisit{id: 3, url: "https://ads.example/frame", at: now.Add(-5 * time.Hour), transition: transitionAutoSubframe},
		video,
		fixtureVisit{id: 5, url: "https://old.example/", at: now.AddDate(0, 0, -20)},
	)
	store := openStore(t)
	collector := NewCollector(Options{Browsers: DefaultBrowsers(laptopRoot), DeviceID: "LAPTOP"}, store, func() bool { return true }, nil)
	collector.now = func() time.Time { return now }

	saved, err := collector.Collect(ctx)
	if err != nil || saved != 2 {
		t.Fatalf("first collect must keep the typed page and the synced video only: %d %v", saved, err)
	}
	day, err := store.ListVisits(ctx, now.Add(-24*time.Hour), now)
	if err != nil || len(day) != 2 {
		t.Fatalf("stored visits: %+v %v", day, err)
	}
	local, synced := day[0], day[1]
	if local.URL != "https://go.dev/doc/" || local.Origin != models.BrowserVisitLocal || local.DeviceID != "LAPTOP" || local.Browser != "chrome" ||
		local.Profile != "Profile 1" || local.DurationSeconds != 120 || local.Transition != "typed" || local.Domain != "go.dev" {
		t.Fatalf("local visit: %+v", local)
	}
	if synced.Origin != models.BrowserVisitSynced || synced.OriginDevice != "guid-phone" || !synced.VisitedAt.Equal(phoneVideo.at) || synced.Domain != "youtube.com" {
		t.Fatalf("synced visit: %+v", synced)
	}
	cursor, err := store.Cursor(ctx, browserhistory.SourceKey{DeviceID: "LAPTOP", Browser: "chrome", Profile: "Profile 1"})
	if err != nil || cursor.VisitID != 4 || cursor.VisitTime != ToWebKit(now.Add(-4*time.Hour)) {
		t.Fatalf("cursor must cover every read row in the window, skipped ones too: %+v %v", cursor, err)
	}

	reads := store.cursorReads
	if saved, err := collector.Collect(ctx); err != nil || saved != 0 || store.cursorReads != reads {
		t.Fatalf("an unchanged history file must not be read again: %d %v reads=%d", saved, err, store.cursorReads-reads)
	}
	collector.now = func() time.Time { return now.Add(unchangedRereadDelay) }
	if saved, err := collector.Collect(ctx); err != nil || saved != 0 || store.cursorReads != reads+1 {
		t.Fatalf("an unchanged file is still reread after a while: %d %v reads=%d", saved, err, store.cursorReads-reads)
	}

	laptop.add(fixtureVisit{id: 6, url: "https://habr.com/ru/articles/1/", title: "Article", at: now.Add(-10 * time.Minute)})
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(laptop.path, later, later); err != nil {
		t.Fatal(err)
	}
	if saved, err := collector.Collect(ctx); err != nil || saved != 1 {
		t.Fatalf("a changed history file must be read incrementally: %d %v", saved, err)
	}

	desktopRoot := t.TempDir()
	desktop := newFixtureHistory(t, filepath.Join(desktopRoot, "Google", "Chrome", "User Data", "Default"), true)
	desktopVideo := phoneVideo
	desktopVideo.id = 77
	desktop.add(desktopVideo, fixtureVisit{id: 78, url: "https://pkg.go.dev/", at: now.Add(-time.Hour)})
	other := NewCollector(Options{Browsers: DefaultBrowsers(desktopRoot), DeviceID: "DESKTOP"}, store, nil, nil)
	other.now = func() time.Time { return now }
	if saved, err := other.Collect(ctx); err != nil || saved != 1 {
		t.Fatalf("the phone visit synced to a second computer must not be stored twice: %d %v", saved, err)
	}
	all, err := store.ListVisits(ctx, now.Add(-24*time.Hour), now.Add(time.Hour))
	if err != nil || len(all) != 4 {
		t.Fatalf("visits after two computers: %+v %v", all, err)
	}
}

func TestCollectorReadsNothingWhenSwitchedOff(t *testing.T) {
	root := t.TempDir()
	h := newFixtureHistory(t, chromeProfileDir(root, "Default"), true)
	h.add(fixtureVisit{id: 1, url: "https://example.com/", at: time.Now().Add(-time.Hour)})
	store := openStore(t)
	enabled := false
	collector := NewCollector(Options{Browsers: DefaultBrowsers(root), DeviceID: "LAPTOP"}, store, func() bool { return enabled }, nil)

	collector.collectIfEnabled(context.Background())
	if store.cursorReads != 0 {
		t.Fatalf("history must not be read while the setting is off: %d reads", store.cursorReads)
	}
	visits, err := store.ListVisits(context.Background(), time.Now().Add(-24*time.Hour), time.Now())
	if err != nil || len(visits) != 0 {
		t.Fatalf("nothing stored while off: %+v %v", visits, err)
	}

	enabled = true
	collector.collectIfEnabled(context.Background())
	visits, err = store.ListVisits(context.Background(), time.Now().Add(-24*time.Hour), time.Now())
	if err != nil || len(visits) != 1 {
		t.Fatalf("switched on again: %+v %v", visits, err)
	}
}
