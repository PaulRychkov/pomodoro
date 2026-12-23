package syncer_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/pgtest"
	"github.com/PaulRychkov/pomodoro/internal/relay"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/syncer"
)

const (
	key          = "test-key"
	changesPath  = "/api/v1/sync/changes"
	segmentsPath = "/api/v1/sync/segments"
	visitsPath   = "/api/v1/sync/visits"
	eventsPath   = "/api/v1/sync/events"
)

type fault int

const (
	pass fault = iota
	lose
	truncate
)

type request struct {
	method string
	path   string
	query  url.Values
	body   []byte
}

type link struct {
	inner  http.Handler
	mu     sync.Mutex
	decide func(request) fault
	seen   []request
}

func (l *link) Break(decide func(request) fault) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.decide = decide
}

func (l *link) Heal() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.decide, l.seen = nil, nil
}

func (l *link) Requests(method, path string) []request {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []request
	for _, r := range l.seen {
		if r.method == method && r.path == path {
			out = append(out, r)
		}
	}
	return out
}

func (l *link) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	req := request{method: r.Method, path: r.URL.Path, query: r.URL.Query(), body: raw}
	if r.Header.Get("Content-Encoding") == "gzip" {
		if plain, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
			req.body, _ = io.ReadAll(plain)
		}
	}
	l.mu.Lock()
	verdict := pass
	if l.decide != nil {
		verdict = l.decide(req)
	}
	l.seen = append(l.seen, req)
	l.mu.Unlock()
	switch verdict {
	case lose:
		l.inner.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler)
	case truncate:
		rec := httptest.NewRecorder()
		l.inner.ServeHTTP(rec, r)
		body := rec.Body.Bytes()
		for name, values := range rec.Header() {
			w.Header()[name] = values
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(rec.Code)
		_, _ = w.Write(body[:len(body)/2])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	default:
		l.inner.ServeHTTP(w, r)
	}
}

func after(method, path string, passed int, then fault) func(request) fault {
	seen := 0
	return func(r request) fault {
		if r.method != method || r.path != path {
			return pass
		}
		seen++
		if seen <= passed {
			return pass
		}
		return then
	}
}

type exchange struct {
	hub  syncer.DatabaseHub
	url  string
	link *link
}

func newExchange(t *testing.T) *exchange {
	t.Helper()
	hub, err := syncer.OpenDatabaseHub(pgtest.Database(t), "hub", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler.Exchange(router, hub.Service, key)
	through := &link{inner: router}
	srv := httptest.NewServer(through)
	t.Cleanup(srv.Close)
	return &exchange{hub: hub, url: srv.URL, link: through}
}

type device struct {
	local  *syncer.Service
	hub    *syncer.HTTPHub
	sync   *syncer.Client
	mirror *syncer.Mirror
}

func localService(t *testing.T, name string) *syncer.Service {
	t.Helper()
	db, err := localdb.Open(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localdb.Close(db) })
	return &syncer.Service{DB: db, Log: zap.NewNop()}
}

func overHTTP(local *syncer.Service, url string, owner bool) *device {
	hub := syncer.NewHTTPHub(url, key)
	if owner {
		hub.Owning()
	}
	return &device{
		local:  local,
		hub:    hub,
		sync:   syncer.NewClient(local, hub, time.Minute, zap.NewNop()),
		mirror: &syncer.Mirror{Local: local, Hub: hub, Log: zap.NewNop()},
	}
}

func (x *exchange) laptop(t *testing.T) *device {
	t.Helper()
	return overHTTP(localService(t, "laptop.db"), x.url, true)
}

func (x *exchange) phone(t *testing.T) *device {
	t.Helper()
	return overHTTP(localService(t, "phone.db"), x.url, false)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func finished(t *testing.T, svc *syncer.Service, n int, on string, from time.Time) []uuid.UUID {
	t.Helper()
	rows := make([]models.Session, n)
	ids := make([]uuid.UUID, n)
	outcome := models.OutcomeCompleted
	for i := range rows {
		at := from.Add(time.Duration(i) * time.Second)
		ended := at.Add(25 * time.Minute)
		ids[i] = uuid.New()
		rows[i] = models.Session{ID: ids[i], Kind: models.KindFocus, StartedAt: at, EndedAt: &ended, Outcome: &outcome,
			PlannedDurationSeconds: 1500, Device: on, CreatedAt: at, UpdatedAt: at}
	}
	must(t, svc.DB.CreateInBatches(rows, 50).Error)
	return ids
}

func segmentsFrom(t *testing.T, svc *syncer.Service, n int, source string, from time.Time) []uuid.UUID {
	t.Helper()
	rows := make([]models.ActivitySegment, n)
	ids := make([]uuid.UUID, n)
	for i := range rows {
		at := from.Add(time.Duration(i) * time.Second)
		ids[i] = uuid.New()
		rows[i] = models.ActivitySegment{ID: ids[i], StartedAt: at, EndedAt: at.Add(time.Minute), Kind: models.ActivityUseful,
			Activity: "Программирование", Source: source, CreatedAt: at, UpdatedAt: at}
	}
	must(t, svc.DB.CreateInBatches(rows, 50).Error)
	return ids
}

func visitsFrom(t *testing.T, svc *syncer.Service, n int, from time.Time) {
	t.Helper()
	rows := make([]models.BrowserVisit, n)
	for i := range rows {
		at := from.Add(time.Duration(i) * time.Second)
		rows[i] = models.BrowserVisit{VisitedAt: at, URLHash: uuid.NewString(), URL: "https://example.org/" + strconv.Itoa(i),
			Origin: "local", CreatedAt: at}
	}
	must(t, svc.DB.CreateInBatches(rows, 50).Error)
}

func count[T any](t *testing.T, svc *syncer.Service, where ...any) int {
	t.Helper()
	var n int64
	q := svc.DB.Model(new(T))
	if len(where) > 0 {
		q = q.Where(where[0], where[1:]...)
	}
	must(t, q.Count(&n).Error)
	return int(n)
}

func sentSessions(t *testing.T, l *link) map[uuid.UUID]int {
	t.Helper()
	out := map[uuid.UUID]int{}
	for _, r := range l.Requests(http.MethodPost, changesPath) {
		var in syncer.Changes
		must(t, json.Unmarshal(r.body, &in))
		for _, s := range in.Sessions {
			out[s.ID]++
		}
	}
	return out
}

func sentRows(t *testing.T, l *link, path string) int {
	t.Helper()
	total := 0
	for _, r := range l.Requests(http.MethodPost, path) {
		var in struct {
			Segments []json.RawMessage `json:"segments"`
			Visits   []json.RawMessage `json:"visits"`
		}
		must(t, json.Unmarshal(r.body, &in))
		total += len(in.Segments) + len(in.Visits)
	}
	return total
}

func morning() time.Time { return time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second) }

func TestTwoDevicesExchangeOverHTTP(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop, phone := x.laptop(t), x.phone(t)
	mine := finished(t, laptop.local, 230, "", morning())
	finished(t, phone.local, 7, models.DevicePhone, morning().Add(time.Hour))

	must(t, laptop.sync.Once(ctx))
	must(t, phone.sync.Once(ctx))
	must(t, laptop.sync.Once(ctx))
	for where, svc := range map[string]*syncer.Service{"server": x.hub.Service, "laptop": laptop.local, "phone": phone.local} {
		if got := count[models.Session](t, svc); got != 237 {
			t.Fatalf("%s has %d sessions, want 237", where, got)
		}
	}

	x.link.Heal()
	must(t, laptop.sync.Once(ctx))
	must(t, phone.sync.Once(ctx))
	if got := sentSessions(t, x.link); len(got) != 0 {
		t.Fatalf("%d sessions sent again", len(got))
	}

	must(t, phone.local.DB.Model(&models.Session{}).Where("id = ?", mine[3]).
		Updates(map[string]any{"label": "с телефона", "updated_at": time.Now().UTC()}).Error)
	must(t, phone.sync.Once(ctx))
	must(t, laptop.sync.Once(ctx))
	var got models.Session
	must(t, laptop.local.DB.First(&got, "id = ?", mine[3]).Error)
	if got.Label == nil || *got.Label != "с телефона" {
		t.Fatalf("the change of the phone did not reach the laptop: %+v", got)
	}
}

func TestAPushCutInTheMiddleGoesOnWhereItStopped(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop := x.laptop(t)
	ids := finished(t, laptop.local, 250, "", morning())

	x.link.Break(after(http.MethodPost, changesPath, 1, lose))
	if err := laptop.sync.Once(ctx); err == nil {
		t.Fatal("a cut exchange is reported as done")
	}
	if got := count[models.Session](t, x.hub.Service); got < 100 || got >= 250 {
		t.Fatalf("%d sessions on the server after the cut", got)
	}
	first := sentSessions(t, x.link)

	x.link.Heal()
	must(t, laptop.sync.Once(ctx))
	if got := count[models.Session](t, x.hub.Service); got != 250 {
		t.Fatalf("%d sessions on the server, want 250", got)
	}
	again := sentSessions(t, x.link)
	for _, id := range ids[:100] {
		if first[id] != 1 || again[id] != 0 {
			t.Fatalf("a delivered page is sent again: %d and %d times", first[id], again[id])
		}
	}
	for _, id := range ids {
		if first[id]+again[id] == 0 {
			t.Fatalf("session %s was never sent", id)
		}
	}

	x.link.Heal()
	must(t, laptop.sync.Once(ctx))
	if got := sentSessions(t, x.link); len(got) != 0 {
		t.Fatalf("%d sessions sent after the exchange is complete", len(got))
	}
}

func TestAPullCutInTheMiddleGoesOnWhereItStopped(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop, phone := x.laptop(t), x.phone(t)
	finished(t, laptop.local, 250, "", morning())
	must(t, laptop.sync.Once(ctx))

	x.link.Break(after(http.MethodGet, changesPath, 1, truncate))
	if err := phone.sync.Once(ctx); err == nil {
		t.Fatal("a cut answer is reported as done")
	}
	if got := count[models.Session](t, phone.local); got != 100 {
		t.Fatalf("%d sessions applied before the cut, want the first page", got)
	}

	x.link.Heal()
	must(t, phone.sync.Once(ctx))
	if got := count[models.Session](t, phone.local); got != 250 {
		t.Fatalf("%d sessions on the phone, want 250", got)
	}
	pulls := x.link.Requests(http.MethodGet, changesPath)
	since, err := time.Parse(time.RFC3339Nano, pulls[0].query.Get("since"))
	must(t, err)
	if since.IsZero() {
		t.Fatal("the pull started from the beginning again")
	}
}

func TestActivityGoesBothWaysAndSurvivesCuts(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop := x.laptop(t)
	now := time.Now().UTC().Truncate(time.Second)
	theirs := segmentsFrom(t, x.hub.Service, 520, "phone", now.Add(-72*time.Hour))
	segmentsFrom(t, x.hub.Service, 5, "phone", now.Add(-40*24*time.Hour))
	for _, statement := range []string{
		"ALTER TABLE activity_segments DISABLE TRIGGER activity_segments_received",
		"UPDATE activity_segments SET received_at = now() - interval '39 days' WHERE ended_at < now() - interval '30 days'",
		"ALTER TABLE activity_segments ENABLE TRIGGER activity_segments_received",
	} {
		must(t, x.hub.Service.DB.Exec(statement).Error)
	}
	segmentsFrom(t, laptop.local, 450, models.SourceLaptop, now.Add(-24*time.Hour))
	visitsFrom(t, laptop.local, 450, now.Add(-24*time.Hour))

	x.link.Break(after(http.MethodGet, segmentsPath, 1, truncate))
	if err := laptop.mirror.Once(ctx); err == nil {
		t.Fatal("a cut answer is reported as done")
	}
	taken := count[models.ActivitySegment](t, laptop.local, "source = ?", "phone")
	if taken == 0 || taken >= 520 {
		t.Fatalf("%d segments taken before the cut", taken)
	}

	x.link.Heal()
	must(t, laptop.mirror.Once(ctx))
	resumed := x.link.Requests(http.MethodGet, segmentsPath)
	if resumed[0].query.Get("after_id") == "" {
		t.Fatalf("the history is read from the beginning again: %v", resumed[0].query)
	}
	if got := count[models.ActivitySegment](t, laptop.local, "source = ?", "phone"); got != len(theirs) {
		t.Fatalf("%d segments of the phone on the laptop, want %d without the old ones", got, len(theirs))
	}
	if got := count[models.ActivitySegment](t, x.hub.Service, "source = ?", models.SourceLaptop); got != 450 {
		t.Fatalf("%d segments of the laptop on the server, want 450", got)
	}
	if got := count[models.BrowserVisit](t, x.hub.Service); got != 450 {
		t.Fatalf("%d visits on the server, want 450", got)
	}

	segmentsFrom(t, x.hub.Service, 3, "phone", now.Add(-200*time.Hour))
	x.link.Heal()
	must(t, laptop.mirror.Once(ctx))
	if got := count[models.ActivitySegment](t, laptop.local, "source = ?", "phone"); got != len(theirs)+3 {
		t.Fatalf("%d segments of the phone, the late ones did not arrive", got)
	}
	if got := sentRows(t, x.link, segmentsPath) + sentRows(t, x.link, visitsPath); got != 0 {
		t.Fatalf("%d rows of the laptop sent again", got)
	}
	if since := x.link.Requests(http.MethodGet, segmentsPath)[0].query.Get("since"); since == "" {
		t.Fatal("the whole history is taken again")
	}
}

func TestLostAnswersDoNotDoubleActivity(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop := x.laptop(t)
	segmentsFrom(t, laptop.local, 450, models.SourceLaptop, morning())
	visitsFrom(t, laptop.local, 450, morning())
	posts := 0
	x.link.Break(func(r request) fault {
		if r.method != http.MethodPost {
			return pass
		}
		posts++
		if posts%2 == 1 {
			return lose
		}
		return pass
	})
	var err error
	for range 8 {
		if err = laptop.mirror.Once(ctx); err == nil {
			break
		}
	}
	must(t, err)
	if segments, visits := count[models.ActivitySegment](t, x.hub.Service), count[models.BrowserVisit](t, x.hub.Service); segments != 450 || visits != 450 {
		t.Fatalf("%d segments and %d visits on the server, want 450 of each", segments, visits)
	}
}

func TestACorrectedSegmentWinsAndAnOlderOneDoesNot(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop := x.laptop(t)
	id := segmentsFrom(t, laptop.local, 1, models.SourceLaptop, morning())[0]
	must(t, laptop.mirror.Once(ctx))

	var mine models.ActivitySegment
	must(t, laptop.local.DB.First(&mine, "id = ?", id).Error)
	newer := mine
	newer.Activity, newer.UpdatedAt = "Работа", mine.UpdatedAt.Add(time.Minute)
	must(t, laptop.hub.KeepSegments(ctx, []models.ActivitySegment{newer}))
	stale := mine
	stale.Activity = "Старое"
	must(t, laptop.hub.KeepSegments(ctx, []models.ActivitySegment{stale}))

	var kept models.ActivitySegment
	must(t, x.hub.Service.DB.First(&kept, "id = ?", id).Error)
	if kept.Activity != "Работа" {
		t.Fatalf("the server keeps %q", kept.Activity)
	}
}

type broker struct {
	mu  sync.Mutex
	ids []string
}

func (b *broker) Publish(_, _ string, value []byte) error {
	var envelope struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(value, &envelope); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ids = append(b.ids, envelope.Source+"/"+envelope.ID)
	return nil
}

func (b *broker) Close() error { return nil }

func writtenEvents(t *testing.T, outbox store.OutboxRepo, n int, from time.Time) []string {
	t.Helper()
	ids := make([]string, n)
	for i := range ids {
		e := models.OutboxEvent{ID: uuid.New(), EventType: "pomodoro.completed", AggregateType: "session", AggregateID: uuid.New(),
			Payload: models.JSONMap{"focus_seconds": 1500}, CreatedAt: from.Add(time.Duration(i) * time.Second)}
		must(t, outbox.Insert(context.Background(), &e))
		ids[i] = relay.Source + "/" + e.ID.String()
	}
	return ids
}

func drain(t *testing.T, r *relay.Relay, outbox store.OutboxRepo) {
	t.Helper()
	for range 20 {
		if err := r.Flush(context.Background()); err != nil {
			continue
		}
		left, err := outbox.Unpublished(context.Background(), 1)
		must(t, err)
		if len(left) == 0 {
			return
		}
	}
	t.Fatal("the outbox is not emptied")
}

func inOrder(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("published %d events, want %d in their order", len(got), len(want))
	}
}

func TestEventsReachTheBrokerThroughTheServerOnce(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	laptop := x.laptop(t)
	outbox := store.NewWithDB(laptop.local.DB).Outbox()
	published := &broker{}
	waiting := store.Forwarded(x.hub.Service.DB)
	server := relay.New(waiting, relay.Kafka("pomodoro.events", func() (relay.Publisher, error) { return published, nil }), zap.NewNop())
	device := relay.New(outbox, &syncer.Forwarder{Hub: laptop.hub, Log: zap.NewNop()}, zap.NewNop())

	direct := writtenEvents(t, outbox, 5, morning())
	for _, id := range direct {
		must(t, outbox.MarkPublished(ctx, uuid.MustParse(strings.TrimPrefix(id, relay.Source+"/")), time.Now().UTC()))
	}
	all := writtenEvents(t, outbox, 230, morning().Add(time.Minute))

	x.link.Break(after(http.MethodPost, eventsPath, 0, lose))
	if err := device.Flush(ctx); err == nil {
		t.Fatal("a delivery without an answer is reported as done")
	}
	left, err := outbox.Unpublished(ctx, 1000)
	must(t, err)
	if len(left) != 230 {
		t.Fatalf("%d events wait on the laptop, want 230", len(left))
	}
	must(t, server.Flush(ctx))

	x.link.Heal()
	drain(t, device, outbox)
	drain(t, server, waiting)
	inOrder(t, published.ids, all)

	x.link.Heal()
	must(t, device.Flush(ctx))
	if got := x.link.Requests(http.MethodPost, eventsPath); len(got) != 0 {
		t.Fatalf("delivered events are sent again in %d requests", len(got))
	}
}

func TestMovingFromTheDirectDatabaseToHTTPLosesAndRepeatsNothing(t *testing.T) {
	ctx := context.Background()
	x := newExchange(t)
	local := localService(t, "laptop.db")
	direct := syncer.NewClient(local, x.hub, time.Minute, zap.NewNop())
	directly := &syncer.Mirror{Local: local, Hub: x.hub.Service, Log: zap.NewNop()}
	now := time.Now().UTC().Truncate(time.Second)
	finished(t, local, 40, "", morning())
	segmentsFrom(t, local, 40, models.SourceLaptop, now.Add(-2*time.Hour))
	visitsFrom(t, local, 40, now.Add(-2*time.Hour))
	segmentsFrom(t, x.hub.Service, 10, "phone", now.Add(-time.Hour))
	must(t, direct.Once(ctx))
	must(t, directly.Once(ctx))

	laptop := overHTTP(local, x.url, true)
	must(t, laptop.sync.Once(ctx))
	must(t, laptop.mirror.Once(ctx))
	if sessions := sentSessions(t, x.link); len(sessions) != 0 {
		t.Fatalf("%d sessions sent again after the move", len(sessions))
	}
	if rows := sentRows(t, x.link, segmentsPath) + sentRows(t, x.link, visitsPath); rows != 0 {
		t.Fatalf("%d activity rows sent again after the move", rows)
	}
	pulls := x.link.Requests(http.MethodGet, changesPath)
	if since, err := time.Parse(time.RFC3339Nano, pulls[0].query.Get("since")); err != nil || since.IsZero() {
		t.Fatalf("everything is pulled again: %v", pulls[0].query)
	}
	if since := x.link.Requests(http.MethodGet, segmentsPath)[0].query.Get("since"); since == "" {
		t.Fatal("the activity of 30 days is taken again")
	}

	x.link.Heal()
	finished(t, local, 1, "", time.Now().UTC())
	segmentsFrom(t, local, 1, models.SourceLaptop, time.Now().UTC())
	visitsFrom(t, local, 1, time.Now().UTC())
	must(t, laptop.sync.Once(ctx))
	must(t, laptop.mirror.Once(ctx))
	if sessions, rows := len(sentSessions(t, x.link)), sentRows(t, x.link, segmentsPath)+sentRows(t, x.link, visitsPath); sessions != 1 || rows != 2 {
		t.Fatalf("%d sessions and %d activity rows sent, want 1 and 2", sessions, rows)
	}
	if count[models.Session](t, x.hub.Service) != 41 || count[models.ActivitySegment](t, x.hub.Service) != 51 || count[models.BrowserVisit](t, x.hub.Service) != 41 {
		t.Fatal("rows were lost or doubled on the server")
	}
	if got := count[models.ActivitySegment](t, local); got != 51 {
		t.Fatalf("%d segments on the laptop, want 51", got)
	}
}

func TestTheServerAnswersWithClearCodes(t *testing.T) {
	x := newExchange(t)
	plain := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	ask := func(method, path, token string, header map[string]string, body []byte) (int, http.Header, string) {
		t.Helper()
		req, err := http.NewRequest(method, x.url+"/api/v1/sync"+path, bytes.NewReader(body))
		must(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for name, value := range header {
			req.Header.Set(name, value)
		}
		resp, err := plain.Do(req)
		must(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		must(t, err)
		return resp.StatusCode, resp.Header, string(raw)
	}
	bomb := func() []byte {
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		_, _ = w.Write([]byte(`{"segments":[`))
		filler := bytes.Repeat([]byte(" "), 1<<20)
		for range 17 {
			_, _ = w.Write(filler)
		}
		_, _ = w.Write([]byte(`]}`))
		must(t, w.Close())
		return out.Bytes()
	}()
	many, err := json.Marshal(syncer.SegmentsBody{Segments: make([]syncer.SegmentRow, 1001)})
	must(t, err)
	cases := []struct {
		name, method, path, token string
		header                    map[string]string
		body                      []byte
		status                    int
		code                      string
	}{
		{"no token", http.MethodGet, "/segments", "", nil, nil, 401, "unauthorized"},
		{"wrong token", http.MethodPost, "/events", "other", nil, []byte(`{}`), 401, "unauthorized"},
		{"broken json", http.MethodPost, "/segments", key, nil, []byte(`{"segments":`), 400, "invalid_json"},
		{"segment without id", http.MethodPost, "/segments", key, nil, []byte(`{"segments":[{"source":"laptop"}]}`), 400, "invalid_input"},
		{"visit without hash", http.MethodPost, "/visits", key, nil, []byte(`{"visits":[{"visited_at":"2026-12-20T10:00:00Z"}]}`), 400, "invalid_input"},
		{"event without aggregate", http.MethodPost, "/events", key, nil, []byte(`{"events":[{"id":"` + uuid.NewString() + `","type":"x"}]}`), 400, "invalid_input"},
		{"too many rows", http.MethodPost, "/segments", key, nil, many, 413, "too_large"},
		{"unpacks too large", http.MethodPost, "/segments", key, map[string]string{"Content-Encoding": "gzip"}, bomb, 413, "too_large"},
		{"unknown packing", http.MethodPost, "/segments", key, map[string]string{"Content-Encoding": "br"}, []byte(`{}`), 415, "unsupported_encoding"},
		{"bad limit", http.MethodGet, "/segments?limit=0", key, nil, nil, 400, "invalid_input"},
		{"half a position", http.MethodGet, "/segments?after_id=" + uuid.NewString(), key, nil, nil, 400, "invalid_input"},
		{"bad since", http.MethodGet, "/changes?since=yesterday", key, nil, nil, 400, "invalid_input"},
		{"unknown kind", http.MethodGet, "/newest?of=everything", key, nil, nil, 400, "invalid_input"},
	}
	for _, c := range cases {
		status, _, body := ask(c.method, c.path, c.token, c.header, c.body)
		if status != c.status || !strings.Contains(body, `"code":"`+c.code+`"`) {
			t.Errorf("%s: %d %s", c.name, status, body)
		}
	}

	status, header, body := ask(http.MethodGet, "/changes", key, nil, nil)
	if status != http.StatusOK || header.Get("Content-Encoding") != "" || !strings.Contains(body, `"server_time"`) {
		t.Fatalf("an old client without compression: %d %v %.100s", status, header, body)
	}
	status, header, body = ask(http.MethodPost, "/changes", key, map[string]string{"Content-Type": "application/json"}, []byte(`{"sessions":[]}`))
	if status != http.StatusOK || !strings.Contains(body, `"upserted":0`) {
		t.Fatalf("an old client sends plain JSON: %d %s", status, body)
	}
	status, header, body = ask(http.MethodGet, "/changes", key, map[string]string{"Accept-Encoding": "gzip"}, nil)
	if status != http.StatusOK || header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("a compressed answer: %d %v", status, header)
	}
	unpacked, err := gzip.NewReader(strings.NewReader(body))
	must(t, err)
	raw, err := io.ReadAll(unpacked)
	must(t, err)
	var changes syncer.Changes
	must(t, json.Unmarshal(raw, &changes))
}
