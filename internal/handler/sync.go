package handler

import (
	"compress/gzip"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/syncer"
)

const (
	maxSyncBody     = 16 << 20
	maxSyncRows     = 1000
	defaultPageRows = 200
)

func TokenAuth(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" {
			c.Next()
			return
		}
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		if subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(header, "Bearer ")), []byte(token)) != 1 {
			writeError(c, http.StatusUnauthorized, "unauthorized", "invalid sync token")
			return
		}
		c.Next()
	}
}

func Compressed() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			raw := http.MaxBytesReader(c.Writer, c.Request.Body, maxSyncBody)
			switch strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Encoding"))) {
			case "", "identity":
				c.Request.Body = raw
			case "gzip":
				plain, err := gzip.NewReader(raw)
				if err != nil {
					writeBodyError(c, err)
					return
				}
				c.Request.Body = &bounded{from: plain, left: maxSyncBody + 1}
			default:
				writeError(c, http.StatusUnsupportedMediaType, "unsupported_encoding", "only gzip is understood")
				return
			}
		}
		if !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
			c.Next()
			return
		}
		w := &gzipWriter{ResponseWriter: c.Writer}
		c.Writer = w
		defer w.finish()
		c.Next()
	}
}

type bounded struct {
	from io.ReadCloser
	left int64
}

func (b *bounded) Read(p []byte) (int, error) {
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.from.Read(p)
	b.left -= int64(n)
	if b.left <= 0 {
		return n, &http.MaxBytesError{Limit: maxSyncBody}
	}
	return n, err
}

func (b *bounded) Close() error { return b.from.Close() }

type gzipWriter struct {
	gin.ResponseWriter
	packed *gzip.Writer
}

func (w *gzipWriter) Write(b []byte) (int, error) {
	if w.packed == nil {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		w.Header().Del("Content-Length")
		w.packed = gzip.NewWriter(w.ResponseWriter)
	}
	return w.packed.Write(b)
}

func (w *gzipWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func (w *gzipWriter) finish() {
	if w.packed != nil {
		_ = w.packed.Close()
	}
}

func writeBodyError(c *gin.Context, err error) {
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		writeError(c, http.StatusRequestEntityTooLarge, "too_large", "the request is larger than the server takes")
		return
	}
	writeError(c, http.StatusBadRequest, "invalid_json", err.Error())
}

func readBody(c *gin.Context, into any) bool {
	if err := c.ShouldBindJSON(into); err != nil {
		writeBodyError(c, err)
		return false
	}
	return true
}

func tooManyRows(c *gin.Context, n int) bool {
	if n <= maxSyncRows {
		return false
	}
	writeError(c, http.StatusRequestEntityTooLarge, "too_large", "at most "+strconv.Itoa(maxSyncRows)+" rows in one page")
	return true
}

func syncFailed(c *gin.Context, svc *syncer.Service, err error) {
	svc.Log.Warn("sync request", zap.String("path", c.Request.URL.Path), zap.Error(err))
	writeError(c, http.StatusInternalServerError, "internal", err.Error())
}

func queryTime(c *gin.Context, name string) (time.Time, bool) {
	raw := c.Query(name)
	if raw == "" {
		return time.Time{}, true
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid_input", name+" must be RFC3339")
		return time.Time{}, false
	}
	return at, true
}

func SyncRoutes(g gin.IRoutes, svc *syncer.Service) {
	g.GET("/changes", func(c *gin.Context) {
		since, ok := queryTime(c, "since")
		if !ok {
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		changes, err := svc.Collect(c.Request.Context(), since, limit)
		if err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, changes)
	})
	g.POST("/changes", func(c *gin.Context) {
		var in syncer.Changes
		if !readBody(c, &in) {
			return
		}
		res, err := svc.Apply(c.Request.Context(), in, true)
		if err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, res)
	})
}

func HubRoutes(g gin.IRoutes, svc *syncer.Service) {
	g.GET("/newest", newestActivity(svc))
	g.GET("/segments", segmentsPage(svc))
	g.POST("/segments", keepSegments(svc))
	g.POST("/visits", keepVisits(svc))
	g.POST("/events", acceptEvents(svc))
}

func Exchange(r gin.IRouter, svc *syncer.Service, token string) {
	g := r.Group("/api/v1/sync", TokenAuth(token), Compressed())
	SyncRoutes(g, svc)
	HubRoutes(g, svc)
}

func newestActivity(svc *syncer.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		newest := svc.NewestSegment
		switch c.Query("of") {
		case "segments":
		case "visits":
			newest = svc.NewestVisit
		default:
			writeError(c, http.StatusBadRequest, "invalid_input", "of must be segments or visits")
			return
		}
		at, err := newest(c.Request.Context())
		if err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, syncer.NewestAnswer{At: at})
	}
}

func segmentsPage(svc *syncer.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := syncer.SegmentQuery{Limit: defaultPageRows}
		since, ok := queryTime(c, "since")
		if !ok {
			return
		}
		q.Since = since
		at, ok := queryTime(c, "after_at")
		if !ok {
			return
		}
		if raw := c.Query("after_id"); raw != "" || !at.IsZero() {
			id, err := uuid.Parse(raw)
			if err != nil || at.IsZero() {
				writeError(c, http.StatusBadRequest, "invalid_input", "after_at and after_id go together")
				return
			}
			q.After = &syncer.Position{At: at, ID: id}
		}
		if raw := c.Query("limit"); raw != "" {
			limit, err := strconv.Atoi(raw)
			if err != nil || limit < 1 {
				writeError(c, http.StatusBadRequest, "invalid_input", "limit must be a positive number")
				return
			}
			q.Limit = min(limit, maxSyncRows)
		}
		page, err := svc.Segments(c.Request.Context(), q)
		if err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, syncer.SegmentsAnswer{ServerTime: page.ServerTime, Segments: syncer.SegmentRows(page.Segments), Next: page.Next})
	}
}

func keepSegments(svc *syncer.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in syncer.SegmentsBody
		if !readBody(c, &in) || tooManyRows(c, len(in.Segments)) {
			return
		}
		for _, s := range in.Segments {
			if s.ID == uuid.Nil || s.Source == "" || s.StartedAt.IsZero() || s.UpdatedAt.IsZero() {
				writeError(c, http.StatusBadRequest, "invalid_input", "every segment needs id, source, started_at and updated_at")
				return
			}
		}
		if err := svc.KeepSegments(c.Request.Context(), syncer.SegmentsOf(in.Segments)); err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"kept": len(in.Segments)})
	}
}

func keepVisits(svc *syncer.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in syncer.VisitsBody
		if !readBody(c, &in) || tooManyRows(c, len(in.Visits)) {
			return
		}
		for _, v := range in.Visits {
			if v.URLHash == "" || v.VisitedAt.IsZero() {
				writeError(c, http.StatusBadRequest, "invalid_input", "every visit needs url_hash and visited_at")
				return
			}
		}
		if err := svc.KeepVisits(c.Request.Context(), syncer.VisitsOf(in.Visits)); err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"kept": len(in.Visits)})
	}
}

func acceptEvents(svc *syncer.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in syncer.EventsBody
		if !readBody(c, &in) || tooManyRows(c, len(in.Events)) {
			return
		}
		for _, e := range in.Events {
			if e.ID == uuid.Nil || e.Type == "" || e.AggregateID == uuid.Nil || e.CreatedAt.IsZero() {
				writeError(c, http.StatusBadRequest, "invalid_input", "every event needs id, type, aggregate_id and created_at")
				return
			}
		}
		accepted, err := svc.Accept(c.Request.Context(), syncer.EventsOf(in.Events))
		if err != nil {
			syncFailed(c, svc, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"accepted": accepted})
	}
}
