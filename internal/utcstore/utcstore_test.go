package utcstore

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
)

type mark struct {
	ID     int `gorm:"primaryKey"`
	At     time.Time
	Maybe  *time.Time
	Hidden sql.NullTime
}

func open(t *testing.T) (*gorm.DB, *sql.DB) {
	t.Helper()
	dialector, raw, err := Open("file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "u.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	db, err := gorm.Open(dialector, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE marks (id integer PRIMARY KEY, at datetime NOT NULL, maybe datetime, hidden datetime)`); err != nil {
		t.Fatal(err)
	}
	return db, raw
}

func TestEveryZoneIsStoredAndComparedInUTC(t *testing.T) {
	db, raw := open(t)
	east := time.FixedZone("east", 5*3600)
	at := time.Date(2026, 12, 14, 1, 3, 52, 500_000_000, east)
	if err := db.Create(&mark{ID: 1, At: at, Maybe: &at}).Error; err != nil {
		t.Fatal(err)
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		return tx.Create(&mark{ID: 2, At: at.Add(time.Hour).UTC(), Hidden: sql.NullTime{Time: at, Valid: true}}).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := raw.QueryRow(`SELECT CAST(at AS blob) FROM marks WHERE id = 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-12-13T20:03:52.500000000Z" {
		t.Fatalf("stored %q", stored)
	}
	var rows []mark
	if err := db.Where("at > ?", at.Add(time.Minute)).Order("at").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != 2 || !rows[0].At.Equal(at.Add(time.Hour)) || !rows[0].Hidden.Time.Equal(at) {
		t.Fatalf("later marks: %+v", rows)
	}
}

func TestOldTimesAreRewrittenOnce(t *testing.T) {
	_, raw := open(t)
	for id, at := range map[int]string{
		1: "2026-12-14T02:28:03.020844+05:00",
		2: "2026-12-14T07:32:30.4125238Z",
		3: "2026-12-13 21:28:03",
		4: "2026-12-14T07:32:30Z",
		5: "2026-12-13T19:28:03.5-02:00",
	} {
		if _, err := raw.Exec(`INSERT INTO marks (id, at) VALUES (?, ?)`, id, at); err != nil {
			t.Fatal(err)
		}
	}
	n, err := Rewrite(raw)
	if err != nil || n != 5 {
		t.Fatalf("rewritten %d: %v", n, err)
	}
	for id, want := range map[int]string{
		1: "2026-12-13T21:28:03.020844000Z",
		2: "2026-12-14T07:32:30.412523800Z",
		3: "2026-12-13T21:28:03.000000000Z",
		4: "2026-12-14T07:32:30.000000000Z",
		5: "2026-12-13T21:28:03.500000000Z",
	} {
		var got string
		if err := raw.QueryRow(`SELECT CAST(at AS blob) FROM marks WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("row %d: %q, want %q", id, got, want)
		}
	}
	if n, err := Rewrite(raw); err != nil || n != 0 {
		t.Fatalf("the second pass rewrote %d: %v", n, err)
	}
}
