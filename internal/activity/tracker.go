package activity

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

type Controller interface {
	Snapshot() engine.State
	StartActivity(ctx context.Context, b engine.Binding, since time.Time) (*uuid.UUID, error)
	PauseAt(ctx context.Context, id uuid.UUID, at time.Time) error
	Resume(ctx context.Context, id uuid.UUID) error
	Retitle(ctx context.Context, id uuid.UUID, b engine.Binding) error
	StartBreak(ctx context.Context) error
	TakeBreak(ctx context.Context, at time.Time) error
	UndoBreak(ctx context.Context) error
	ShowRest(since time.Time)
	HideRest()
	Publish(st Status)
}

type Catalog interface {
	Tree(ctx context.Context) ([]Tree, error)
	RemoteBinding(ctx context.Context) (engine.Binding, string)
}

type Classifier interface {
	Classify(ctx context.Context, in Input) (Verdict, error)
	Ready() bool
	WantsScreenshot() bool
	Status() AgentStatus
}

type Options struct {
	Tick       time.Duration
	ThumbEvery int
	Thresholds Thresholds
	Settle     time.Duration
	Recheck    time.Duration
	CacheTTL   time.Duration
	FailTTL    time.Duration
	CarryFor   time.Duration
	LockGrace  time.Duration
	RestGrace  time.Duration
	StartAfter time.Duration
	AsideFor   time.Duration
	WorkGap    time.Duration
	SleepGap   time.Duration

	StartInputs   int
	ResumeInputs  int
	ResumeAfter   time.Duration
	RetitleMargin time.Duration
	TreeTTL       time.Duration
	FlushEvery    time.Duration
	Retention     time.Duration
	HoldAfter     time.Duration
	StopPause     time.Duration
	Async         bool
}

func DefaultOptions() Options {
	return Options{
		Tick:       2 * time.Second,
		ThumbEvery: 3,
		Thresholds: DefaultThresholds(),
		Settle:     5 * time.Second,
		Recheck:    2 * time.Minute,
		CacheTTL:   10 * time.Minute,
		FailTTL:    2 * time.Minute,
		CarryFor:   70 * time.Second,
		LockGrace:  10 * time.Second,
		RestGrace:  10 * time.Second,
		StartAfter: time.Minute,
		AsideFor:   30 * time.Second,
		WorkGap:    time.Minute,
		SleepGap:   time.Minute,

		StartInputs:   6,
		ResumeInputs:  2,
		ResumeAfter:   6 * time.Second,
		RetitleMargin: 20 * time.Second,
		TreeTTL:       time.Minute,
		FlushEvery:    time.Minute,
		Retention:     180 * 24 * time.Hour,
		HoldAfter:     30 * time.Second,
		StopPause:     15 * time.Minute,
		Async:         true,
	}
}

type Deps struct {
	Sampler  Sampler
	Agent    Classifier
	Control  Controller
	Catalog  Catalog
	Store    SegmentStore
	Settings func() models.ActivityConfig
	Active   func(now time.Time) bool
	Now      func() time.Time
	Log      *zap.Logger
}

const (
	staleKeep    = time.Hour
	actTimeout   = 15 * time.Second
	keySeparator = "\x00"
)

type cached struct {
	v      Verdict
	at     time.Time
	until  time.Time
	failed bool
}

type effort struct {
	spent  time.Duration
	inputs int
}

func (e *effort) add(step time.Duration, input bool) {
	e.spent += step
	if input {
		e.inputs++
	}
}

func (e effort) reaches(spent time.Duration, inputs int) bool {
	return e.spent >= spent && e.inputs >= inputs
}

type Tracker struct {
	opt  Options
	deps Deps

	mu       sync.Mutex
	cache    map[string]cached
	pending  map[string]bool
	status   Status
	current  *models.ActivitySegment
	tracking bool
	seenAt   time.Time

	ticks           int
	input           InputFilter
	screen          ScreenWatch
	nodes           []Node
	nodesAt         time.Time
	remote          *Verdict
	remoteAt        time.Time
	key             string
	keySince        time.Time
	contentChanged  bool
	lockedSince     time.Time
	limitInput      time.Time
	lastLimit       time.Duration
	carriedLimit    time.Duration
	verdict         Verdict
	verdictAt       time.Time
	tickAt          time.Time
	inputSeen       time.Time
	work            effort
	here            effort
	atWork          bool
	hands           int
	workAt          time.Time
	offPlanAt       time.Time
	breakDue        time.Time
	kind            string
	kindSince       time.Time
	activityKey     string
	activitySince   time.Time
	productiveSince time.Time
	restSince       *time.Time
	restKind        string
	restShown       time.Time
	seg             *models.ActivitySegment
	segKey          string
	segBinding      *engine.Binding
	shareSession    uuid.UUID
	shares          map[uuid.UUID]share
	sharesRetry     time.Time
	flushedAt       time.Time
	autoPaused      *uuid.UUID
	awayFrom        time.Time
	awayFocus       uuid.UUID
	lastUseful      string
	holdUntil       time.Time
	lastSession     *uuid.UUID
	lastCompleted   int
	lastFocus       bool
	call            string
	scene           *Sample
	startBlocked    time.Time
	stoppedAt       time.Time
	prunedAt        time.Time
}

func NewTracker(opt Options, deps Deps) *Tracker {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Log == nil {
		deps.Log = zap.NewNop()
	}
	return &Tracker{
		opt:     opt,
		deps:    deps,
		cache:   map[string]cached{},
		pending: map[string]bool{},
	}
}

func (t *Tracker) Run(ctx context.Context) {
	if _, err := t.deps.Sampler.Sample(t.deps.Now()); err == ErrUnsupported {
		return
	}
	ticker := time.NewTicker(t.opt.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.closeSegment(context.Background(), t.deps.Now())
			return
		case <-ticker.C:
			t.Tick(ctx)
		}
	}
}

func (t *Tracker) Current() (models.ActivitySegment, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current == nil {
		return models.ActivitySegment{}, false
	}
	return *t.current, true
}

func (t *Tracker) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.status
	if t.deps.Agent != nil {
		st.Agent = t.deps.Agent.Status()
	}
	return st
}

func (t *Tracker) NobodyWorks() bool {
	cfg := t.deps.Settings()
	if !cfg.Track {
		return false
	}
	now := t.deps.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.seenAt.IsZero() || now.Sub(t.seenAt) > t.opt.SleepGap {
		return true
	}
	switch t.status.Kind {
	case models.ActivityIdle:
		return true
	case models.ActivityRest, models.ActivityUnplanned:
		return cfg.AutoFocus
	}
	return false
}

func (t *Tracker) Tick(ctx context.Context) {
	cfg := t.deps.Settings()
	now := t.deps.Now()
	if !cfg.Track {
		if t.tracking {
			t.stop(ctx, now)
		}
		return
	}
	s, err := t.deps.Sampler.Sample(now)
	if err != nil {
		return
	}
	if !t.tracking {
		t.tracking = true
		t.input = InputFilter{}
		t.screen = ScreenWatch{}
		t.tickAt = time.Time{}
	}
	if !t.tickAt.IsZero() && now.Sub(t.tickAt) > t.opt.SleepGap {
		t.closeSegment(ctx, t.tickAt)
		t.forgetRun()
	}
	t.ticks++
	lastInput := withCall(t.input.Observe(s.LastInput), s, now)
	t.noteCall(s)
	switched := t.noteWindow(s, now)
	if !s.Protected && !s.Own && !s.Locked && !s.NoWindow && t.ticks%max(1, t.opt.ThumbEvery) == 0 {
		if thumb, err := t.deps.Sampler.Thumb(s.Window); err == nil && t.screen.Observe(thumb, now) {
			t.contentChanged = true
		}
	}
	v := callVerdict(t.verdictFor(ctx, s, now, lastInput), t.callScene(s))
	limit := t.idleLimit(lastInput, t.opt.Thresholds.For(v, t.screen.Changing(now, t.opt.Thresholds.ScreenFresh)), switched)
	idleFor := now.Sub(lastInput)
	kind := v.Kind
	if t.lockedFor(s.Locked, now) || idleFor >= limit {
		kind = models.ActivityIdle
	}
	st := t.deps.Control.Snapshot()
	present := now.Sub(lastInput) < t.opt.Thresholds.Present
	t.noteSessionEnd(now, st)
	t.observe(now, kind, v, lastInput)
	t.account(ctx, now, kind, v, s, lastInput, runningFocus(st))
	actCtx, done := context.WithTimeout(ctx, actTimeout)
	t.act(actCtx, now, kind, v, lastInput, present, cfg, st)
	done()
	t.publish(now, kind, v, s, idleFor, limit)
	t.prune(ctx, now)
}

func (t *Tracker) stop(ctx context.Context, now time.Time) {
	t.tracking = false
	t.closeSegment(ctx, now)
	if !t.restShown.IsZero() {
		t.deps.Control.HideRest()
		t.restShown = time.Time{}
	}
	t.forgetRun()
	t.autoPaused = nil
	t.kind, t.activityKey, t.key = "", "", ""
	t.scene = nil
	t.verdict = Verdict{}
	t.contentChanged = false
	t.lockedSince, t.limitInput = time.Time{}, time.Time{}
	t.lastLimit, t.carriedLimit = 0, 0
	t.mu.Lock()
	t.status = Status{Tracking: false}
	t.seenAt = time.Time{}
	t.current = nil
	t.mu.Unlock()
	t.deps.Control.Publish(t.Status())
}

func (t *Tracker) forgetRun() {
	t.restSince, t.restKind = nil, ""
	t.forgetWork()
}

func (t *Tracker) forgetWork() {
	t.productiveSince = time.Time{}
	t.work, t.here = effort{}, effort{}
	t.hands = 0
}

func (t *Tracker) treeNodes(ctx context.Context, now time.Time) []Node {
	if t.nodes != nil && now.Sub(t.nodesAt) < t.opt.TreeTTL {
		return t.nodes
	}
	tree, err := t.deps.Catalog.Tree(ctx)
	if err != nil || len(tree) == 0 {
		if t.nodes == nil {
			t.nodes = []Node{}
		}
		t.nodesAt = now.Add(-t.opt.TreeTTL + 30*time.Second)
		return t.nodes
	}
	t.nodes = Flatten(tree)
	t.nodesAt = now
	return t.nodes
}

var (
	titleCounter = regexp.MustCompile(`\(\d[\d\s\x{00a0}\x{202f}]*\+?\)`)
	titleSpaces  = regexp.MustCompile(`\s+`)
)

func stableTitle(title string) string {
	s := titleCounter.ReplaceAllString(title, " ")
	s = strings.TrimLeftFunc(strings.TrimSpace(s), func(r rune) bool { return r != '(' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.TrimSpace(titleSpaces.ReplaceAllString(s, " "))
}

func cacheKey(w Window) string {
	return w.App + "\x00" + stableTitle(w.Title)
}

func (t *Tracker) noteWindow(s Sample, now time.Time) bool {
	if s.Own || s.NoWindow || s.Locked {
		return false
	}
	key := cacheKey(s.Window)
	if key == t.key {
		return false
	}
	t.key = key
	t.keySince = now
	t.screen.Reset()
	t.contentChanged = false
	return true
}

func (t *Tracker) noteCall(s Sample) {
	if s.Call == t.call {
		return
	}
	if s.Call != "" {
		t.deps.Log.Info("созвон", zap.String("приложение", s.Call))
	} else {
		t.deps.Log.Info("созвон закончился", zap.String("приложение", t.call), zap.Time("последний_звук", s.CallSeen))
	}
	t.call = s.Call
}

func (t *Tracker) callScene(s Sample) Sample {
	if !s.Own && !s.NoWindow && !s.Locked && !IsUtility(s.Window.App) {
		t.scene = &s
		return s
	}
	if t.scene == nil {
		return s
	}
	scene := *t.scene
	scene.Call, scene.CallSeen = s.Call, s.CallSeen
	return scene
}

func (t *Tracker) lockedFor(locked bool, now time.Time) bool {
	if !locked {
		t.lockedSince = time.Time{}
		return false
	}
	if t.lockedSince.IsZero() {
		t.lockedSince = now
	}
	return now.Sub(t.lockedSince) >= t.opt.LockGrace
}

func (t *Tracker) idleLimit(lastInput time.Time, live time.Duration, switched bool) time.Duration {
	switch {
	case !lastInput.Equal(t.limitInput):
		t.limitInput = lastInput
		t.carriedLimit = 0
	case switched:
		t.carriedLimit = max(t.carriedLimit, t.lastLimit)
	}
	t.lastLimit = live
	return max(live, t.carriedLimit)
}

func (t *Tracker) verdictFor(ctx context.Context, s Sample, now, lastInput time.Time) Verdict {
	if s.Remote {
		return t.remoteVerdict(ctx, now)
	}
	if detail, aside := asideWindow(s); aside {
		return t.aside(now, s, systemVerdict(detail))
	}
	nodes := t.treeNodes(ctx, now)
	key := t.key
	rules := Rules{}.Classify(Input{Window: s.Window, Nodes: nodes})
	c, ok := t.cachedEntry(key, now)
	if !ok || t.needsRecheck(c, now, lastInput) {
		t.askAgent(ctx, s, key, nodes, rules, now)
		c, ok = t.cachedEntry(key, now)
	}
	if ok {
		v := c.v
		v.resolve(nodes)
		if v.Detail == "" {
			v.Detail = rules.Detail
		}
		if v.Category == CategorySystem {
			return t.aside(now, s, v)
		}
		return t.judged(now, v)
	}
	if t.awaitsAgent(rules, now) {
		if t.verdict.Productive() {
			t.verdictAt = now
			t.atWork = false
			return t.verdict
		}
		rules.Kind = models.ActivityUnknown
	}
	rules.resolve(nodes)
	return t.judged(now, rules)
}

func asideWindow(s Sample) (string, bool) {
	switch {
	case s.Own:
		return "Помидоры и задачи", true
	case s.Locked:
		return "Экран заблокирован", true
	case s.NoWindow:
		return "Нет активного окна", true
	case IsUtility(s.Window.App):
		return ruleDetail(s.Window, Verdict{Kind: models.ActivityUnknown, Category: CategorySystem}), true
	}
	return "", false
}

func (t *Tracker) judged(now time.Time, v Verdict) Verdict {
	t.verdict, t.verdictAt = v, now
	t.atWork = v.Productive()
	return v
}

func (t *Tracker) aside(now time.Time, s Sample, v Verdict) Verdict {
	t.atWork = false
	if t.verdict.Kind != "" && (s.Call != "" || now.Sub(t.verdictAt) < t.opt.AsideFor) {
		return t.verdict
	}
	return v
}

func (t *Tracker) cachedEntry(key string, now time.Time) (cached, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, ok := t.cache[key]
	if !ok || !now.Before(c.until) {
		return cached{}, false
	}
	return c, true
}

func (t *Tracker) needsRecheck(c cached, now, lastInput time.Time) bool {
	age := now.Sub(c.at)
	if c.failed || age < t.opt.Recheck {
		return false
	}
	engaged := now.Sub(lastInput) < t.opt.Thresholds.Present || t.screen.Changing(now, t.opt.Thresholds.ScreenFresh)
	return engaged && (t.contentChanged || age >= t.opt.CacheTTL)
}

func (t *Tracker) awaitsAgent(rules Verdict, now time.Time) bool {
	undecided := rules.guess || rules.Kind == models.ActivityUnknown
	if !undecided || t.deps.Agent == nil || !t.deps.Agent.Status().Enabled {
		return false
	}
	return now.Sub(t.keySince) < t.opt.Settle+t.opt.CarryFor
}

func (t *Tracker) askAgent(ctx context.Context, s Sample, key string, nodes []Node, rules Verdict, now time.Time) {
	agent := t.deps.Agent
	if agent == nil || now.Sub(t.keySince) < t.opt.Settle {
		return
	}
	t.mu.Lock()
	pending := t.pending[key]
	t.mu.Unlock()
	if pending || !agent.Ready() {
		return
	}
	in := Input{Window: s.Window, Nodes: nodes, Previous: t.lastUseful}
	if agent.WantsScreenshot() && !s.Protected {
		if shot, err := t.deps.Sampler.Shot(s.Window, shotWidth); err == nil {
			in.Shot = shot
		}
	}
	t.contentChanged = false
	t.classifyAgent(ctx, key, in, rules)
}

func (t *Tracker) classifyAgent(ctx context.Context, key string, in Input, fallback Verdict) {
	t.mu.Lock()
	t.pending[key] = true
	t.mu.Unlock()
	run := func() {
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		v, err := t.deps.Agent.Classify(cctx, in)
		now := t.deps.Now()
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.pending, key)
		if len(t.cache) > 500 {
			for k, c := range t.cache {
				if now.After(c.until) {
					delete(t.cache, k)
				}
			}
		}
		if errors.Is(err, ErrAgentUnavailable) {
			t.deps.Log.Info("агент активности занят, окно будет оценено позже", zap.Error(err))
			return
		}
		if err != nil {
			t.deps.Log.Warn("агент активности недоступен, работают правила", zap.Error(err))
			if c, ok := t.cache[key]; ok && !c.failed && now.Before(c.until) {
				return
			}
			t.cache[key] = cached{v: fallback, at: now, until: now.Add(t.opt.FailTTL), failed: true}
			return
		}
		t.cache[key] = cached{v: v, at: now, until: now.Add(staleKeep)}
	}
	if t.opt.Async {
		go run()
		return
	}
	run()
}

func (t *Tracker) remoteVerdict(ctx context.Context, now time.Time) Verdict {
	if t.remote == nil || now.Sub(t.remoteAt) >= t.opt.TreeTTL {
		b, name := t.deps.Catalog.RemoteBinding(ctx)
		v := Verdict{
			Kind:     models.ActivityRemote,
			Category: CategoryWork,
			Activity: name,
			Summary:  summaryFor(CategoryWork),
			Topic:    name,
			Detail:   remoteDetail,
			Detector: DetectorRemote,
			binding:  &b,
		}
		t.remote = &v
		t.remoteAt = now
	}
	return t.judged(now, *t.remote)
}

func (t *Tracker) count(step time.Duration, input bool) {
	if !t.atWork {
		t.hands = 0
		return
	}
	t.work.add(step, input)
	t.here.add(step, input)
	if input {
		t.hands++
	}
}

func (t *Tracker) handsOn() bool {
	return t.atWork && t.hands >= t.opt.ResumeInputs
}

func (t *Tracker) observe(now time.Time, kind string, v Verdict, lastInput time.Time) {
	step := time.Duration(0)
	if !t.tickAt.IsZero() {
		step = min(now.Sub(t.tickAt), 2*t.opt.Tick)
	}
	t.tickAt = now
	input := lastInput.After(t.inputSeen)
	if input {
		t.inputSeen = lastInput
	}
	if kind != t.kind {
		t.kind = kind
		t.kindSince = now
	}
	key := kind + "\x00" + v.Activity
	if key != t.activityKey {
		t.activityKey = key
		t.activitySince = now
	}
	switch kind {
	case models.ActivityUseful, models.ActivityRemote:
		if t.productiveSince.IsZero() {
			t.productiveSince = now
			step = 0
		}
		t.workAt = now
		t.count(step, input)
		if v.Activity != "" {
			t.lastUseful = v.Activity
		}
	case models.ActivityRest, models.ActivityIdle:
		t.forgetWork()
		if kind == models.ActivityRest {
			t.lastUseful = ""
		}
	default:
		if now.Sub(t.workAt) > t.opt.WorkGap {
			t.forgetWork()
		}
	}
	switch kind {
	case models.ActivityRest, models.ActivityUnplanned:
		t.offPlanAt = now
		if t.restSince == nil || t.restKind != kind {
			at := now
			t.restSince, t.restKind = &at, kind
		}
	case models.ActivityUseful, models.ActivityRemote, models.ActivityIdle:
		t.restSince, t.restKind = nil, ""
	default:
		if now.Sub(t.offPlanAt) > t.opt.WorkGap {
			t.restSince, t.restKind = nil, ""
		}
	}
}

func runningFocus(st engine.State) *uuid.UUID {
	if st.SessionID == nil || st.Phase != engine.PhaseFocus || st.Paused {
		return nil
	}
	id := *st.SessionID
	return &id
}

func segmentKey(kind string, v Verdict, app, session string) string {
	if kind == models.ActivityIdle {
		return kind
	}
	return strings.Join([]string{kind, v.Activity, v.Category, v.Topic, v.Detail, app, session}, keySeparator)
}

func (t *Tracker) claim(ctx context.Context, now time.Time, id uuid.UUID, since time.Time) {
	if t.deps.Store == nil {
		return
	}
	from := since.Add(-2 * t.opt.Tick)
	segs, err := t.deps.Store.ListSegments(ctx, from, now)
	if err != nil {
		t.deps.Log.Warn("работа перед помидором", zap.Error(err))
		return
	}
	for _, s := range segs {
		productive := s.Kind == models.ActivityUseful || s.Kind == models.ActivityRemote
		if !productive || s.SessionID != nil || s.StartedAt.Before(from) || !IsLaptopSegment(s) {
			continue
		}
		if t.seg != nil && t.seg.ID == s.ID {
			t.seg.SessionID = &id
			t.segKey = strings.TrimSuffix(t.segKey, keySeparator) + keySeparator + id.String()
			t.save(ctx, now)
			continue
		}
		s.SessionID = &id
		if err := t.deps.Store.SaveSegment(ctx, &s); err != nil {
			t.deps.Log.Warn("работа перед помидором", zap.Error(err))
		}
	}
	t.shares = nil
}

func (t *Tracker) account(ctx context.Context, now time.Time, kind string, v Verdict, s Sample, lastInput time.Time, running *uuid.UUID) {
	app, title := s.Window.App, s.Window.Title
	if _, aside := asideWindow(s); aside && v.Category != CategorySystem && t.seg != nil {
		app, title = t.seg.App, t.seg.Title
	}
	if kind == models.ActivityIdle {
		running = nil
	}
	session := ""
	if running != nil {
		session = running.String()
	}
	key := segmentKey(kind, v, app, session)
	if t.seg != nil && key == t.segKey {
		t.seg.EndedAt = now.UTC()
		if now.Sub(t.flushedAt) >= t.opt.FlushEvery {
			t.save(ctx, now)
		}
		return
	}
	start := now
	prev := t.seg
	if kind == models.ActivityIdle && prev != nil && lastInput.Before(now) {
		start = lastInput
		if start.Before(prev.StartedAt) {
			start = prev.StartedAt
		}
	}
	if prev != nil {
		prev.EndedAt = start.UTC()
		if prev.EndedAt.Before(prev.StartedAt) {
			prev.EndedAt = prev.StartedAt
		}
		t.save(ctx, now)
		t.noteClosed(prev, t.segBinding)
	}
	seg := &models.ActivitySegment{
		ID:        uuid.New(),
		StartedAt: start.UTC(),
		EndedAt:   now.UTC(),
		Kind:      kind,
		Category:  v.Category,
		Activity:  v.Activity,
		Topic:     truncate(v.Topic, 200),
		Detail:    truncate(v.Detail, detailLimit),
		App:       app,
		Title:     truncate(title, 200),
		Summary:   v.Summary,
		Detector:  v.Detector,
		SessionID: running,
		Source:    "laptop",
	}
	if kind == models.ActivityIdle {
		seg.Detector = "input"
		seg.Summary = "неактивный экран"
		if prev != nil {
			seg.Activity, seg.Category, seg.App, seg.Title, seg.Topic = prev.Activity, prev.Category, prev.App, prev.Title, prev.Topic
		}
	} else if b := v.Binding(); b != nil && b.Task != nil {
		id := b.Task.ExternalID
		seg.TaskExternalID = &id
	}
	t.segBinding = nil
	if kind != models.ActivityIdle {
		t.segBinding = v.Binding()
	}
	t.seg = seg
	t.segKey = key
	t.save(ctx, now)
	t.deps.Log.Info("активность",
		zap.String("тип", seg.Kind), zap.String("подтип", seg.Category), zap.String("тема", seg.Topic),
		zap.String("активность", seg.Activity), zap.String("уточнение", seg.Detail), zap.String("приложение", seg.App),
		zap.String("определил", seg.Detector), zap.Time("с", start))
}

func (t *Tracker) save(ctx context.Context, now time.Time) {
	if t.seg == nil || t.deps.Store == nil {
		return
	}
	if err := t.deps.Store.SaveSegment(ctx, t.seg); err != nil {
		t.deps.Log.Warn("сохранение отрезка активности", zap.Error(err))
	}
	t.flushedAt = now
}

func (t *Tracker) closeSegment(ctx context.Context, now time.Time) {
	if t.seg == nil {
		return
	}
	t.seg.EndedAt = now.UTC()
	t.save(ctx, now)
	t.noteClosed(t.seg, t.segBinding)
	t.seg = nil
	t.segKey = ""
	t.segBinding = nil
}

func (t *Tracker) act(ctx context.Context, now time.Time, kind string, v Verdict, lastInput time.Time, present bool, cfg models.ActivityConfig, st engine.State) {
	restLong := t.restSince != nil && now.Sub(*t.restSince) >= t.opt.RestGrace
	offPlan := kind == models.ActivityRest || kind == models.ActivityUnplanned
	switch {
	case !t.restShown.IsZero() && (t.restSince == nil || !cfg.ShowsPlaque()):
		t.deps.Control.HideRest()
		t.restShown = time.Time{}
	case cfg.ShowsPlaque() && offPlan && t.restSince != nil && (restLong || !t.restShown.IsZero()) && !t.restShown.Equal(*t.restSince):
		t.deps.Control.ShowRest(*t.restSince)
		t.restShown = *t.restSince
	}

	starts := cfg.AutoFocus && t.active(now)
	if !starts {
		t.work = effort{}
	}
	if now.Before(t.holdUntil) {
		return
	}
	productive := kind == models.ActivityUseful || kind == models.ActivityRemote
	returned := productive && present && t.here.reaches(t.opt.ResumeAfter, t.opt.ResumeInputs)
	b := t.startBinding(v)
	if st.SessionID == nil && st.AwaitsReturn && returned && b != nil && t.active(now) {
		t.start(ctx, now, *b, t.here.spent)
		return
	}
	if !cfg.ManagesPomodoros() {
		return
	}
	focus := st.SessionID != nil && st.Phase == engine.PhaseFocus
	onBreak := st.SessionID != nil && (st.Phase == engine.PhaseShortBreak || st.Phase == engine.PhaseLongBreak)
	switch {
	case focus && !st.Paused:
		id := *st.SessionID
		t.autoPaused = nil
		switch {
		case kind == models.ActivityIdle:
			t.away(ctx, now, cfg, &id, lastInput)
		case offPlan && restLong:
			t.pause(ctx, now, id, *t.restSince)
		case productive && cfg.AutoFocus:
			t.retitle(ctx, now, id, st)
		}
	case focus && st.Paused:
		id := *st.SessionID
		ours := t.autoPaused != nil && *t.autoPaused == id || st.PausedAway
		switch {
		case !ours:
		case kind == models.ActivityIdle && cfg.AutoBreak:
			t.away(ctx, now, cfg, &id, lastInput)
		case returned:
			if err := t.deps.Control.Resume(ctx, id); err != nil {
				t.deps.Log.Warn("автопродолжение помидора", zap.Error(err))
				t.holdUntil = now.Add(t.opt.HoldAfter)
				return
			}
			t.autoPaused = nil
		}
	case onBreak && !st.Paused:
		if returned && b != nil && (starts || cfg.AutoFocus && st.ResumesFocus) {
			if t.workedThrough(st) {
				if err := t.deps.Control.UndoBreak(ctx); err != nil && !errors.Is(err, engine.ErrNoBreakToUndo) {
					t.deps.Log.Warn("отмена перерыва, через который шла работа", zap.Error(err))
				}
			}
			t.start(ctx, now, *b, t.here.spent)
		}
	case st.SessionID == nil:
		breaks := cfg.AutoBreak && now.Before(t.breakDue)
		switch {
		case starts && productive && present && t.handsOn() && b != nil && t.work.reaches(t.opt.StartAfter, t.opt.StartInputs) && t.startAllowed(now):
			t.start(ctx, now, *b, min(t.work.spent, t.opt.StartAfter))
		case kind == models.ActivityIdle && breaks:
			t.away(ctx, now, cfg, nil, lastInput)
		case kind == models.ActivityRest && restLong && present && breaks:
			if err := t.deps.Control.StartBreak(ctx); err != nil {
				t.deps.Log.Warn("автостарт перерыва", zap.Error(err))
				t.holdUntil = now.Add(t.opt.HoldAfter)
			}
		}
	}
}

func (t *Tracker) active(now time.Time) bool {
	return t.deps.Active == nil || t.deps.Active(now)
}

func (t *Tracker) workedThrough(st engine.State) bool {
	return st.StartedAt != nil && !t.productiveSince.IsZero() && !t.productiveSince.After(st.StartedAt.Add(t.opt.Tick))
}

func (t *Tracker) away(ctx context.Context, now time.Time, cfg models.ActivityConfig, focusID *uuid.UUID, lastInput time.Time) {
	if !cfg.AutoBreak {
		if focusID != nil {
			t.pause(ctx, now, *focusID, lastInput)
		}
		return
	}
	focus := uuid.Nil
	if focusID != nil {
		focus = *focusID
	}
	if t.awayFrom.Equal(lastInput) && t.awayFocus == focus {
		return
	}
	t.awayFrom, t.awayFocus = lastInput, focus
	err := t.deps.Control.TakeBreak(ctx, lastInput)
	switch {
	case errors.Is(err, engine.ErrNothingToBreak):
		return
	case err != nil:
		t.deps.Log.Warn("перерыв по отсутствию активности", zap.Error(err))
		t.awayFrom = time.Time{}
		t.holdUntil = now.Add(t.opt.HoldAfter)
		return
	}
	t.autoPaused = nil
	if focusID != nil && t.seg != nil && t.deps.Control.Snapshot().SessionID != nil {
		sid := *focusID
		t.seg.SessionID = &sid
		t.seg.PausedSession = true
		t.save(ctx, now)
	}
}

func sameSession(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (t *Tracker) noteSessionEnd(now time.Time, st engine.State) {
	if !sameSession(t.lastSession, st.SessionID) {
		t.here = effort{}
		t.breakDue = time.Time{}
	}
	if t.lastSession != nil && st.SessionID == nil {
		switch {
		case st.CompletedToday > t.lastCompleted && st.NextPhase != engine.PhaseFocus:
			t.startBlocked = now.Add(time.Duration(st.NextPlannedSeconds) * time.Second)
			t.breakDue = t.startBlocked
			t.stoppedAt = time.Time{}
		case st.CompletedToday <= t.lastCompleted && t.lastFocus:
			t.startBlocked = now.Add(t.opt.StopPause)
			t.stoppedAt = now
		default:
			t.startBlocked = time.Time{}
			t.stoppedAt = time.Time{}
		}
	}
	t.lastSession = st.SessionID
	t.lastCompleted = st.CompletedToday
	t.lastFocus = st.SessionID != nil && st.Phase == engine.PhaseFocus
}

func (t *Tracker) startBinding(v Verdict) *engine.Binding {
	if b := v.Binding(); b != nil {
		return b
	}
	name := strings.TrimSpace(v.Activity)
	if len(t.nodes) > 0 || v.Kind != models.ActivityUseful || name == "" {
		return nil
	}
	return &engine.Binding{Label: &name}
}

func (t *Tracker) startAllowed(now time.Time) bool {
	if !now.Before(t.startBlocked) {
		return true
	}
	return !t.stoppedAt.IsZero() && t.activitySince.After(t.stoppedAt) && now.Sub(t.activitySince) >= t.opt.StartAfter
}

func (t *Tracker) pause(ctx context.Context, now time.Time, id uuid.UUID, at time.Time) {
	if err := t.deps.Control.PauseAt(ctx, id, at); err != nil {
		t.deps.Log.Warn("автопауза помидора", zap.Error(err))
		t.holdUntil = now.Add(t.opt.HoldAfter)
		return
	}
	t.autoPaused = &id
	if t.seg != nil {
		sid := id
		t.seg.SessionID = &sid
		t.seg.PausedSession = true
		t.save(ctx, now)
	}
}

func (t *Tracker) start(ctx context.Context, now time.Time, b engine.Binding, worked time.Duration) {
	since := now.Add(-worked)
	id, err := t.deps.Control.StartActivity(ctx, b, since)
	if err != nil {
		t.deps.Log.Warn("автостарт помидора по активности", zap.Error(err))
		t.holdUntil = now.Add(t.opt.HoldAfter)
		return
	}
	if id != nil {
		t.lastSession = id
		t.lastFocus = true
		t.claim(ctx, now, *id, since)
	}
	t.autoPaused = nil
}

func (t *Tracker) publish(now time.Time, kind string, v Verdict, s Sample, idleFor, limit time.Duration) {
	st := Status{
		Tracking:    true,
		Kind:        kind,
		Activity:    v.Activity,
		Category:    v.Category,
		App:         s.Window.App,
		Title:       truncate(s.Window.Title, 160),
		Summary:     v.Summary,
		Topic:       v.Topic,
		Detail:      v.Detail,
		Call:        s.Call,
		Detector:    v.Detector,
		IdleSeconds: int(idleFor / time.Second),
		IdleLimit:   int(limit / time.Second),
		RestSince:   t.restSince,
	}
	if s.Remote {
		st.Title = ""
	}
	if t.seg != nil {
		since := t.seg.StartedAt
		st.Since = &since
	}
	if t.deps.Agent != nil {
		st.Agent = t.deps.Agent.Status()
	}
	t.mu.Lock()
	t.status = st
	t.seenAt = now
	if t.seg != nil {
		cur := *t.seg
		t.current = &cur
	} else {
		t.current = nil
	}
	t.mu.Unlock()
	t.deps.Control.Publish(st)
}

func (t *Tracker) prune(ctx context.Context, now time.Time) {
	if t.deps.Store == nil || now.Sub(t.prunedAt) < 24*time.Hour {
		return
	}
	t.prunedAt = now
	if err := t.deps.Store.PruneSegments(ctx, now.Add(-t.opt.Retention)); err != nil {
		t.deps.Log.Warn("очистка старых отрезков активности", zap.Error(err))
	}
}
