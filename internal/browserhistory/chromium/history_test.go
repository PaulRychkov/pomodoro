package chromium

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3/driver"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
)

const (
	transitionLink           = 0
	transitionTyped          = 1
	transitionAutoSubframe   = 3
	transitionManualSubframe = 4
	qualifierChainEnd        = 0x20000000
	qualifierServerRedirect  = -0x80000000
)

type fixtureVisit struct {
	id         int64
	url        string
	title      string
	at         time.Time
	duration   time.Duration
	transition int64
	originator string
}

type fixtureHistory struct {
	t    *testing.T
	path string
	db   *sql.DB
	urls map[string]int64
}

func newFixtureHistory(t *testing.T, dir string, withOriginator bool) *fixtureHistory {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, historyFileName)
	db, err := driver.Open("file:" + filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	visitsTable := `CREATE TABLE visits(id INTEGER PRIMARY KEY, url INTEGER NOT NULL, visit_time INTEGER NOT NULL,
		from_visit INTEGER, transition INTEGER DEFAULT 0 NOT NULL, segment_id INTEGER, visit_duration INTEGER DEFAULT 0 NOT NULL`
	if withOriginator {
		visitsTable += `, originator_cache_guid TEXT`
	}
	visitsTable += `)`
	for _, stmt := range []string{
		`CREATE TABLE urls(id INTEGER PRIMARY KEY AUTOINCREMENT, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER DEFAULT 0 NOT NULL,
			typed_count INTEGER DEFAULT 0 NOT NULL, last_visit_time INTEGER NOT NULL DEFAULT 0, hidden INTEGER DEFAULT 0 NOT NULL)`,
		visitsTable,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return &fixtureHistory{t: t, path: path, db: db, urls: map[string]int64{}}
}

func (h *fixtureHistory) add(visits ...fixtureVisit) {
	h.t.Helper()
	for _, v := range visits {
		urlID, ok := h.urls[v.url]
		if !ok {
			res, err := h.db.Exec(`INSERT INTO urls(url, title, last_visit_time) VALUES (?, ?, ?)`, v.url, v.title, ToWebKit(v.at))
			if err != nil {
				h.t.Fatal(err)
			}
			urlID, _ = res.LastInsertId()
			h.urls[v.url] = urlID
		}
		columns, values := `id, url, visit_time, transition, visit_duration`, `?, ?, ?, ?, ?`
		args := []any{v.id, urlID, ToWebKit(v.at), v.transition, v.duration.Microseconds()}
		if v.originator != "" {
			columns, values = columns+`, originator_cache_guid`, values+`, ?`
			args = append(args, v.originator)
		}
		if _, err := h.db.Exec(`INSERT INTO visits(`+columns+`) VALUES (`+values+`)`, args...); err != nil {
			h.t.Fatal(err)
		}
	}
}

func TestWebKitTimeConversion(t *testing.T) {
	if got := FromWebKit(13253760000000000); !got.Equal(time.Date(2020, 12, 30, 0, 0, 0, 0, time.UTC)) || got.Location() != time.UTC {
		t.Fatalf("webkit 13253760000000000: %v", got)
	}
	if got := FromWebKit(unixEpochInWebKitMicros); !got.Equal(time.Unix(0, 0)) {
		t.Fatalf("unix epoch: %v", got)
	}
	if got := FromWebKit(0); !got.Equal(time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("webkit epoch: %v", got)
	}
	at := time.Date(2026, 12, 10, 9, 15, 30, 123456000, time.FixedZone("UTC+5", 5*3600))
	if back := FromWebKit(ToWebKit(at)); !back.Equal(at) {
		t.Fatalf("round trip: %v != %v", back, at)
	}
}

func TestTransitionNames(t *testing.T) {
	cases := map[int64]string{
		transitionLink:                               "link",
		transitionTyped | qualifierChainEnd:          "typed",
		transitionLink | qualifierServerRedirect:     "link",
		transitionManualSubframe | qualifierChainEnd: "manual_subframe",
		8:  "reload",
		10: "keyword_generated",
		42: "42",
	}
	for in, want := range cases {
		if got := TransitionName(in); got != want {
			t.Errorf("%d: got %q, want %q", in, got, want)
		}
	}
	if !IsSubframe(transitionAutoSubframe) || !IsSubframe(transitionManualSubframe|qualifierChainEnd) || IsSubframe(transitionTyped) {
		t.Fatal("subframe detection")
	}
}

func TestReadVisitsIncrementallyByTimeAndID(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	floor := ToWebKit(now.Add(-14 * 24 * time.Hour))
	h := newFixtureHistory(t, t.TempDir(), true)
	h.add(
		fixtureVisit{id: 1, url: "https://ancient.example/", at: now.AddDate(0, 0, -30)},
		fixtureVisit{id: 2, url: "https://go.dev/", title: "Go", at: now.Add(-3 * time.Hour), duration: 90 * time.Second, transition: transitionTyped | qualifierChainEnd},
		fixtureVisit{id: 3, url: "https://youtu.be/abc", title: "Talk - YouTube", at: now.Add(-2 * time.Hour), originator: "guid-phone"},
	)

	rows, cursor, err := ReadVisits(ctx, h.path, browserhistory.Cursor{}, floor)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != 2 || rows[1].ID != 3 {
		t.Fatalf("first read backfills only the window: %+v", rows)
	}
	if rows[0].URL != "https://go.dev/" || rows[0].Title != "Go" || rows[0].DurationMicros != 90_000_000 || TransitionName(rows[0].Transition) != "typed" || rows[0].OriginatorCacheGUID != "" {
		t.Fatalf("local row: %+v", rows[0])
	}
	if rows[1].OriginatorCacheGUID != "guid-phone" {
		t.Fatalf("synced row: %+v", rows[1])
	}
	if cursor != (browserhistory.Cursor{VisitTime: ToWebKit(now.Add(-2 * time.Hour)), VisitID: 3}) {
		t.Fatalf("cursor after the first read: %+v", cursor)
	}

	again, same, err := ReadVisits(ctx, h.path, cursor, floor)
	if err != nil || len(again) != 0 || same != cursor {
		t.Fatalf("nothing new must be read twice: %+v %+v %v", again, same, err)
	}

	h.add(
		fixtureVisit{id: 4, url: "https://habr.com/", at: now.Add(-time.Hour)},
		fixtureVisit{id: 5, url: "https://www.youtube.com/watch?v=late", title: "Late sync", at: now.Add(-5 * time.Hour), originator: "guid-phone"},
	)
	fresh, next, err := ReadVisits(ctx, h.path, cursor, floor)
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh) != 2 || fresh[0].ID != 5 || fresh[1].ID != 4 {
		t.Fatalf("a new visit and a late synced visit with an older time must both be read: %+v", fresh)
	}
	if next != (browserhistory.Cursor{VisitTime: ToWebKit(now.Add(-time.Hour)), VisitID: 5}) {
		t.Fatalf("cursor after the second read: %+v", next)
	}
}

func TestReadVisitsAfterHistoryWasCleared(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	h := newFixtureHistory(t, t.TempDir(), true)
	h.add(fixtureVisit{id: 1, url: "https://example.com/", at: now.Add(-48 * time.Hour), originator: "guid-pc"})
	stale := browserhistory.Cursor{VisitTime: ToWebKit(now.Add(-time.Hour)), VisitID: 5000}
	rows, next, err := ReadVisits(ctx, h.path, stale, ToWebKit(now.Add(-14*24*time.Hour)))
	if err != nil || len(rows) != 1 || next.VisitID != 1 || next.VisitTime != stale.VisitTime {
		t.Fatalf("an id cursor beyond the newest visit must restart from the window: %+v %+v %v", rows, next, err)
	}
}

func TestReadVisitsWithoutOriginatorColumn(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	h := newFixtureHistory(t, t.TempDir(), false)
	h.add(fixtureVisit{id: 1, url: "https://example.com/", title: "Example", at: now.Add(-time.Hour)})
	rows, _, err := ReadVisits(context.Background(), h.path, browserhistory.Cursor{}, ToWebKit(now.Add(-24*time.Hour)))
	if err != nil || len(rows) != 1 || rows[0].OriginatorCacheGUID != "" || rows[0].Title != "Example" {
		t.Fatalf("old schema: %+v %v", rows, err)
	}
}

func TestReadVisitsCopiesTheJournalAndFailsWithoutHistory(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	h := newFixtureHistory(t, t.TempDir(), true)
	h.add(fixtureVisit{id: 1, url: "https://example.com/", at: now.Add(-time.Hour)})
	if err := os.WriteFile(h.path+"-journal", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	rows, _, err := ReadVisits(context.Background(), h.path, browserhistory.Cursor{}, ToWebKit(now.Add(-24*time.Hour)))
	if err != nil || len(rows) != 1 {
		t.Fatalf("history with an empty journal: %+v %v", rows, err)
	}
	if _, _, err := ReadVisits(context.Background(), filepath.Join(t.TempDir(), "missing", historyFileName), browserhistory.Cursor{}, 0); err == nil {
		t.Fatal("a missing history file must be an error")
	}
}
