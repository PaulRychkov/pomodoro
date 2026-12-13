package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/store/memstore"
)

func TestActivityEndpointsWithoutTracker(t *testing.T) {
	env := newEnv(t, nil)
	w := env.do(t, http.MethodGet, "/api/v1/activity/report", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"inactive_screen_seconds":0`) {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodGet, "/api/v1/rpc/activity-report?date=2026-12-09", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"date":"2026-12-09"`) {
		t.Fatalf("rpc report: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodGet, "/api/v1/activity/report?date=bad", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad date: %d", w.Code)
	}
	w = env.do(t, http.MethodGet, "/api/v1/activity/sessions/6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"useful_seconds":0`) || !strings.Contains(w.Body.String(), `"activities":[]`) {
		t.Fatalf("session activity: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodGet, "/api/v1/rpc/session-activity?id=6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"session_id":"6f0d3c2e-1b7a-4d8e-9c55-2a6b1f0e9d11"`) {
		t.Fatalf("rpc session activity: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodGet, "/api/v1/rpc/session-activity?id=nope", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad session id: %d", w.Code)
	}
	w = env.do(t, http.MethodGet, "/api/v1/activity/status", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"tracking":false`) {
		t.Fatalf("status: %d %s", w.Code, w.Body.String())
	}
}

type dayVisits struct {
	visits []models.BrowserVisit
}

func (d dayVisits) ListVisits(_ context.Context, from, to time.Time) ([]models.BrowserVisit, error) {
	var out []models.BrowserVisit
	for _, v := range d.visits {
		if !v.VisitedAt.Before(from) && v.VisitedAt.Before(to) {
			out = append(out, v)
		}
	}
	return out, nil
}

func TestActivityReportBrowserSectionAndTimeZone(t *testing.T) {
	env := newEnv(t, nil)
	w := env.do(t, http.MethodGet, "/api/v1/activity/report?date=2026-12-09&tz=Asia/Qyzylorda", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"timeline":[],"browser":{"visits":[],"youtube":[],"by_domain":[]}`) {
		t.Fatalf("report with tz: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodGet, "/api/v1/rpc/activity-report?date=2026-12-09&tz=Mars/Olympus", nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_tz"`) {
		t.Fatalf("unknown tz: %d %s", w.Code, w.Body.String())
	}

	late, _ := browserhistory.Normalize(models.BrowserVisit{
		VisitedAt: time.Date(2026, 12, 9, 20, 10, 0, 0, time.UTC), URL: "https://youtu.be/night", Title: "Night talk - YouTube",
		OriginDevice: "guid-phone", Browser: "chrome", DeviceID: "LAPTOP",
	})
	svc := &activity.Service{Visits: dayVisits{visits: []models.BrowserVisit{late}}}
	router := gin.New()
	router.GET("/api/v1/activity/report", ActivityReport(svc))

	get := func(query string) string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/activity/report?"+query, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := get("date=2026-12-10&tz=Asia/Qyzylorda"); !strings.Contains(body, `"youtube":[{"time":"2026-12-10T01:10:00+05:00","title":"Night talk","url":"https://youtu.be/night","origin":"synced","origin_device":"guid-phone"}]`) {
		t.Fatalf("a night visit belongs to the next local day: %s", body)
	}
	if body := get("date=2026-12-09&tz=UTC"); !strings.Contains(body, `"time":"2026-12-09T20:10:00Z"`) {
		t.Fatalf("the same visit on the UTC day: %s", body)
	}
	if body := get("date=2026-12-09&tz=Asia/Qyzylorda"); !strings.Contains(body, `"visits":[]`) {
		t.Fatalf("the visit is outside the previous local day: %s", body)
	}
}

type daySegments struct {
	segs []models.ActivitySegment
}

func (d daySegments) SaveSegment(context.Context, *models.ActivitySegment) error { return nil }

func (d daySegments) ListSegments(_ context.Context, from, to time.Time) ([]models.ActivitySegment, error) {
	var out []models.ActivitySegment
	for _, s := range d.segs {
		if s.EndedAt.After(from) && s.StartedAt.Before(to) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (d daySegments) ListSessionSegments(context.Context, uuid.UUID) ([]models.ActivitySegment, error) {
	return nil, nil
}

func (d daySegments) PruneSegments(context.Context, time.Time) error { return nil }

func TestActivityReportOfTheLaptopAlone(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC) }
	svc := &activity.Service{Store: daySegments{segs: []models.ActivitySegment{
		{ID: uuid.New(), StartedAt: at(8), EndedAt: at(9), Kind: models.ActivityUseful, Activity: "Английский", Source: activity.SourceLaptop},
		{ID: uuid.New(), StartedAt: at(10), EndedAt: at(11), Kind: models.ActivityUseful, Activity: "Зал", Source: "bot"},
	}}}
	router := gin.New()
	router.GET("/report", ActivityReport(svc))
	get := func(query string) (int, string) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/report?date=2026-12-09&tz=UTC"+query, nil))
		return rec.Code, rec.Body.String()
	}
	if code, body := get(""); code != http.StatusOK || !strings.Contains(body, `"useful_seconds":7200`) {
		t.Fatalf("the day holds both: %d %s", code, body)
	}
	if code, body := get("&source=laptop"); code != http.StatusOK || !strings.Contains(body, `"useful_seconds":3600`) || strings.Contains(body, "Зал") {
		t.Fatalf("laptop only: %d %s", code, body)
	}
	if code, body := get("&source=phone"); code != http.StatusBadRequest || !strings.Contains(body, `"invalid_source"`) {
		t.Fatalf("unknown source: %d %s", code, body)
	}
}

func TestMCPActivityReportCarriesSessionIDs(t *testing.T) {
	session := uuid.MustParse("2276c853-d16a-4d4d-9a48-f15fbee79efa")
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.Local)
	svc := &activity.Service{Store: daySegments{segs: []models.ActivitySegment{
		{ID: uuid.New(), StartedAt: start, EndedAt: start.Add(10 * time.Minute), Kind: models.ActivityRemote, Category: "call",
			Activity: "Работа", App: "msrdc", Topic: "Работа", Detail: "Созвон в Teams", SessionID: &session},
		{ID: uuid.New(), StartedAt: start.Add(10 * time.Minute), EndedAt: start.Add(15 * time.Minute), Kind: models.ActivityIdle,
			Activity: "Работа", App: "msrdc", SessionID: &session, PausedSession: true},
	}}}
	mem := memstore.New()
	e := engine.New(mem, engine.SystemClock())
	if err := e.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	router := New(e, mem, &plan.Service{Store: mem, Settings: e.Settings, Completed: func() int { return 0 }, Focus: e}, zap.NewNop()).WithActivity(svc).Router()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_activity_report","arguments":{"date":"2026-12-09"}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	out := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(out, "validating") || strings.Contains(out, `"isError":true`) {
		t.Fatalf("mcp call: %d %s", w.Code, out)
	}
	if !strings.Contains(out, `\"session_id\":\"2276c853-d16a-4d4d-9a48-f15fbee79efa\"`) && !strings.Contains(out, `"session_id":"2276c853-d16a-4d4d-9a48-f15fbee79efa"`) {
		t.Fatalf("the inactive interval keeps its session id: %s", out)
	}
}

func TestMCPActivityReportTool(t *testing.T) {
	env := newEnv(t, nil)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_activity_report","arguments":{"date":"2026-12-09"}}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	env.router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "inactive_screen") {
		t.Fatalf("mcp call: %d %s", w.Code, w.Body.String())
	}
}

func TestPlanAdviceEndpoint(t *testing.T) {
	env := newEnv(t, nil)
	w := env.do(t, http.MethodGet, "/api/v1/rpc/plan-advice", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("plan advice: %d %s", w.Code, w.Body.String())
	}
	body := strings.TrimSpace(w.Body.String())
	if body != "null" && !strings.Contains(body, `"title"`) {
		t.Fatalf("plan advice is either empty or names a topic: %s", body)
	}
}

func TestSkipBreakNeedsARunningBreak(t *testing.T) {
	env := newEnv(t, nil)
	w := env.do(t, http.MethodPost, "/api/v1/rpc/skip-break", map[string]any{})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"no_break"`) {
		t.Fatalf("skip without a break: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodPost, "/api/v1/rpc/start-break", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("start break: %d %s", w.Code, w.Body.String())
	}
	w = env.do(t, http.MethodPost, "/api/v1/rpc/skip-break", map[string]any{})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"phase":"focus"`) {
		t.Fatalf("skip break: %d %s", w.Code, w.Body.String())
	}
}
