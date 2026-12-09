package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/models"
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
