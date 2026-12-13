package activity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type flakySegments struct {
	memSegments
	down    bool
	refuses uuid.UUID
	saves   int
}

var errNoConnection = errors.New("failed to connect")

func (f *flakySegments) SaveSegment(ctx context.Context, s *models.ActivitySegment) error {
	f.saves++
	if f.down {
		return errNoConnection
	}
	if s.ID == f.refuses {
		return errors.New("violates check constraint")
	}
	return f.memSegments.SaveSegment(ctx, s)
}

func (f *flakySegments) ListSegments(ctx context.Context, from, to time.Time) ([]models.ActivitySegment, error) {
	if f.down {
		return nil, errNoConnection
	}
	return f.memSegments.ListSegments(ctx, from, to)
}

func segmentAt(start, minutes int) *models.ActivitySegment {
	from := t0.Add(time.Duration(start) * time.Minute)
	return &models.ActivitySegment{
		ID: uuid.New(), StartedAt: from, EndedAt: from.Add(time.Duration(minutes) * time.Minute),
		Kind: models.ActivityUseful, Activity: "Английский", App: "chrome", Topic: "Глаголы", Detail: "Упражнение", Source: "laptop",
	}
}

func TestSpoolKeepsSegmentsThroughAnOutageAndARestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "spool.json")
	db := &flakySegments{}
	s := NewSpool(path, nil)
	s.Attach(db)

	before := segmentAt(0, 5)
	if err := s.SaveSegment(ctx, before); err != nil || s.Pending() != 0 || len(db.rows) != 1 {
		t.Fatalf("a reachable database takes the segment at once: %v pending %d rows %d", err, s.Pending(), len(db.rows))
	}

	db.down = true
	lost := segmentAt(5, 1)
	if err := s.SaveSegment(ctx, lost); err != nil {
		t.Fatal(err)
	}
	lost.EndedAt = lost.StartedAt.Add(9 * time.Minute)
	if err := s.SaveSegment(ctx, lost); err != nil {
		t.Fatal(err)
	}
	next := segmentAt(14, 3)
	if err := s.SaveSegment(ctx, next); err != nil {
		t.Fatal(err)
	}
	if s.Pending() != 2 || db.saves != 2 {
		t.Fatalf("during an outage the tracker must not wait for the database: pending %d, attempts %d", s.Pending(), db.saves)
	}
	s.Flush(ctx)
	if s.Pending() != 2 {
		t.Fatalf("nothing may be dropped while the database is away, left %d", s.Pending())
	}

	restarted := NewSpool(path, nil)
	if restarted.Pending() != 2 {
		t.Fatalf("segments must survive a restart, got %d", restarted.Pending())
	}
	offline, err := restarted.ListSegments(ctx, t0, t0.Add(time.Hour))
	if err != nil || len(offline) != 2 || offline[0].Seconds() != 540 {
		t.Fatalf("without a database the report is built from the spool: %+v %v", offline, err)
	}
	db.down = false
	restarted.Attach(db)
	merged, err := restarted.ListSegments(ctx, t0, t0.Add(time.Hour))
	if err != nil || len(merged) != 3 || !merged[0].StartedAt.Equal(before.StartedAt) {
		t.Fatalf("stored and waiting segments in one list: %+v %v", merged, err)
	}
	restarted.Flush(ctx)
	if restarted.Pending() != 0 || len(db.rows) != 3 {
		t.Fatalf("pending %d, rows %d", restarted.Pending(), len(db.rows))
	}
	if got := db.rows[lost.ID]; got.Seconds() != 540 || got.Detail != "Упражнение" || got.CreatedAt.IsZero() {
		t.Fatalf("the latest version of the segment must arrive: %+v", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("an empty spool leaves no file: %v", err)
	}
}

func TestSpoolDropsOnlyWhatALiveDatabaseRefuses(t *testing.T) {
	ctx := context.Background()
	db := &flakySegments{down: true}
	s := NewSpool(filepath.Join(t.TempDir(), "spool.json"), nil)
	s.Attach(db)
	bad, good := segmentAt(0, 1), segmentAt(1, 1)
	db.refuses = bad.ID
	for _, seg := range []*models.ActivitySegment{bad, good} {
		if err := s.SaveSegment(ctx, seg); err != nil {
			t.Fatal(err)
		}
	}
	db.down = false
	s.Flush(ctx)
	if _, ok := db.rows[good.ID]; !ok || s.Pending() != 0 {
		t.Fatalf("one refused segment must not block the rest: pending %d rows %v", s.Pending(), db.rows)
	}
}

func TestSpoolSetsACorruptFileAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spool.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := NewSpool(path, nil); s.Pending() != 0 {
		t.Fatalf("pending %d", s.Pending())
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Fatalf("the corrupt file must be kept aside: %v", err)
	}
}

func TestStandbyTrackerWritesTheDayWithoutABackend(t *testing.T) {
	dir := t.TempDir()
	known := NewMemory(filepath.Join(dir, "memory.json"), nil)
	if known.StandbyConfig().Track {
		t.Fatal("nothing is tracked until the user has switched tracking on")
	}
	known.KeepConfig(models.ActivityConfig{Track: true, AutoFocus: true, AutoBreak: true})
	live := RememberingCatalog{Catalog: &fakeCatalog{tree: liveTree()}, Memory: known}
	if _, err := live.Tree(context.Background()); err != nil {
		t.Fatal(err)
	}

	memory := NewMemory(filepath.Join(dir, "memory.json"), nil)
	if cfg := memory.StandbyConfig(); !cfg.Track || cfg.AutoFocus || cfg.AutoBreak {
		t.Fatalf("standby only watches: %+v", cfg)
	}
	agent := &fakeAgent{verdict: Verdict{Kind: models.ActivityUseful, Category: CategoryEnglish, NodeID: "topic-en", Detector: DetectorAgent}}
	h := newHarness(agent)
	spool := NewSpool(filepath.Join(dir, "spool.json"), nil)
	h.tracker.deps.Control = StandbyControl{}
	h.tracker.deps.Catalog = StandbyCatalog{Memory: memory, RemoteWork: "Работа"}
	h.tracker.deps.Store = spool
	h.tracker.deps.Settings = memory.StandbyConfig
	h.window("chrome", "Irregular verbs")
	h.run(5*time.Minute, true)
	h.tracker.closeSegment(context.Background(), h.now)

	segs, err := spool.ListSegments(context.Background(), t0, h.now.Add(time.Minute))
	if err != nil || len(segs) == 0 {
		t.Fatalf("segments %v %v", segs, err)
	}
	last := segs[len(segs)-1]
	if last.Kind != models.ActivityUseful || last.Activity != "Английский" || last.TaskExternalID == nil || *last.TaskExternalID != "task-en" {
		t.Fatalf("the remembered tree must name the activity: %+v", last)
	}
	if b, name := (StandbyCatalog{Memory: memory}).RemoteBinding(context.Background()); name != "" || b.Task != nil {
		t.Fatalf("unnamed remote work has no node: %+v %q", b, name)
	}
	if b, name := (StandbyCatalog{Memory: memory, RemoteWork: "работа"}).RemoteBinding(context.Background()); name != "Работа" || b.Label == nil {
		t.Fatalf("remote work is found in the remembered tree: %+v %q", b, name)
	}
}

func TestCatalogFallsBackToTheRememberedTree(t *testing.T) {
	inner := &fakeCatalog{tree: liveTree()}
	c := RememberingCatalog{Catalog: inner, Memory: NewMemory("", nil)}
	if tree, err := c.Tree(context.Background()); err != nil || len(tree) != len(liveTree()) {
		t.Fatalf("%v %v", tree, err)
	}
	inner.tree = nil
	if tree, err := c.Tree(context.Background()); err != nil || len(tree) != len(liveTree()) {
		t.Fatalf("an unreachable task service must not empty the tree: %v %v", tree, err)
	}
}
