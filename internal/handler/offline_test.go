package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/PaulRychkov/pomodoro/internal/activity"
)

type offlineSpy struct {
	got []activity.OfflineBatch
}

func (s *offlineSpy) ReplaceOffline(_ context.Context, b activity.OfflineBatch) (int, error) {
	s.got = append(s.got, b)
	return len(b.Segments), nil
}

func TestActivityOfflineEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	spy := &offlineSpy{}
	r := gin.New()
	r.PUT("/api/v1/activity/offline", ActivityOffline(spy))

	put := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/v1/activity/offline", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	if w := put(`{"source":"laptop","from":"2026-12-11T00:00:00Z","to":"2026-12-12T00:00:00Z"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("laptop source must be refused: %d %s", w.Code, w.Body.String())
	}
	if w := put(`{"source":"bot-gym","from":"2026-12-11T00:00:00Z","to":"2026-12-12T00:00:00Z","segments":[{"started_at":"2026-12-11T16:29:00Z","ended_at":"2026-12-11T16:20:00Z","kind":"useful"}]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a segment ending before its start must be refused: %d", w.Code)
	}
	if len(spy.got) != 0 {
		t.Fatal("invalid batches must not reach the store")
	}
	w := put(`{"source":"bot-gym","from":"2026-12-11T00:00:00Z","to":"2026-12-12T00:00:00Z","segments":[{"started_at":"2026-12-11T16:29:00Z","ended_at":"2026-12-11T17:16:00Z","kind":"useful","category":"sport","activity":"Тренировка: силовая"}]}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"saved":1`) {
		t.Fatalf("valid batch: %d %s", w.Code, w.Body.String())
	}
	if len(spy.got) != 1 || spy.got[0].Segments[0].Activity != "Тренировка: силовая" {
		t.Fatalf("store got %+v", spy.got)
	}
}
