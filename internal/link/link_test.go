package link

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/store"
)

const token = "secret"

type stand struct {
	hub    *Hub
	server string
	proxy  string
}

func newStand(t *testing.T, fallback string) *stand {
	t.Helper()
	hub, err := NewHub(fallback, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	hub.ping, hub.silent = 100*time.Millisecond, 2*time.Second
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET(Path, handler.TokenAuth(token), gin.WrapF(hub.ServeLink))
	server := httptest.NewServer(router)
	proxy := httptest.NewServer(hub.Proxy())
	t.Cleanup(server.Close)
	t.Cleanup(proxy.Close)
	t.Cleanup(hub.Close)
	return &stand{hub: hub, server: server.URL, proxy: proxy.URL}
}

func quickLaptop(address, key string, api http.Handler) *Laptop {
	l := NewLaptop(address, key, api, zap.NewNop())
	l.ping, l.silent, l.retry, l.most = 100*time.Millisecond, 2*time.Second, 20*time.Millisecond, 200*time.Millisecond
	return l
}

func start(t *testing.T, l *Laptop) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the laptop side does not stop")
		}
	})
}

func (s *stand) connect(t *testing.T, address string, api http.Handler) *Laptop {
	t.Helper()
	l := quickLaptop(address, token, api)
	start(t, l)
	eventually(t, "the connection", func() bool { return s.hub.State().Connected })
	return l
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if done() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

type answer struct {
	status int
	header http.Header
	body   string
}

func ask(t *testing.T, method, address string, body io.Reader) answer {
	t.Helper()
	req, err := http.NewRequest(method, address, body)
	if err != nil {
		t.Error(err)
		return answer{}
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Error(err)
		return answer{}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Error(err)
	}
	return answer{resp.StatusCode, resp.Header, string(raw)}
}

func named(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, name) })
}

type recorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.seen = append(r.seen, req.Method+" "+req.URL.RequestURI()+" "+string(body))
	r.mu.Unlock()
	w.Header().Set("X-Answered-By", "recorder")
	w.WriteHeader(http.StatusCreated)
	_, _ = io.WriteString(w, `{"host":"`+req.Host+`"}`)
}

func (r *recorder) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

type wire struct {
	address string
	mu      sync.Mutex
	conns   []net.Conn
	frozen  atomic.Bool
}

func newWire(t *testing.T, target string) *wire {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{address: "http://" + listener.Addr().String()}
	t.Cleanup(func() {
		_ = listener.Close()
		w.cut()
	})
	go func() {
		for {
			in, err := listener.Accept()
			if err != nil {
				return
			}
			if w.frozen.Load() {
				_ = in.Close()
				continue
			}
			out, err := net.Dial("tcp", strings.TrimPrefix(target, "http://"))
			if err != nil {
				_ = in.Close()
				continue
			}
			w.mu.Lock()
			w.conns = append(w.conns, in, out)
			w.mu.Unlock()
			dead := &atomic.Bool{}
			go w.carry(in, out, dead)
			go w.carry(out, in, dead)
		}
	}()
	return w
}

func (w *wire) carry(from, to net.Conn, dead *atomic.Bool) {
	buf := make([]byte, 32<<10)
	for {
		n, err := from.Read(buf)
		if w.frozen.Load() {
			dead.Store(true)
		}
		if n > 0 && !dead.Load() {
			if _, werr := to.Write(buf[:n]); werr != nil {
				err = werr
			}
		}
		if err != nil {
			if !dead.Load() {
				_ = from.Close()
				_ = to.Close()
			}
			return
		}
	}
}

func (w *wire) cut() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range w.conns {
		_ = c.Close()
	}
	w.conns = nil
}

func TestOnlyWhatTheBotNeedsGoesThroughTheLink(t *testing.T) {
	for path, want := range map[string]bool{
		"/healthz": true, "/mcp": true, "/mcp/": true,
		"/api/v1/state": true, "/api/v1/sessions": true, "/api/v1/sessions/1/stop": true, "/api/v1/rpc/start-focus": true,
		"/api/v1/synchronize": true,
		"/api/v1/sync":        false, "/api/v1/sync/": false, "/api/v1/sync/changes": false, "/api/v1/sync/link": false,
		"/api/v1/rpc/../sync/changes": false, "/api/v1//sync/changes": false, "//api/v1/state": false, "/api/v1/./state": false,
		"/": false, "": false, "/debug": false, "/api/v2/state": false, "/api/v1": false, "api/v1/state": false,
	} {
		if got := Allowed(path); got != want {
			t.Errorf("%q: %v, want %v", path, got, want)
		}
	}
}

func TestRequestsReachTheLaptop(t *testing.T) {
	s := newStand(t, "")
	api := &recorder{}
	s.connect(t, s.server, api)

	got := ask(t, http.MethodPost, s.proxy+"/api/v1/sessions?from=2026-12-24", strings.NewReader(`{"kind":"focus"}`))
	if got.status != http.StatusCreated || got.header.Get("X-Answered-By") != "recorder" || got.body != `{"host":"localhost"}` {
		t.Fatalf("the answer of the laptop: %+v", got)
	}
	ask(t, http.MethodGet, s.proxy+"/healthz", nil)
	ask(t, http.MethodDelete, s.proxy+"/mcp", nil)
	want := []string{`POST /api/v1/sessions?from=2026-12-24 {"kind":"focus"}`, "GET /healthz ", "DELETE /mcp "}
	if seen := api.requests(); strings.Join(seen, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the laptop saw %q", seen)
	}
	for _, path := range []string{"/api/v1/sync/changes", "/api/v1/sync%2Fchanges", "/api/v1/rpc/%2e%2e/sync/changes", "/elsewhere"} {
		if got := ask(t, http.MethodGet, s.proxy+path, nil); got.status != http.StatusNotFound || !strings.Contains(got.body, `"not_found"`) {
			t.Fatalf("%s: %+v", path, got)
		}
	}
	if len(api.requests()) != len(want) {
		t.Fatalf("a forbidden path reached the laptop: %q", api.requests())
	}
}

func TestTheLaptopRefusesForbiddenPathsOnItsOwn(t *testing.T) {
	api := &recorder{}
	w := httptest.NewRecorder()
	quickLaptop("https://example.org/", token, api).answer(w, httptest.NewRequest(http.MethodGet, "/api/v1/sync/changes", nil))
	if w.Code != http.StatusNotFound || len(api.requests()) != 0 {
		t.Fatalf("%d, seen %q", w.Code, api.requests())
	}
	if got := quickLaptop("https://example.org/", token, api).address; got != "wss://example.org"+Path {
		t.Fatalf("the address of the link: %s", got)
	}
}

func TestManyRequestsAtOnceAndALargeAnswer(t *testing.T) {
	s := newStand(t, "")
	release := make(chan struct{})
	large := bytes.Repeat([]byte("pomodoro"), 1<<20)
	s.connect(t, s.server, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/slow":
			<-release
			_, _ = io.WriteString(w, "slow")
		case "/api/v1/large":
			_, _ = w.Write(large)
		case "/api/v1/echo":
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write(body)
		default:
			_, _ = io.WriteString(w, r.URL.Query().Get("n"))
		}
	}))

	slow := make(chan answer, 1)
	go func() { slow <- ask(t, http.MethodGet, s.proxy+"/api/v1/slow", nil) }()
	var wg sync.WaitGroup
	for i := range 80 {
		wg.Go(func() {
			if got := ask(t, http.MethodGet, fmt.Sprintf("%s/api/v1/n?n=%d", s.proxy, i), nil); got.body != fmt.Sprint(i) {
				t.Errorf("request %d got %+v", i, got)
			}
		})
	}
	wg.Wait()
	if got := ask(t, http.MethodGet, s.proxy+"/api/v1/large", nil); got.body != string(large) {
		t.Fatalf("%d bytes of %d arrived", len(got.body), len(large))
	}
	if got := ask(t, http.MethodPost, s.proxy+"/api/v1/echo", bytes.NewReader(large)); got.body != string(large) {
		t.Fatalf("%d bytes of %d came back", len(got.body), len(large))
	}
	close(release)
	if got := <-slow; got.body != "slow" {
		t.Fatalf("the slow request: %+v", got)
	}
}

func TestACancelledRequestIsCancelledOnTheLaptop(t *testing.T) {
	s := newStand(t, "")
	started, cancelled := make(chan struct{}), make(chan struct{})
	s.connect(t, s.server, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.proxy+"/api/v1/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	cancel()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the laptop still works on a cancelled request")
	}
}

func TestABreakInTheMiddleOfARequestRepeatsNothing(t *testing.T) {
	bridge := &recorder{}
	old := httptest.NewServer(bridge)
	t.Cleanup(old.Close)
	s := newStand(t, old.URL)
	through := newWire(t, s.server)
	var calls atomic.Int32
	started := make(chan struct{}, 8)
	s.connect(t, through.address, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sessions" {
			_, _ = io.WriteString(w, "alive")
			return
		}
		calls.Add(1)
		started <- struct{}{}
		<-r.Context().Done()
	}))

	result := make(chan answer, 1)
	go func() {
		result <- ask(t, http.MethodPost, s.proxy+"/api/v1/sessions", strings.NewReader(`{"kind":"focus"}`))
	}()
	<-started
	through.cut()
	got := <-result
	if got.status != http.StatusBadGateway || !strings.Contains(got.body, `"laptop_unreachable"`) {
		t.Fatalf("the broken request: %+v", got)
	}
	eventually(t, "the reconnection", func() bool {
		return s.hub.State().Connected && ask(t, http.MethodGet, s.proxy+"/api/v1/state", nil).body == "alive"
	})
	if calls.Load() != 1 {
		t.Fatalf("the request was carried out %d times", calls.Load())
	}
	for _, seen := range bridge.requests() {
		if strings.HasPrefix(seen, "POST") {
			t.Fatalf("a request that may have arrived was repeated through the fallback: %q", seen)
		}
	}
}

func TestADeadConnectionIsNoticedByBothSides(t *testing.T) {
	s := newStand(t, "")
	through := newWire(t, s.server)
	s.connect(t, through.address, named("laptop"))
	time.Sleep(3 * time.Second)
	if !s.hub.State().Connected {
		t.Fatal("a quiet connection is dropped")
	}
	began := time.Now()
	since := *s.hub.State().Since

	through.frozen.Store(true)
	eventually(t, "the server noticing", func() bool { return !s.hub.State().Connected })
	if took := time.Since(began); took > 4*time.Second {
		t.Fatalf("noticed after %s", took)
	}
	through.frozen.Store(false)
	eventually(t, "the laptop coming back", func() bool {
		state := s.hub.State()
		return state.Connected && state.Since.After(since)
	})
	if got := ask(t, http.MethodGet, s.proxy+"/api/v1/state", nil); got.body != "laptop" {
		t.Fatalf("after the return: %+v", got)
	}
}

func TestANewConnectionTakesOverFromTheOld(t *testing.T) {
	s := newStand(t, "")
	first := quickLaptop(s.server, token, named("first"))
	first.most = 30 * time.Second
	start(t, first)
	eventually(t, "the first", func() bool { return s.hub.State().Connected })
	s.connect(t, s.server, named("second"))
	eventually(t, "the second", func() bool { return ask(t, http.MethodGet, s.proxy+"/api/v1/state", nil).body == "second" })
	for range 20 {
		time.Sleep(50 * time.Millisecond)
		if got := ask(t, http.MethodGet, s.proxy+"/api/v1/state", nil); got.body != "second" {
			t.Fatalf("the replaced connection fights back: %+v", got)
		}
	}
}

func TestWithoutTheLaptop(t *testing.T) {
	alone := newStand(t, "")
	began := time.Now()
	got := ask(t, http.MethodPost, alone.proxy+"/api/v1/sessions", strings.NewReader(`{}`))
	if got.status != http.StatusBadGateway || !strings.Contains(got.body, `"laptop_offline"`) || got.header.Get("Content-Type") != "application/json" {
		t.Fatalf("with nowhere to go: %+v", got)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the refusal took %s", took)
	}

	bridge := &recorder{}
	old := httptest.NewServer(bridge)
	t.Cleanup(old.Close)
	s := newStand(t, old.URL+"/")
	got = ask(t, http.MethodPost, s.proxy+"/api/v1/sessions?x=1", strings.NewReader(`{"kind":"focus"}`))
	if got.status != http.StatusCreated || got.header.Get("X-Answered-By") != "recorder" {
		t.Fatalf("through the fallback: %+v", got)
	}
	if seen := bridge.requests(); len(seen) != 1 || seen[0] != `POST /api/v1/sessions?x=1 {"kind":"focus"}` {
		t.Fatalf("the fallback saw %q", seen)
	}
	s.connect(t, s.server, named("laptop"))
	if got := ask(t, http.MethodGet, s.proxy+"/api/v1/state", nil); got.body != "laptop" || len(bridge.requests()) != 1 {
		t.Fatalf("the connected laptop is bypassed: %+v", got)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	broken := newStand(t, gone.URL)
	if got := ask(t, http.MethodGet, broken.proxy+"/api/v1/state", nil); got.status != http.StatusBadGateway || !strings.Contains(got.body, `"bridge_unreachable"`) {
		t.Fatalf("with a dead fallback: %+v", got)
	}
	if _, err := NewHub("172.17.0.1:18082", zap.NewNop()); err == nil {
		t.Fatal("a fallback without a scheme is accepted")
	}
}

func TestTheLinkNeedsTheToken(t *testing.T) {
	s := newStand(t, "")
	status := func(key string) answer {
		req, err := http.NewRequest(http.MethodGet, s.server+Path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return answer{status: resp.StatusCode, body: string(raw)}
	}
	start(t, quickLaptop(s.server, "other", named("stranger")))
	time.Sleep(500 * time.Millisecond)
	if s.hub.State().Connected {
		t.Fatal("a stranger is connected")
	}
	if got := status("other"); got.status != http.StatusUnauthorized {
		t.Fatalf("the status with a wrong token: %+v", got)
	}
	if got := status(token); got.status != http.StatusOK || strings.TrimSpace(got.body) != `{"connected":false}` {
		t.Fatalf("the status without the laptop: %+v", got)
	}
	s.connect(t, s.server, named("laptop"))
	var state State
	if err := json.Unmarshal([]byte(status(token).body), &state); err != nil || !state.Connected || state.Since == nil || time.Since(*state.Since) > time.Minute {
		t.Fatalf("the status with the laptop: %+v %v", state, err)
	}
}

func TestAfterSleepTheConnectionIsMadeAtOnce(t *testing.T) {
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	if slept(now, now.Add(6*time.Second), 5*time.Second) || !slept(now, now.Add(time.Hour), 5*time.Second) {
		t.Fatal("sleep is not told from an ordinary tick")
	}

	s := newStand(t, "")
	through := newWire(t, s.server)
	through.frozen.Store(true)
	l := quickLaptop(through.address, token, named("laptop"))
	l.retry, l.most = time.Minute, time.Minute
	start(t, l)
	time.Sleep(300 * time.Millisecond)
	through.frozen.Store(false)
	time.Sleep(200 * time.Millisecond)
	if s.hub.State().Connected {
		t.Fatal("connected without waiting for the pause to end")
	}
	l.Reconnect()
	eventually(t, "the immediate connection", func() bool { return s.hub.State().Connected })
}

type asBot struct{}

func (asBot) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Host = "host.docker.internal:8087"
	return http.DefaultTransport.RoundTrip(req)
}

func TestTheBotUsesMCPThroughTheLink(t *testing.T) {
	db, err := localdb.Open(filepath.Join(t.TempDir(), "laptop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localdb.Close(db) })
	st := store.NewWithDB(db)
	eng := engine.New(st, engine.SystemClock())
	if err := eng.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	api := handler.New(eng, st, nil, zap.NewNop()).Router()

	direct := httptest.NewServer(api)
	t.Cleanup(direct.Close)
	req, err := http.NewRequest(http.MethodPost, direct.URL+"/mcp", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: asBot{}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("the local API accepts a foreign Host: %d", resp.StatusCode)
	}

	s := newStand(t, "")
	s.connect(t, s.server, api)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "bot", Version: "1"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: s.proxy + "/mcp", HTTPClient: &http.Client{Transport: asBot{}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) < 4 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "start_focus", Arguments: map[string]any{"label": "Учёба"}})
	if err != nil || res.IsError {
		t.Fatalf("start_focus: %+v %v", res, err)
	}
	if got := eng.Snapshot(); got.Phase != engine.PhaseFocus {
		t.Fatalf("the pomodoro did not start: %s", got.Phase)
	}
	if got := ask(t, http.MethodGet, s.proxy+"/api/v1/sessions/active", nil); got.status != http.StatusOK || !strings.Contains(got.body, "Учёба") {
		t.Fatalf("the active session over REST: %+v", got)
	}
}
