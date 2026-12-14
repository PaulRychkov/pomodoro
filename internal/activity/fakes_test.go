package activity

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func liveTree() []Tree {
	return []Tree{
		{Kind: "topic", ID: "topic-en", Name: "Английский", Source: "tasks", BindTaskID: "task-en"},
		{Kind: "topic", ID: "topic-job", Name: "Поиск работы", Source: "tasks", BindTaskID: "task-job", Children: []Tree{
			{Kind: "topic", ID: "topic-go", Name: "go", Source: "tasks", BindTaskID: "task-job", Children: []Tree{
				{Kind: "task", ID: "task-goenv", Name: "go env; ключевые переменные: GOOS, GOARCH, CGO_ENABLED, GOFLAGS", Source: "tasks", BindTaskID: "task-goenv"},
			}},
		}},
		{Kind: "topic", ID: "topic-work", Name: "Работа"},
		{Kind: "topic", ID: "topic-ai", Name: "Работа с ИИ и другое", Source: "tasks", BindTaskID: "task-ai"},
		{Kind: "topic", ID: "topic-typing", Name: "Слепая печать", Source: "tasks", BindTaskID: "task-typing"},
	}
}

type fakeSampler struct {
	sample  Sample
	thumb   []byte
	shots   int
	samples int
}

func (f *fakeSampler) Sample(now time.Time) (Sample, error) {
	f.samples++
	s := f.sample
	s.At = now
	classify(&s, 4242)
	return s, nil
}

func (f *fakeSampler) Foreground() (Window, error) { return f.sample.Window, nil }

func (f *fakeSampler) Thumb(Window) ([]byte, error) {
	if f.thumb == nil {
		return make([]byte, thumbWidth*thumbHeight), nil
	}
	return f.thumb, nil
}

func (f *fakeSampler) Shot(Window, int) ([]byte, error) {
	f.shots++
	return []byte{0xff, 0xd8, 0xff}, nil
}

type call struct {
	name    string
	at      time.Time
	binding engine.Binding
	since   time.Time
}

type fakeControl struct {
	state       engine.State
	calls       []call
	restShown   bool
	restSince   time.Time
	published   Status
	parked      *engine.State
	parkedBreak *engine.State
	withdraws   bool
}

func (f *fakeControl) Snapshot() engine.State { return f.state }

func (f *fakeControl) StartActivity(_ context.Context, b engine.Binding, since time.Time) (*uuid.UUID, error) {
	if f.state.SessionID != nil && f.state.Phase != engine.PhaseFocus {
		brk := f.state
		brk.Paused = true
		f.parkedBreak = &brk
	}
	f.calls = append(f.calls, call{name: "start", binding: b, since: since})
	if f.parked != nil {
		resumed := *f.parked
		resumed.Paused = false
		f.state, f.parked = resumed, nil
		return resumed.SessionID, nil
	}
	id := uuid.New()
	f.state.SessionID = &id
	f.state.Phase = engine.PhaseFocus
	f.state.Paused = false
	f.state.Label = b.Label
	f.state.Task = b.Task
	return &id, nil
}

func (f *fakeControl) UndoBreak(context.Context) error {
	if f.state.SessionID == nil || f.state.Phase == engine.PhaseFocus || f.state.Paused {
		return engine.ErrNoBreakToUndo
	}
	f.calls = append(f.calls, call{name: "undo_break"})
	f.state = engine.State{NextPhase: engine.PhaseFocus, CompletedToday: f.state.CompletedToday}
	return nil
}

func (f *fakeControl) TakeBreak(_ context.Context, at time.Time) error {
	focus := f.state.SessionID != nil && f.state.Phase == engine.PhaseFocus
	due := f.state.NextPhase == engine.PhaseShortBreak || f.state.NextPhase == engine.PhaseLongBreak
	if !focus && !due {
		return engine.ErrNothingToBreak
	}
	if focus && f.withdraws {
		f.state = engine.State{Phase: engine.PhaseIdle, NextPhase: engine.PhaseFocus, AwaitsReturn: true}
		f.calls = append(f.calls, call{name: "take_break", at: at})
		return nil
	}
	if focus {
		parked := f.state
		parked.Paused = true
		f.parked = &parked
	}
	brk := engine.State{Phase: engine.PhaseShortBreak, NextPhase: engine.PhaseShortBreak}
	if f.parkedBreak != nil {
		brk = *f.parkedBreak
		brk.Paused = false
		f.parkedBreak = nil
	} else {
		id := uuid.New()
		brk.SessionID = &id
	}
	f.state = brk
	f.calls = append(f.calls, call{name: "take_break", at: at})
	return nil
}

func (f *fakeControl) PauseAt(_ context.Context, _ uuid.UUID, at time.Time) error {
	f.state.Paused = true
	f.calls = append(f.calls, call{name: "pause", at: at})
	return nil
}

func (f *fakeControl) Resume(context.Context, uuid.UUID) error {
	f.state.Paused = false
	f.calls = append(f.calls, call{name: "resume"})
	return nil
}

func (f *fakeControl) Retitle(_ context.Context, _ uuid.UUID, b engine.Binding) error {
	f.state.Label = b.Label
	f.state.Task = b.Task
	f.calls = append(f.calls, call{name: "retitle", binding: b})
	return nil
}

func (f *fakeControl) StartBreak(context.Context) error {
	id := uuid.New()
	f.state.SessionID = &id
	f.state.Phase = f.state.NextPhase
	f.calls = append(f.calls, call{name: "break"})
	return nil
}

func (f *fakeControl) ShowRest(since time.Time) {
	f.restShown = true
	f.restSince = since
	f.calls = append(f.calls, call{name: "show_rest", at: since})
}

func (f *fakeControl) HideRest() {
	f.restShown = false
	f.calls = append(f.calls, call{name: "hide_rest"})
}

func (f *fakeControl) Publish(st Status) { f.published = st }

func (f *fakeControl) names() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.name)
	}
	return out
}

func (f *fakeControl) count(name string) int {
	n := 0
	for _, c := range f.calls {
		if c.name == name {
			n++
		}
	}
	return n
}

func (f *fakeControl) find(name string) (call, bool) {
	for _, c := range f.calls {
		if c.name == name {
			return c, true
		}
	}
	return call{}, false
}

type fakeCatalog struct {
	tree []Tree
}

func (f *fakeCatalog) Tree(context.Context) ([]Tree, error) { return f.tree, nil }

func (f *fakeCatalog) RemoteBinding(context.Context) (engine.Binding, string) {
	return engine.Binding{Task: &models.TaskRef{Source: "tasks", ExternalID: "task-work", TitleSnapshot: "Работа"}}, "Работа"
}

type memSegments struct {
	rows map[uuid.UUID]models.ActivitySegment
}

func (m *memSegments) SaveSegment(_ context.Context, s *models.ActivitySegment) error {
	if m.rows == nil {
		m.rows = map[uuid.UUID]models.ActivitySegment{}
	}
	m.rows[s.ID] = *s
	return nil
}

func (m *memSegments) ListSegments(_ context.Context, from, to time.Time) ([]models.ActivitySegment, error) {
	var out []models.ActivitySegment
	for _, s := range m.rows {
		if s.StartedAt.Before(to) && s.EndedAt.After(from) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memSegments) ListSessionSegments(_ context.Context, sessionID uuid.UUID) ([]models.ActivitySegment, error) {
	var out []models.ActivitySegment
	for _, s := range m.rows {
		if s.SessionID != nil && *s.SessionID == sessionID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memSegments) PruneSegments(context.Context, time.Time) error { return nil }

func (m *memSegments) byKind(kind string) []models.ActivitySegment {
	var out []models.ActivitySegment
	for _, s := range m.rows {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

type fakeAgent struct {
	verdict Verdict
	err     error
	calls   int
	last    Input
}

func (f *fakeAgent) Classify(_ context.Context, in Input) (Verdict, error) {
	f.calls++
	f.last = in
	return f.verdict, f.err
}

func (f *fakeAgent) Ready() bool { return true }

func (f *fakeAgent) WantsScreenshot() bool { return true }

func (f *fakeAgent) Status() AgentStatus { return AgentStatus{Enabled: true} }

type harness struct {
	now     time.Time
	sampler *fakeSampler
	control *fakeControl
	catalog *fakeCatalog
	store   *memSegments
	agent   *fakeAgent
	cfg     models.ActivityConfig
	tracker *Tracker
}

func newHarness(agent *fakeAgent) *harness {
	h := &harness{
		now:     t0,
		sampler: &fakeSampler{},
		control: &fakeControl{state: engine.State{Phase: engine.PhaseIdle, NextPhase: engine.PhaseFocus}},
		catalog: &fakeCatalog{tree: liveTree()},
		store:   &memSegments{},
		agent:   agent,
		cfg:     models.ActivityConfig{Track: true, AutoFocus: true, AutoBreak: true},
	}
	opt := DefaultOptions()
	opt.Async = false
	deps := Deps{
		Sampler:  h.sampler,
		Control:  h.control,
		Catalog:  h.catalog,
		Store:    h.store,
		Settings: func() models.ActivityConfig { return h.cfg },
		Now:      func() time.Time { return h.now },
	}
	if agent != nil {
		deps.Agent = agent
	}
	h.tracker = NewTracker(opt, deps)
	return h
}

func (h *harness) window(app, title string) {
	h.sampler.sample.Window = Window{Handle: 1, PID: 100, App: app, Title: title}
}

func (h *harness) typing() {
	h.sampler.sample.LastInput = h.now
}

func (h *harness) run(d time.Duration, active bool) {
	end := h.now.Add(d)
	for h.now.Before(end) {
		h.now = h.now.Add(2 * time.Second)
		if active {
			h.typing()
		}
		h.tracker.Tick(context.Background())
	}
}
