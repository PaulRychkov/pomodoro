package activity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestInputFilterIgnoresPeriodicSyntheticInput(t *testing.T) {
	var f InputFilter
	base := t0
	f.Observe(base)
	for i := 1; i <= 6; i++ {
		f.Observe(base.Add(time.Duration(i) * 61 * time.Second))
	}
	if f.Period() < 58*time.Second || f.Period() > 64*time.Second {
		t.Fatalf("period not detected: %v", f.Period())
	}
	eff := f.Observe(base.Add(7 * 61 * time.Second))
	if !eff.Before(base.Add(5 * 61 * time.Second)) {
		t.Fatalf("periodic input must not count as activity, effective=%v", eff.Sub(base))
	}
	burst := base.Add(7*61*time.Second + 5*time.Second)
	if got := f.Observe(burst); !got.Equal(burst) {
		t.Fatalf("burst must count as activity, got %v", got.Sub(base))
	}
	typing := burst
	for i := 0; i < 10; i++ {
		typing = typing.Add(3 * time.Second)
		f.Observe(typing)
	}
	keepAlive := typing.Add(61 * time.Second)
	if got := f.Observe(keepAlive); !got.Equal(typing) {
		t.Fatalf("keep-alive a period after real typing must be ignored without relearning, got %v", got.Sub(typing))
	}
	if got := f.Observe(keepAlive.Add(62 * time.Second)); !got.Equal(typing) {
		t.Fatalf("second keep-alive must be ignored too, got %v", got.Sub(typing))
	}
	click := keepAlive.Add(62*time.Second + 25*time.Second)
	if got := f.Observe(click); !got.Equal(click) {
		t.Fatalf("an off-period click is real input")
	}
}

func TestInputFilterKeepsSporadicInput(t *testing.T) {
	var f InputFilter
	f.Observe(t0)
	for _, s := range []int{40, 95, 170, 200, 290} {
		at := t0.Add(time.Duration(s) * time.Second)
		if got := f.Observe(at); !got.Equal(at) {
			t.Fatalf("sporadic input at %ds ignored", s)
		}
	}
}

func TestThresholds(t *testing.T) {
	th := DefaultThresholds()
	cases := []struct {
		v        Verdict
		changing bool
		want     time.Duration
	}{
		{Verdict{Kind: models.ActivityUseful}, false, 30 * time.Second},
		{Verdict{Kind: models.ActivityUseful, Reading: true}, false, 30 * time.Second},
		{Verdict{Kind: models.ActivityUseful}, true, 30 * time.Second},
		{Verdict{Kind: models.ActivityUseful, Media: true}, true, 10 * time.Minute},
		{Verdict{Kind: models.ActivityUseful, Media: true}, false, 30 * time.Second},
		{Verdict{Kind: models.ActivityRemote}, false, 30 * time.Second},
		{Verdict{Kind: models.ActivityRemote, Media: true}, true, 30 * time.Second},
	}
	for _, c := range cases {
		if got := th.For(c.v, c.changing); got != c.want {
			t.Errorf("%+v changing=%v: got %v want %v", c.v, c.changing, got, c.want)
		}
	}
}

func TestRules(t *testing.T) {
	nodes := Flatten(liveTree())
	cases := []struct {
		app, title string
		kind       string
		node       string
		newAct     string
	}{
		{"code", "Продолжение работы - game-development - Visual Studio Code", models.ActivityUseful, "topic-ai", ""},
		{"windowsterminal", "✳ Claude Code", models.ActivityUseful, "topic-ai", ""},
		{"chrome", "New session - Claude - Google Chrome", models.ActivityUseful, "topic-ai", ""},
		{"chrome", "Top 10 funny fails - YouTube - Google Chrome", models.ActivityRest, "", ""},
		{"chrome", "Go env explained: GOOS, GOARCH tutorial - YouTube - Google Chrome", models.ActivityUseful, "task-goenv", ""},
		{"msedge", "How I structure Go services | by Someone | Medium - Microsoft Edge", models.ActivityUseful, "", "Чтение статей и документации"},
		{"chrome", "Главные новости дня — Лента.ру - Google Chrome", models.ActivityRest, "", ""},
		{"chrome", "Вакансии Go-разработчика — hh.ru - Google Chrome", models.ActivityUseful, "topic-job", ""},
		{"chrome", "Monkeytype - Google Chrome", models.ActivityUseful, "topic-typing", ""},
		{"steam", "Steam", models.ActivityRest, "", ""},
		{"telegram", "Telegram", models.ActivityUseful, "", "Переписка"},
		{"outlook", "Входящие - pavel@example.com - Outlook", models.ActivityUseful, "", "Почта"},
		{"chrome", "Входящие (3) - Gmail - Google Chrome", models.ActivityUseful, "", "Почта"},
		{"chrome", "Telegram Web - Google Chrome", models.ActivityUseful, "", "Переписка"},
		{"msrdc", "Desktop (Personal)", models.ActivityRemote, "", ""},
	}
	for _, c := range cases {
		v := Rules{}.Classify(Input{Window: Window{App: c.app, Title: c.title}, Nodes: nodes})
		if v.Kind != c.kind || v.NodeID != c.node || v.NewActivity != c.newAct {
			t.Errorf("%s %q: got kind=%s node=%s new=%q", c.app, c.title, v.Kind, v.NodeID, v.NewActivity)
		}
	}
}

func TestRunningAIAgentMeansAIProjects(t *testing.T) {
	w := Window{App: "code", Title: "Разгон и андервольт ноут… - game-development - Visual Studio Code"}
	if v := (Rules{}).Classify(Input{Window: w}); v.Category != CategoryProgramming {
		t.Fatalf("plain editor is programming, got %s", v.Category)
	}
	w.AIAgent = "claude"
	v := Rules{}.Classify(Input{Window: w, Nodes: Flatten(liveTree())})
	if v.Category != CategoryAI || v.NodeID != "topic-ai" {
		t.Fatalf("editor with Claude Code running is AI project work, got %s node=%s", v.Category, v.NodeID)
	}
}

func TestVerdictResolve(t *testing.T) {
	nodes := Flatten(liveTree())
	v := Verdict{NodeID: "topic-work"}
	v.resolve(nodes)
	if b := v.Binding(); b == nil || b.Label == nil || *b.Label != "Работа" {
		t.Fatalf("topic without a general task binds by label: %+v", b)
	}
	v = Verdict{NewActivity: "работа с ии и другое"}
	v.resolve(nodes)
	if v.NodeID != "topic-ai" || v.Binding().Task.ExternalID != "task-ai" {
		t.Fatalf("a proposed name equal to an existing node must reuse it: %+v", v)
	}
	v = Verdict{NodeID: "missing"}
	v.resolve(nodes)
	if v.Binding() != nil || v.NodeID != "" {
		t.Fatalf("unknown node ids are dropped: %+v", v)
	}
}

func TestAgentRequestAndAnswer(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		fence := strings.Repeat("`", 3)
		content := fence + "json\n" + `{"useful":true,"category":"ai_projects","node_id":"topic-ai","new_activity":"","new_parent_id":"","reading":false,"media":false,"summary":"чат с агентом"}` + "\n" + fence
		resp, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
		_, _ = w.Write(resp)
	}))
	defer srv.Close()
	a := NewAgent(AgentConfig{URL: srv.URL, Key: "k", Screenshots: true})
	v, err := a.Classify(context.Background(), Input{
		Window: Window{App: "code", Title: "Claude Code"},
		Nodes:  Flatten(liveTree()),
		Shot:   []byte{1, 2, 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != models.ActivityUseful || v.NodeID != "topic-ai" || v.Detector != DetectorAgent {
		t.Fatalf("verdict %+v", v)
	}
	raw, _ := json.Marshal(got)
	if !strings.Contains(string(raw), "data:image/jpeg;base64,AQID") || !strings.Contains(string(raw), "topic-ai | Работа с ИИ и другое") {
		t.Fatalf("request must carry the screenshot and the tree: %s", raw)
	}
	if got["model"] != "meta/muse-ember" {
		t.Fatalf("model %v", got["model"])
	}
}

func TestAgentBacksOffOnRejectedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"User not found.","code":401}}`)
	}))
	defer srv.Close()
	a := NewAgent(AgentConfig{URL: srv.URL, Key: "k"})
	if _, err := a.Classify(context.Background(), Input{}); err == nil {
		t.Fatal("expected error")
	}
	if a.Ready() {
		t.Fatal("rejected key must pause the agent")
	}
	st := a.Status()
	if !strings.Contains(st.LastError, "401") || st.PausedTill == "" {
		t.Fatalf("status %+v", st)
	}
}

func TestAgentKeepsThePaceOfTheProvider(t *testing.T) {
	const allowed = 3
	clock := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	var served []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		recent := 0
		for _, at := range served {
			if clock.Sub(at) < time.Minute {
				recent++
			}
		}
		if recent >= allowed {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"Rate limit exceeded: limit of 3 requests per minute reached. Retry after 20s."}}`)
			return
		}
		served = append(served, clock)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"useful\":true,\"category\":\"mail\"}"}}]}`)
	}))
	defer srv.Close()
	a := NewAgent(AgentConfig{URL: srv.URL, Key: "k", MinInterval: time.Second})
	a.now = func() time.Time { return clock }

	refusals := 0
	for end := clock.Add(10 * time.Minute); clock.Before(end); clock = clock.Add(time.Second) {
		if !a.Ready() {
			continue
		}
		if _, err := a.Classify(context.Background(), Input{}); err != nil {
			if !errors.Is(err, ErrAgentUnavailable) {
				t.Fatalf("the window must be asked about again: %v", err)
			}
			refusals++
		}
	}
	if refusals != 1 {
		t.Fatalf("one refusal is enough to learn the pace, got %d", refusals)
	}
	if len(served) < 9*allowed {
		t.Fatalf("the agent must keep working at the allowed pace, answered %d", len(served))
	}
}

func TestAgentWaitsLongerWhenTheQuotaIsGone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	clock := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	a := NewAgent(AgentConfig{URL: srv.URL, Key: "k"})
	a.now = func() time.Time { return clock }
	if _, err := a.Classify(context.Background(), Input{}); err == nil || errors.Is(err, ErrAgentUnavailable) {
		t.Fatalf("a lost quota is a failure, got %v", err)
	}
	clock = clock.Add(59 * time.Minute)
	if a.Ready() {
		t.Fatal("the provider asked to wait an hour")
	}
	clock = clock.Add(2 * time.Minute)
	if !a.Ready() {
		t.Fatal("the agent must come back after the wait")
	}
}

func TestAgentAsksAgainWhenTheAnswerIsCutShort(t *testing.T) {
	var budgets []float64
	answers := []string{"", `{"useful": true, "category": "english", "node_id": "top`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		budgets = append(budgets, req["max_tokens"].(float64))
		content, reason := `{"useful":true,"category":"english","node_id":"topic-en"}`, "stop"
		if len(budgets) <= len(answers) && len(budgets)%2 == 1 {
			content, reason = answers[len(budgets)/2], "length"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}, "finish_reason": reason}}})
	}))
	defer srv.Close()
	a := NewAgent(AgentConfig{URL: srv.URL, Key: "k", MinInterval: time.Nanosecond})
	v, err := a.Classify(context.Background(), Input{})
	if err != nil || v.NodeID != "topic-en" {
		t.Fatalf("%+v %v", v, err)
	}
	if len(budgets) != 2 || budgets[1] <= budgets[0] {
		t.Fatalf("the second question needs a larger budget: %v", budgets)
	}
	if got := a.Status().CallsToday; got != 2 {
		t.Fatalf("both questions count, got %d", got)
	}
}

func TestUnusableAnswerDoesNotSilenceTheAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`)
	}))
	defer srv.Close()
	a := NewAgent(AgentConfig{URL: srv.URL, Key: "k", MinInterval: time.Nanosecond})
	if _, err := a.Classify(context.Background(), Input{}); err == nil || !strings.Contains(err.Error(), "length") {
		t.Fatalf("the reason must be in the error: %v", err)
	}
	time.Sleep(time.Millisecond)
	if !a.Ready() {
		t.Fatal("one unusable answer must not stop questions about other windows")
	}
}

func TestAgentWithoutKeyIsDisabled(t *testing.T) {
	a := NewAgent(AgentConfig{})
	if a.Ready() || a.Status().Enabled {
		t.Fatal("agent without a key must stay disabled")
	}
}

func TestUselessAnswerDropsNodes(t *testing.T) {
	v, err := parseAnswer(`{"useful":false,"category":"news","node_id":"topic-ai","new_activity":"x"}`)
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != models.ActivityRest || v.NodeID != "" || v.NewActivity != "" {
		t.Fatalf("%+v", v)
	}
}

func TestHumanInputIgnoresLoneTechnicalEvents(t *testing.T) {
	var h HumanInput
	base := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	h.Observe(base)
	for i := 1; i <= 5; i++ {
		h.Observe(base.Add(time.Duration(i)*time.Minute + time.Duration(i%3)*7*time.Second))
	}
	if got := h.Last(); !got.Equal(base) {
		t.Fatalf("lone events once a minute must not count as a person: last human input %s", got.Sub(base))
	}
	pair := base.Add(10 * time.Minute)
	h.Observe(pair)
	h.Observe(pair.Add(300 * time.Millisecond))
	if got := h.Last(); !got.Equal(base) {
		t.Fatalf("two events are a jiggle, not a person: last human input %s", got.Sub(base))
	}
}

func TestHumanInputTakesBurstsAndSteadyTyping(t *testing.T) {
	var h HumanInput
	base := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	h.Observe(base)
	move := base.Add(time.Minute)
	for i := 0; i < 5; i++ {
		h.Observe(move.Add(time.Duration(i) * 100 * time.Millisecond))
	}
	if got := h.Last(); !got.Equal(move.Add(400 * time.Millisecond)) {
		t.Fatalf("a mouse move is a person: last human input %s", got.Sub(move))
	}
	typing := base.Add(2 * time.Minute)
	for i := 0; i < 6; i++ {
		h.Observe(typing.Add(time.Duration(i) * 1100 * time.Millisecond))
	}
	if got := h.Last(); !got.Equal(typing.Add(5500 * time.Millisecond)) {
		t.Fatalf("a key a second is a person: last human input %s", got.Sub(typing))
	}
}
