package activity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

type recordedVisits struct {
	from, to time.Time
	visits   []models.BrowserVisit
	err      error
}

func (r *recordedVisits) ListVisits(_ context.Context, from, to time.Time) ([]models.BrowserVisit, error) {
	r.from, r.to = from, to
	return r.visits, r.err
}

func TestReportCarriesTheBrowserSectionOfTheDay(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	video, ok := browserhistory.Normalize(models.BrowserVisit{
		VisitedAt: time.Date(2026, 12, 9, 19, 30, 0, 0, time.UTC), URL: "https://www.youtube.com/watch?v=v1", Title: "(4) Talk - YouTube",
		OriginDevice: "guid-phone", Browser: "chrome", DeviceID: "LAPTOP", DurationSeconds: 600,
	})
	if !ok {
		t.Fatal("fixture rejected")
	}
	source := &recordedVisits{visits: []models.BrowserVisit{video}}
	svc := Service{Visits: source, Now: func() time.Time { return time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC) }}

	r, err := svc.ReportIn(context.Background(), "", zone)
	if err != nil {
		t.Fatal(err)
	}
	if r.Date != "2026-12-10" {
		t.Fatalf("the day is taken in the report zone: %s", r.Date)
	}
	if !source.from.Equal(time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC)) || !source.to.Equal(time.Date(2026, 12, 10, 19, 0, 0, 0, time.UTC)) {
		t.Fatalf("day bounds in the report zone: %v .. %v", source.from, source.to)
	}
	if len(r.Browser.Visits) != 1 || r.Browser.Visits[0].Time != "2026-12-10T00:30:00+05:00" || r.Browser.Visits[0].Origin != "synced" {
		t.Fatalf("visits: %+v", r.Browser.Visits)
	}
	if len(r.Browser.YouTube) != 1 || r.Browser.YouTube[0].Title != "Talk" || r.Browser.YouTube[0].OriginDevice != "guid-phone" {
		t.Fatalf("youtube: %+v", r.Browser.YouTube)
	}
	if len(r.Browser.ByDomain) != 1 || r.Browser.ByDomain[0] != (browserhistory.DomainTotal{Domain: "youtube.com", Visits: 1, Seconds: 600}) {
		t.Fatalf("by domain: %+v", r.Browser.ByDomain)
	}

	source.err = errors.New("db down")
	if _, err := svc.Report(context.Background(), "2026-12-10"); err == nil {
		t.Fatal("a failed visit query must fail the report")
	}
}

func TestReportWithoutVisitSourceHasAnEmptyBrowserSection(t *testing.T) {
	r, err := (&Service{}).Report(context.Background(), "2026-12-10")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(r)
	if !strings.Contains(string(body), `"browser":{"visits":[],"youtube":[],"by_domain":[]}`) {
		t.Fatalf("empty browser section: %s", body)
	}
}
