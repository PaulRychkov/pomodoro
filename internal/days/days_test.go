package days

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

var zone = time.FixedZone("UTC+5", 5*3600)

func clock(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, zone)
}

func TestStartOfTheDay(t *testing.T) {
	midnight := clock(14, 0, 0)
	evening := Awake{From: clock(13, 20, 0), To: clock(13, 23, 40)}
	for name, tc := range map[string]struct {
		known time.Time
		awake []Awake
		now   time.Time
		want  time.Time
	}{
		"the sleep of the band":             {known: clock(14, 2, 41), awake: []Awake{evening}, now: clock(14, 9, 0), want: clock(14, 2, 41)},
		"asleep before midnight":            {known: clock(13, 22, 30), now: clock(14, 9, 0), want: midnight},
		"a quiet evening":                   {now: clock(14, 1, 0), want: midnight},
		"still awake after midnight":        {awake: []Awake{evening, {From: clock(14, 0, 10), To: clock(14, 1, 30)}}, now: clock(14, 1, 31), want: clock(14, 6, 0)},
		"asleep, nobody woke up yet":        {awake: []Awake{evening, {From: clock(14, 0, 10), To: clock(14, 2, 30)}}, now: clock(14, 5, 31), want: clock(14, 2, 30)},
		"the night is known by its silence": {awake: []Awake{evening, {From: clock(14, 0, 10), To: clock(14, 2, 30)}, {From: clock(14, 9, 0), To: clock(14, 9, 30)}}, now: clock(14, 10, 0), want: clock(14, 2, 30)},
		"silence began before midnight":     {awake: []Awake{evening, {From: clock(14, 7, 0), To: clock(14, 8, 0)}}, now: clock(14, 10, 0), want: midnight},
		"no sleep at all":                   {awake: []Awake{evening, {From: clock(14, 0, 10), To: clock(14, 2, 30)}, {From: clock(14, 3, 0), To: clock(14, 8, 0)}}, now: clock(14, 10, 0), want: clock(14, 6, 0)},
	} {
		if got := startOf(midnight, tc.now, tc.known, tc.awake, 6*time.Hour); !got.Equal(tc.want) {
			t.Errorf("%s: the day starts at %s, want %s", name, got, tc.want)
		}
	}
}

func openCalendar(t *testing.T, now *time.Time) (*Calendar, *gorm.DB) {
	t.Helper()
	db, err := localdb.Open(filepath.Join(t.TempDir(), "days.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localdb.Close(db) })
	return &Calendar{DB: db, Location: zone, Now: func() time.Time { return *now }}, db
}

func work(t *testing.T, db *gorm.DB, from, to time.Time) {
	t.Helper()
	err := db.Create(&models.ActivitySegment{ID: uuid.New(), StartedAt: from, EndedAt: to, Kind: models.ActivityUseful, Source: models.SourceLaptop}).Error
	if err != nil {
		t.Fatal(err)
	}
}

func TestWorkAfterMidnightBelongsToTheDayBeforeTheSleep(t *testing.T) {
	now := clock(14, 1, 10)
	c, db := openCalendar(t, &now)
	work(t, db, clock(13, 20, 0), clock(13, 23, 50))
	work(t, db, clock(14, 0, 5), clock(14, 1, 10))
	if day := c.Of(now); day.Key != "2026-12-13" || !day.From.Equal(clock(13, 0, 0)) || !day.To.Equal(clock(14, 6, 0)) || day.Minute(now) != 24*60+70 {
		t.Fatalf("at ten past one it is still the thirteenth: %+v", day)
	}
	now = clock(14, 9, 0)
	if _, err := Save(context.Background(), db, []models.DayStart{{Date: "2026-12-14", StartsAt: clock(14, 2, 41), Source: "sleep"}}); err != nil {
		t.Fatal(err)
	}
	c.Forget()
	yesterday, err := c.On("2026-12-13")
	if err != nil || !yesterday.To.Equal(clock(14, 2, 41)) || !yesterday.Has(clock(14, 1, 10)) {
		t.Fatalf("the thirteenth ends with the sleep: %+v %v", yesterday, err)
	}
	if today := c.Of(now); today.Key != "2026-12-14" || !today.From.Equal(clock(14, 2, 41)) || today.Has(clock(14, 1, 10)) {
		t.Fatalf("the fourteenth begins with the sleep: %+v", today)
	}
	if _, err := c.On("14.12"); err == nil {
		t.Fatal("a malformed date is accepted")
	}
}

func TestOnlyAChangedStartIsWrittenAgain(t *testing.T) {
	now := clock(14, 9, 0)
	_, db := openCalendar(t, &now)
	save := func(at time.Time, stamp time.Time) int {
		t.Helper()
		n, err := Save(context.Background(), db, []models.DayStart{{Date: "2026-12-14", StartsAt: at, Source: "sleep", UpdatedAt: stamp}})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if save(clock(14, 2, 41), clock(14, 8, 0)) != 1 || save(clock(14, 2, 41), clock(14, 8, 30)) != 0 {
		t.Fatal("the same start must not travel again")
	}
	if save(clock(14, 2, 50), clock(14, 8, 10)) != 1 || save(clock(14, 2, 30), clock(14, 8, 5)) != 0 {
		t.Fatal("only a newer start replaces the saved one")
	}
	if _, err := Save(context.Background(), db, []models.DayStart{{Date: "14.12", StartsAt: clock(14, 2, 0)}}); err == nil {
		t.Fatal("a malformed date is saved")
	}
}
