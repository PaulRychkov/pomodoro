package activity

import (
	"context"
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
	StartActivity(ctx context.Context, b engine.Binding) (*uuid.UUID, error)
	PauseAt(ctx context.Context, id uuid.UUID, at time.Time) error
	Resume(ctx context.Context, id uuid.UUID) error
	StartBreak(ctx context.Context) error
	ShowRest(since time.Time)
	HideRest()
	Publish(st Status)
}

type Catalog interface {
	Tree(ctx context.Context) ([]Tree, error)
	CreateActivity(ctx context.Context, name, parentID string) error
	RemoteBinding(ctx context.Context) (engine.Binding, string)
}

type Classifier interface {
	Classify(ctx context.Context, in Input) (Verdict, error)
	Ready() bool
	WantsScreenshot() bool
	Status() AgentStatus
}

type Options struct {
	Tick        time.Duration
	ThumbEvery  int
	Thresholds  Thresholds
	Settle      time.Duration
	CacheTTL    time.Duration
	FailTTL     time.Duration
	RestGrace   time.Duration
	StartAfter  time.Duration
	SwitchAfter time.Duration
	ResumeAfter time.Duration
	CreateAfter time.Duration
	TreeTTL     time.Duration
	FlushEvery  time.Duration
	Retention   time.Duration
	HoldAfter   time.Duration
	StopPause   time.Duration
	Async       bool
}

func DefaultOptions() Options {
	return Options{
		Tick:        2 * time.Second,
		ThumbEvery:  3,
		Thresholds:  DefaultThresholds(),
		Settle:      5 * time.Second,
		CacheTTL:    10 * time.Minute,
		FailTTL:     2 * time.Minute,
		RestGrace:   10 * time.Second,
		StartAfter:  10 * time.Second,
		SwitchAfter: 10 * time.Second,
		ResumeAfter: 6 * time.Second,
		CreateAfter: 30 * time.Second,
		TreeTTL:     5 * time.Minute,
		FlushEvery:  time.Minute,
		Retention:   180 * 24 * time.Hour,
		HoldAfter:   30 * time.Second,
		StopPause:   15 * time.Minute,
		Async:       true,
	}
}

type Deps struct {
	Sampler  Sampler
	Agent    Classifier
	Control  Controller
	Catalog  Catalog
	Store    SegmentStore
	Settings func() models.ActivityConfig
	Now      func() time.Time
	Log      *zap.Logger
}

type cached struct {
	v     Verdict
	until time.Time
}

type appVerdict struct {
	kind     string
	category string
	v        Verdict
	until    time.Time
}

type Tracker struct {
	opt  Options
	deps Deps

	mu       sync.Mutex
	cache    map[string]cached
	byApp    map[string]appVerdict
	pending  map[string]bool
	status   Status
	current  *models.ActivitySegment
	tracking bool

	ticks           int
	input           InputFilter
	screen          ScreenWatch
	nodes           []Node
	nodesAt         time.Time
	remote          *Verdict
	remoteAt        time.Time
	key             string
	keySince        time.Time
	verdict         Verdict
	kind            string
	kindSince       time.Time
	activityKey     string
	activitySince   time.Time
	productiveSince time.Time
	restSince       *time.Time
	restShown       bool
	seg             *models.ActivitySegment
	segKey          string
	flushedAt       time.Time
	autoPaused      *uuid.UUID
	lastUseful      string
	holdUntil       time.Time
	lastSession     *uuid.UUID
	lastCompleted   int
	lastFocus       bool
	startBlocked    time.Time
	stoppedAt       time.Time
	created         map[string]time.Time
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
		byApp:   map[string]appVerdict{},
		pending: map[string]bool{},
		created: map[string]time.Time{},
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
	}
	t.ticks++
	lastInput := t.input.Observe(s.LastInput)
	if !s.Protected && !s.Own && !s.Locked && t.ticks%max(1, t.opt.ThumbEvery) == 0 {
		if thumb, err := t.deps.Sampler.Thumb(s.Window); err == nil {
			t.screen.Observe(thumb, now)
		}
	}
	v := t.verdictFor(ctx, s, now)
	limit := t.opt.Thresholds.For(v, t.screen.Changing(now, t.opt.Thresholds.ScreenFresh))
	idleFor := now.Sub(lastInput)
	kind := v.Kind
	if s.Locked || idleFor >= limit {
		kind = models.ActivityIdle
	}
	st := t.deps.Control.Snapshot()
	t.observe(now, kind, v)
	t.account(ctx, now, kind, v, s, lastInput, runningFocus(st))
	t.act(ctx, now, kind, v, lastInput, cfg, st)
	t.maybeCreate(ctx, now, kind, v)
	t.publish(now, kind, v, s, idleFor, limit)
	t.prune(ctx, now)
}

func (t *Tracker) stop(ctx context.Context, now time.Time) {
	t.tracking = false
	t.closeSegment(ctx, now)
	if t.restShown {
		t.deps.Control.HideRest()
		t.restShown = false
	}
	t.restSince = nil
	t.autoPaused = nil
	t.kind, t.activityKey, t.key = "", "", ""
	t.productiveSince = time.Time{}
	t.mu.Lock()
	t.status = Status{Tracking: false}
	t.current = nil
	t.mu.Unlock()
	t.deps.Control.Publish(t.Status())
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

func appReusable(app string) bool {
	return !browserApps[app] && !mediaApps[app] && !messagingApps[app]
}

var counterPrefix = regexp.MustCompile(`^\(\d+\+?\)\s*`)

func stableTitle(title string) string {
	s := counterPrefix.ReplaceAllString(strings.TrimSpace(title), "")
	s = strings.TrimLeftFunc(s, func(r rune) bool { return r != '(' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return counterPrefix.ReplaceAllString(s, "")
}

func cacheKey(w Window) string {
	return w.App + "\x00" + stableTitle(w.Title)
}

func (t *Tracker) verdictFor(ctx context.Context, s Sample, now time.Time) Verdict {
	if s.Remote {
		return t.remoteVerdict(ctx, now)
	}
	if (s.Own || IsUtility(s.Window.App)) && t.verdict.Kind != "" {
		return t.verdict
	}
	if s.Locked {
		return Verdict{Kind: models.ActivityUnknown, Category: CategoryOther, Detector: DetectorRules}
	}
	nodes := t.treeNodes(ctx, now)
	key := cacheKey(s.Window)
	if key != t.key {
		t.key = key
		t.keySince = now
	}
	rules := Rules{}.Classify(Input{Window: s.Window, Nodes: nodes})
	if v, ok := t.cachedVerdict(key, s.Window.App, rules, now); ok {
		v.resolve(nodes)
		t.verdict = v
		return v
	}
	agent := t.deps.Agent
	t.mu.Lock()
	pending := t.pending[key]
	t.mu.Unlock()
	if agent != nil && !pending && now.Sub(t.keySince) >= t.opt.Settle && agent.Ready() {
		in := Input{Window: s.Window, Nodes: nodes, Previous: t.lastUseful}
		if agent.WantsScreenshot() && !s.Protected {
			if shot, err := t.deps.Sampler.Shot(s.Window, shotWidth); err == nil {
				in.Shot = shot
			}
		}
		t.classifyAgent(ctx, key, in, rules)
		if v, ok := t.cachedVerdict(key, s.Window.App, rules, now); ok {
			v.resolve(nodes)
			t.verdict = v
			return v
		}
	}
	rules.resolve(nodes)
	t.verdict = rules
	return rules
}

func (t *Tracker) cachedVerdict(key, app string, rules Verdict, now time.Time) (Verdict, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c, ok := t.cache[key]; ok && now.Before(c.until) {
		return c.v, true
	}
	if a, ok := t.byApp[app]; ok && now.Before(a.until) && a.kind == rules.Kind && a.category == rules.Category {
		return a.v, true
	}
	return Verdict{}, false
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
		if err != nil {
			if err != ErrAgentUnavailable {
				t.deps.Log.Warn("агент активности недоступен, работают правила", zap.Error(err))
			}
			t.cache[key] = cached{v: fallback, until: now.Add(t.opt.FailTTL)}
			return
		}
		t.cache[key] = cached{v: v, until: now.Add(t.opt.CacheTTL)}
		if appReusable(in.Window.App) {
			t.byApp[in.Window.App] = appVerdict{kind: fallback.Kind, category: fallback.Category, v: v, until: now.Add(t.opt.CacheTTL)}
		}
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
			Detector: DetectorRemote,
			binding:  &b,
		}
		t.remote = &v
		t.remoteAt = now
	}
	t.verdict = *t.remote
	return *t.remote
}

func (t *Tracker) observe(now time.Time, kind string, v Verdict) {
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
		}
		if v.Activity != "" {
			t.lastUseful = v.Activity
		}
	case models.ActivityRest, models.ActivityIdle:
		t.productiveSince = time.Time{}
		if kind == models.ActivityRest {
			t.lastUseful = ""
		}
	}
	switch kind {
	case models.ActivityRest:
		if t.restSince == nil {
			at := now
			t.restSince = &at
		}
	case models.ActivityUseful, models.ActivityRemote, models.ActivityIdle:
		t.restSince = nil
	}
}

func runningFocus(st engine.State) *uuid.UUID {
	if st.SessionID == nil || st.Phase != engine.PhaseFocus || st.Paused {
		return nil
	}
	id := *st.SessionID
	return &id
}

func (t *Tracker) account(ctx context.Context, now time.Time, kind string, v Verdict, s Sample, lastInput time.Time, running *uuid.UUID) {
	app, title := s.Window.App, s.Window.Title
	if s.Own && t.seg != nil {
		app, title = t.seg.App, t.seg.Title
	}
	if kind == models.ActivityIdle {
		running = nil
	}
	session := ""
	if running != nil {
		session = running.String()
	}
	key := kind
	if kind != models.ActivityIdle {
		key = strings.Join([]string{kind, v.Activity, v.Category, app, session}, "\x00")
	}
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
	}
	seg := &models.ActivitySegment{
		ID:        uuid.New(),
		StartedAt: start.UTC(),
		EndedAt:   now.UTC(),
		Kind:      kind,
		Category:  v.Category,
		Activity:  v.Activity,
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
			seg.Activity, seg.Category, seg.App, seg.Title = prev.Activity, prev.Category, prev.App, prev.Title
		}
	} else if b := v.Binding(); b != nil && b.Task != nil {
		id := b.Task.ExternalID
		seg.TaskExternalID = &id
	}
	t.seg = seg
	t.segKey = key
	t.save(ctx, now)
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
	t.seg = nil
	t.segKey = ""
}

func sameBinding(st engine.State, b engine.Binding) bool {
	if b.Task != nil {
		return st.Task != nil && st.Task.ExternalID == b.Task.ExternalID
	}
	if b.Label != nil {
		return st.Task == nil && st.Label != nil && normalize(*st.Label) == normalize(*b.Label)
	}
	return false
}

func (t *Tracker) act(ctx context.Context, now time.Time, kind string, v Verdict, lastInput time.Time, cfg models.ActivityConfig, st engine.State) {
	restLong := t.restSince != nil && now.Sub(*t.restSince) >= t.opt.RestGrace
	switch {
	case kind == models.ActivityRest && restLong && !t.restShown:
		t.deps.Control.ShowRest(*t.restSince)
		t.restShown = true
	case t.restShown && t.restSince == nil:
		t.deps.Control.HideRest()
		t.restShown = false
	}

	if now.Before(t.holdUntil) {
		return
	}
	t.noteSessionEnd(now, st)
	productive := kind == models.ActivityUseful || kind == models.ActivityRemote
	productiveFor := time.Duration(0)
	if productive && !t.productiveSince.IsZero() {
		productiveFor = now.Sub(t.productiveSince)
	}
	b := v.Binding()
	focus := st.SessionID != nil && st.Phase == engine.PhaseFocus
	elsewhere := focus && productive && cfg.AutoFocus && b != nil && !sameBinding(st, *b)
	switchDue := elsewhere && now.Sub(t.activitySince) >= t.opt.SwitchAfter
	switch {
	case focus && !st.Paused:
		id := *st.SessionID
		t.autoPaused = nil
		switch {
		case kind == models.ActivityIdle:
			t.pause(ctx, now, id, lastInput)
		case kind == models.ActivityRest && restLong:
			t.pause(ctx, now, id, *t.restSince)
		case switchDue:
			t.start(ctx, now, *b)
		}
	case focus && st.Paused:
		id := *st.SessionID
		if switchDue {
			t.start(ctx, now, *b)
			return
		}
		ours := t.autoPaused != nil && *t.autoPaused == id
		if !ours || elsewhere || !productive || productiveFor < t.opt.ResumeAfter {
			return
		}
		if err := t.deps.Control.Resume(ctx, id); err != nil {
			t.deps.Log.Warn("автопродолжение помидора", zap.Error(err))
			t.holdUntil = now.Add(t.opt.HoldAfter)
			return
		}
		t.autoPaused = nil
	case st.SessionID == nil:
		switch {
		case productive && cfg.AutoFocus && b != nil && productiveFor >= t.opt.StartAfter && t.startAllowed(now):
			t.start(ctx, now, *b)
		case kind == models.ActivityRest && restLong && cfg.AutoBreak &&
			(st.NextPhase == engine.PhaseShortBreak || st.NextPhase == engine.PhaseLongBreak):
			if err := t.deps.Control.StartBreak(ctx); err != nil {
				t.deps.Log.Warn("автостарт перерыва", zap.Error(err))
				t.holdUntil = now.Add(t.opt.HoldAfter)
			}
		}
	}
}

func (t *Tracker) noteSessionEnd(now time.Time, st engine.State) {
	if t.lastSession != nil && st.SessionID == nil {
		switch {
		case st.CompletedToday > t.lastCompleted && st.NextPhase != engine.PhaseFocus:
			t.startBlocked = now.Add(time.Duration(st.NextPlannedSeconds) * time.Second)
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

func (t *Tracker) startAllowed(now time.Time) bool {
	if !now.Before(t.startBlocked) {
		return true
	}
	return !t.stoppedAt.IsZero() && t.activitySince.After(t.stoppedAt)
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

func (t *Tracker) start(ctx context.Context, now time.Time, b engine.Binding) {
	id, err := t.deps.Control.StartActivity(ctx, b)
	if err != nil {
		t.deps.Log.Warn("автостарт помидора по активности", zap.Error(err))
		t.holdUntil = now.Add(t.opt.HoldAfter)
		return
	}
	if id != nil {
		t.lastSession = id
		t.lastFocus = true
	}
	t.autoPaused = nil
}

func (t *Tracker) maybeCreate(ctx context.Context, now time.Time, kind string, v Verdict) {
	if kind != models.ActivityUseful || v.NewActivity == "" || v.Binding() != nil {
		return
	}
	if now.Sub(t.activitySince) < t.opt.CreateAfter {
		return
	}
	norm := normalize(v.NewActivity)
	if at, ok := t.created[norm]; ok && now.Sub(at) < 30*time.Minute {
		return
	}
	t.created[norm] = now
	parent := ""
	if n, ok := findNode(t.nodes, v.NewParentID); ok && n.Kind == "topic" {
		parent = n.ID
	}
	if err := t.deps.Catalog.CreateActivity(ctx, v.NewActivity, parent); err != nil {
		t.deps.Log.Warn("новая активность в дереве", zap.String("name", v.NewActivity), zap.Error(err))
		return
	}
	t.deps.Log.Info("в дерево добавлена новая активность", zap.String("name", v.NewActivity), zap.String("parent", parent))
	t.nodes = nil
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
