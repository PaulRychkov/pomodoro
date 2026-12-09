package browserhistory

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestYouTubeVideoID(t *testing.T) {
	cases := []struct {
		url  string
		id   string
		want bool
	}{
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s", "dQw4w9WgXcQ", true},
		{"https://youtube.com/watch?v=abc123", "abc123", true},
		{"https://m.youtube.com/watch?v=mob1&feature=share", "mob1", true},
		{"https://music.youtube.com/watch?v=song1", "song1", true},
		{"https://www.youtube.com/shorts/short42", "short42", true},
		{"https://youtube.com/shorts/short43/", "short43", true},
		{"https://youtu.be/be7?si=tracking", "be7", true},
		{"https://www.youtube.com/", "", false},
		{"https://www.youtube.com/results?search_query=go", "", false},
		{"https://www.youtube.com/watch", "", false},
		{"https://www.youtube.com/@channel/videos", "", false},
		{"https://notyoutube.com/watch?v=x", "", false},
		{"https://youtube.com.evil.example/watch?v=x", "", false},
		{"https://youtu.be/", "", false},
	}
	for _, c := range cases {
		id, ok := YouTubeVideoID(c.url)
		if id != c.id || ok != c.want {
			t.Errorf("%s: got %q %v, want %q %v", c.url, id, ok, c.id, c.want)
		}
	}
}

func TestCleanYouTubeTitle(t *testing.T) {
	cases := map[string]string{
		"Lecture 1: Go scheduler - YouTube":   "Lecture 1: Go scheduler",
		"(3) Lecture 2 - YouTube":             "Lecture 2",
		"(3 172) Новости дня - YouTube":       "Новости дня",
		"Part A - Part B - YouTube":           "Part A - Part B",
		"YouTube":                             "",
		"  Plain title  ":                     "Plain title",
		"Rust in 100 seconds - YouTube Music": "Rust in 100 seconds - YouTube Music",
	}
	for in, want := range cases {
		if got := CleanYouTubeTitle(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeKeepsOnlyWebPages(t *testing.T) {
	at := time.Date(2026, 12, 10, 4, 30, 0, 123456789, time.FixedZone("UTC+5", 5*3600))
	skipped := []string{
		"chrome://settings/", "edge://history/", "about:blank", "file:///C:/Users/me/doc.pdf",
		"chrome-extension://abc/popup.html", "data:text/html,hi", "javascript:void(0)", "view-source:https://a.example/", "https://",
	}
	for _, raw := range skipped {
		if _, ok := Normalize(models.BrowserVisit{VisitedAt: at, URL: raw}); ok {
			t.Errorf("%s must be skipped", raw)
		}
	}
	if _, ok := Normalize(models.BrowserVisit{URL: "https://example.com/"}); ok {
		t.Error("a visit without time must be skipped")
	}

	v, ok := Normalize(models.BrowserVisit{
		VisitedAt: at, URL: " https://WWW.Example.com/path?q=1 ", Title: "Title\x00 \xff", DurationSeconds: -5,
	})
	if !ok {
		t.Fatal("https page must be kept")
	}
	if v.Domain != "example.com" || v.Title != "Title" || v.DurationSeconds != 0 || v.Origin != models.BrowserVisitLocal || v.OriginDevice != "" {
		t.Fatalf("normalized local visit: %+v", v)
	}
	if v.VisitedAt.Location() != time.UTC || v.VisitedAt.Nanosecond() != 123456000 {
		t.Fatalf("visit time must be UTC with microseconds: %v", v.VisitedAt)
	}
	if v.URLHash != HashURL("https://WWW.Example.com/path?q=1") || len(v.URLHash) != 64 {
		t.Fatalf("url hash: %q", v.URLHash)
	}

	synced, ok := Normalize(models.BrowserVisit{VisitedAt: at, URL: "http://m.youtube.com/watch?v=a", OriginDevice: "guid-phone"})
	if !ok || synced.Origin != models.BrowserVisitSynced || synced.OriginDevice != "guid-phone" || synced.Domain != "youtube.com" {
		t.Fatalf("synced visit: %+v", synced)
	}
	if d := DomainOf("https://m.ru/news"); d != "m.ru" {
		t.Fatalf("a bare two-label host keeps its name, got %q", d)
	}
}

func TestBuildReportSection(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	base := time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC)
	visit := func(minute int, url, title, origin string, seconds int) models.BrowserVisit {
		v, ok := Normalize(models.BrowserVisit{
			VisitedAt: base.Add(time.Duration(minute) * time.Minute), URL: url, Title: title, OriginDevice: origin,
			DurationSeconds: seconds, Browser: "chrome", DeviceID: "LAPTOP",
		})
		if !ok {
			t.Fatalf("fixture visit %s rejected", url)
		}
		return v
	}
	visits := []models.BrowserVisit{
		visit(30, "https://www.youtube.com/watch?v=vid1&t=60", "(2) Lecture - YouTube", "", 100),
		visit(0, "https://go.dev/doc/", "Documentation", "", 300),
		visit(25, "https://www.youtube.com/watch?v=vid1", "(2) Lecture - YouTube", "", 600),
		visit(50, "https://youtu.be/vid2", "Short talk - YouTube", "guid-phone", 0),
		visit(51, "https://go.dev/blog/", "Blog", "", 300),
		visit(90, "https://www.youtube.com/watch?v=vid1", "Lecture - YouTube", "", 60),
		visit(95, "https://www.youtube.com/feed/subscriptions", "Subscriptions - YouTube", "", 5),
	}
	r := BuildReport(visits, zone)

	if len(r.Visits) != 7 || r.Visits[0].URL != "https://go.dev/doc/" || r.Visits[0].Time != "2026-12-10T10:00:00+05:00" {
		t.Fatalf("visits must be ordered by time in the report zone: %+v", r.Visits)
	}
	if r.Visits[0].Browser != "chrome" || r.Visits[0].DeviceID != "LAPTOP" || r.Visits[0].Origin != "local" || r.Visits[0].DurationSeconds != 300 {
		t.Fatalf("visit entry: %+v", r.Visits[0])
	}
	if len(r.YouTube) != 3 {
		t.Fatalf("youtube: repeats within 10 minutes collapse, a later rewatch stays, feeds are not videos: %+v", r.YouTube)
	}
	first, phone, rewatch := r.YouTube[0], r.YouTube[1], r.YouTube[2]
	if first.Title != "Lecture" || first.Time != "2026-12-10T10:25:00+05:00" || first.Origin != "local" {
		t.Fatalf("first video: %+v", first)
	}
	if phone.Title != "Short talk" || phone.Origin != "synced" || phone.OriginDevice != "guid-phone" || phone.URL != "https://youtu.be/vid2" {
		t.Fatalf("video from the phone: %+v", phone)
	}
	if rewatch.Time != "2026-12-10T11:30:00+05:00" {
		t.Fatalf("rewatch after a long pause: %+v", rewatch)
	}
	want := []DomainTotal{{Domain: "youtube.com", Visits: 4, Seconds: 765}, {Domain: "go.dev", Visits: 2, Seconds: 600}, {Domain: "youtu.be", Visits: 1, Seconds: 0}}
	if len(r.ByDomain) != len(want) {
		t.Fatalf("by domain: %+v", r.ByDomain)
	}
	for i := range want {
		if r.ByDomain[i] != want[i] {
			t.Fatalf("by domain %d: got %+v, want %+v", i, r.ByDomain[i], want[i])
		}
	}
}

func TestReportJSONShape(t *testing.T) {
	empty, err := json.Marshal(BuildReport(nil, time.UTC))
	if err != nil || string(empty) != `{"visits":[],"youtube":[],"by_domain":[]}` {
		t.Fatalf("empty section: %s %v", empty, err)
	}
	v, _ := Normalize(models.BrowserVisit{
		VisitedAt: time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC), URL: "https://youtu.be/x1", Title: "Talk - YouTube",
		OriginDevice: "guid", DurationSeconds: 7, Browser: "edge", DeviceID: "PC",
	})
	got, err := json.Marshal(BuildReport([]models.BrowserVisit{v}, time.UTC))
	want := `{"visits":[{"time":"2026-12-10T05:00:00Z","url":"https://youtu.be/x1","title":"Talk - YouTube","domain":"youtu.be","origin":"synced","origin_device":"guid","duration_seconds":7,"browser":"edge","device_id":"PC"}],` +
		`"youtube":[{"time":"2026-12-10T05:00:00Z","title":"Talk","url":"https://youtu.be/x1","origin":"synced","origin_device":"guid"}],` +
		`"by_domain":[{"domain":"youtu.be","visits":1,"seconds":7}]}`
	if err != nil || string(got) != want {
		t.Fatalf("json shape:\n got %s\nwant %s", got, want)
	}
}
