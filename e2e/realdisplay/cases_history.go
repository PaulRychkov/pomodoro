//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/driver"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory/chromium"
)

type historyVisit struct {
	url, title, originator string
	at                     time.Time
}

func (t *T) chromeHistory(profile string, visits []historyVisit) {
	dir := filepath.Join(t.runDir(), "appdata", "Google", "Chrome", "User Data", profile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("history dir: %v", err)
	}
	db, err := driver.Open("file:" + filepath.ToSlash(filepath.Join(dir, "History")))
	if err != nil {
		t.Fatalf("history db: %v", err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE urls(id INTEGER PRIMARY KEY AUTOINCREMENT, url LONGVARCHAR, title LONGVARCHAR, visit_count INTEGER DEFAULT 0 NOT NULL,
			typed_count INTEGER DEFAULT 0 NOT NULL, last_visit_time INTEGER NOT NULL DEFAULT 0, hidden INTEGER DEFAULT 0 NOT NULL)`,
		`CREATE TABLE visits(id INTEGER PRIMARY KEY, url INTEGER NOT NULL, visit_time INTEGER NOT NULL, from_visit INTEGER,
			transition INTEGER DEFAULT 0 NOT NULL, segment_id INTEGER, visit_duration INTEGER DEFAULT 0 NOT NULL, originator_cache_guid TEXT)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("history schema: %v", err)
		}
	}
	for i, v := range visits {
		res, err := db.Exec(`INSERT INTO urls(url, title, last_visit_time) VALUES (?, ?, ?)`, v.url, v.title, chromium.ToWebKit(v.at))
		if err != nil {
			t.Fatalf("history url: %v", err)
		}
		urlID, _ := res.LastInsertId()
		var origin any
		if v.originator != "" {
			origin = v.originator
		}
		if _, err := db.Exec(`INSERT INTO visits(id, url, visit_time, transition, visit_duration, originator_cache_guid) VALUES (?, ?, ?, 1, 0, ?)`,
			i+1, urlID, chromium.ToWebKit(v.at), origin); err != nil {
			t.Fatalf("history visit: %v", err)
		}
	}
}

func init() {
	register("activity.browser-history", "Chrome history: local and synced visits of the day reach the report, internal pages do not", func(t *T) {
		_ = os.RemoveAll(t.runDir())
		now := time.Now()
		t.chromeHistory("Default", []historyVisit{
			{url: "https://go.dev/doc/", title: "Documentation - The Go Programming Language", at: now.Add(-90 * time.Second)},
			{url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", title: "Go concurrency explained - YouTube", originator: "phone-guid-1", at: now.Add(-75 * time.Second)},
			{url: "chrome://settings/", title: "Settings", at: now.Add(-60 * time.Second)},
		})
		t.chromeHistory("Profile 1", []historyVisit{
			{url: "https://pkg.go.dev/net/http", title: "http package - net/http - Go Packages", at: now.Add(-45 * time.Second)},
		})
		app := t.Launch(AppOpts{Keep: true})
		var visits []Visit
		t.Eventually(40*time.Second, "visits in the day report", func() (bool, string) {
			r, err := app.REST.Report()
			if err != nil {
				return false, err.Error()
			}
			visits = r.Browser.Visits
			return len(visits) >= 3, fmt.Sprintf("%+v", visits)
		})
		byURL := map[string]Visit{}
		for _, v := range visits {
			byURL[v.URL] = v
		}
		t.Check(byURL["https://go.dev/doc/"].Origin == "local" && byURL["https://go.dev/doc/"].Domain == "go.dev", "local visit %+v", byURL["https://go.dev/doc/"])
		t.Check(byURL["https://www.youtube.com/watch?v=dQw4w9WgXcQ"].Origin == "synced", "synced visit %+v", byURL["https://www.youtube.com/watch?v=dQw4w9WgXcQ"])
		t.Check(byURL["https://pkg.go.dev/net/http"].URL != "", "second profile not read: %+v", visits)
		for _, v := range visits {
			t.Check(!strings.HasPrefix(v.URL, "chrome://"), "service page in the report: %s", v.URL)
		}
	})
}
