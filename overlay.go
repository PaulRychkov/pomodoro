package main

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/widget"
)

const (
	widgetTick      = 250 * time.Millisecond
	sessionEvery    = 15 * time.Second
	todayEvery      = time.Minute
	adviceEvery     = time.Minute
	feedRetry       = 5 * time.Second
	nothingMeasured = "Полезной активности пока не было"
)

type fetched[T any] struct {
	mu      sync.Mutex
	value   T
	key     string
	at      time.Time
	tried   time.Time
	loading bool
}

func (f *fetched[T]) get(key string, every time.Duration, now time.Time, load func() (T, error), done func()) (T, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	stale := f.at.IsZero() || f.key != key || now.Sub(f.at) >= every
	if stale && !f.loading && now.Sub(f.tried) >= min(every, feedRetry) || f.key != key && !f.loading {
		f.loading, f.tried = true, now
		go func() {
			value, err := load()
			f.mu.Lock()
			f.loading = false
			if err == nil {
				f.value, f.key, f.at = value, key, time.Now()
			}
			f.mu.Unlock()
			if err == nil {
				done()
			}
		}()
	}
	if f.key != key || f.at.IsZero() {
		var none T
		return none, 0
	}
	return f.value, now.Sub(f.at)
}

type widgetFeed struct {
	wake    chan struct{}
	open    atomic.Bool
	session fetched[activity.SessionActivity]
	today   fetched[activity.Report]
	advice  fetched[*plan.Advice]
	resting activity.Status
}

func (f *widgetFeed) poke() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (a *App) newWidget() *widget.Window {
	return widget.New(a.log.Named("overlay"), widget.Spots{Circle: a.prefs.Overlay, Pill: a.prefs.Plaque}, widget.Handlers{
		Act:   a.widgetAct,
		Moved: a.rememberSpot,
		Home:  mainWindowSpot,
		Open: func(open bool) {
			a.feed.open.Store(open)
			a.feed.poke()
		},
	})
}

func (a *App) runWidget(ctx context.Context) {
	ticker := time.NewTicker(widgetTick)
	defer ticker.Stop()
	for {
		a.widget.Show(a.widgetView(time.Now()))
		select {
		case <-ctx.Done():
			return
		case <-a.feed.wake:
		case <-ticker.C:
		}
	}
}

func (a *App) widgetAct(id string) {
	var err error
	switch id {
	case widget.ActPause:
		err = a.togglePause()
	case widget.ActSkipBreak:
		_, err = a.SkipBreak()
	case widget.ActComplete:
		_, err = a.Stop(models.OutcomeCompleted)
	case widget.ActStop:
		_, err = a.Stop("")
	case widget.ActOpen, widget.ActPillOpen:
		a.OpenWindow()
	case widget.ActOff:
		a.AskClose()
	case widget.ActPillHide:
		_, err = a.HidePlaque()
	}
	if err != nil {
		a.log.Warn("действие в оверлее", zap.String("id", id), zap.Error(err))
	}
	a.feed.poke()
}

type screenView struct {
	Mode   string          `json:"mode"`
	Closed bool            `json:"closed"`
	Widget widget.Snapshot `json:"widget"`
}

func (a *App) screenNow() any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return screenView{Mode: a.mode, Closed: a.closed, Widget: a.widget.Snapshot()}
}

func (a *App) widgetView(now time.Time) widget.View {
	a.mu.Lock()
	mode, since := a.mode, a.restSince
	a.mu.Unlock()
	if mode == modeMain || a.backend() != nil {
		return widget.View{}
	}
	settings := a.engine.Settings()
	v := widget.View{Circle: widget.Circle{Style: widgetStyle(settings.Overlay)}}
	if mode == modeRest {
		a.fillPill(&v, now, since)
		return v
	}
	st, status := a.engine.Snapshot(), a.activity.Status()
	if !circleHasWork(st, status) {
		return widget.View{}
	}
	a.fillCircle(&v, now, st, status)
	return v
}

func circleHasWork(st engine.State, status activity.Status) bool {
	if st.Phase == engine.PhaseIdle {
		return false
	}
	nobodyHere := status.Tracking && status.Kind == models.ActivityIdle
	waitsForPerson := st.PausedAway || st.ResumesFocus
	return !nobodyHere || !waitsForPerson
}

func widgetStyle(o models.OverlayConfig) widget.Style {
	return widget.Style{
		Size: o.Size, DigitsSize: o.DigitsSize, ControlsSize: o.ButtonsSize,
		CircleOpacity: o.CircleOpacity, DigitsOpacity: o.DigitsOpacity, ShowDigits: o.ShowTime,
	}
}

func (a *App) fillPill(v *widget.View, now, since time.Time) {
	st := a.activity.Status()
	if st.Kind == models.ActivityRest || st.Kind == models.ActivityUnplanned {
		a.feed.resting = st
	}
	resting := a.feed.resting
	v.Mode = widget.ModePill
	v.Pill = widget.Pill{Name: widget.RestName(resting), Outside: resting.Kind == models.ActivityUnplanned}
	if !since.IsZero() {
		v.Pill.Clock = widget.Elapsed(now.Sub(since))
	} else {
		v.Pill.Clock = widget.Elapsed(0)
	}
	if !a.feed.open.Load() {
		return
	}
	detail := resting.Detail
	if detail == "" {
		detail = resting.Summary
	}
	v.Card.Heading = v.Pill.Name
	v.Card.Lines = lines(widget.Line{ID: "rest-detail", Text: detail},
		widget.Line{ID: "rest-plan", Text: widget.AdviceLine(a.advice(now, engine.State{}), engine.PhaseIdle), Strong: true})
}

func (a *App) fillCircle(v *widget.View, now time.Time, st engine.State, status activity.Status) {
	focus := st.Phase == engine.PhaseFocus
	c := &v.Circle
	v.Mode = widget.ModeCircle
	c.Break = !focus
	c.Paused = st.Paused
	c.Fraction = 1
	if st.PlannedSeconds > 0 {
		c.Fraction = float64(st.RemainingSeconds) / float64(st.PlannedSeconds)
	}
	c.Digits = widget.Countdown(st.RemainingSeconds)
	var pomodoro widget.Breakdown
	if focus && st.SessionID != nil {
		pomodoro = a.pomodoroParts(now, st, status)
		c.Sectors = widget.SpentSectors(pomodoro.Parts, st.PlannedSeconds, c.Fraction)
	}
	if a.feed.open.Load() {
		v.Card = a.circleCard(now, st, status, pomodoro)
	}
}

func (a *App) pomodoroParts(now time.Time, st engine.State, status activity.Status) widget.Breakdown {
	id := *st.SessionID
	totals, age := a.feed.session.get(id.String()+status.Kind+status.Activity, sessionEvery, now, func() (activity.SessionActivity, error) {
		return a.activity.Session(a.ctx, id)
	}, a.feed.poke)
	if st.Paused {
		age = 0
	}
	return widget.UsefulParts(widget.WithLive(totals.Activities, status, age), widget.MaxParts)
}

func (a *App) advice(now time.Time, st engine.State) *plan.Advice {
	key := string(st.Phase) + widget.Topic(st)
	if st.SessionID != nil {
		key += st.SessionID.String()
	}
	got, _ := a.feed.advice.get(key, adviceEvery, now, func() (*plan.Advice, error) { return a.plan.Advice(a.ctx) }, a.feed.poke)
	return got
}

func (a *App) circleCard(now time.Time, st engine.State, status activity.Status, pomodoro widget.Breakdown) widget.Card {
	card := widget.Card{
		Heading:  circleHeading(st),
		Controls: circleControls(st),
		Links: []widget.Button{
			{ID: widget.ActOpen, Label: "Открыть"},
			{ID: widget.ActOff, Label: "Выключить", Icon: widget.IconClose, Tone: widget.ToneDanger},
		},
	}
	if st.Phase == engine.PhaseFocus {
		card.Sections = append(card.Sections, widget.Section{
			ID: "useful-pomodoro", TotalID: "pomodoro-total", ItemID: "pomodoro-item", Title: "Этот помидор",
			Total: widget.Spent(pomodoro.Total), Empty: nothingMeasured, Dots: true, Parts: pomodoro.Parts,
		})
	}
	report, age := a.feed.today.get("", todayEvery, now, func() (activity.Report, error) { return a.activity.Report(a.ctx, "") }, a.feed.poke)
	today := widget.UsefulParts(widget.WithLive(report.Activities, status, age), widget.MaxTodayParts)
	card.Sections = append(card.Sections, widget.Section{
		ID: "useful-today", TotalID: "today-total", ItemID: "today-item", Title: "Сегодня полезно", Total: widget.Spent(today.Total), Parts: today.Parts,
	})
	seen := ""
	if status.Tracking && status.Kind != models.ActivityIdle && status.Summary != "" {
		seen = "Сейчас: " + status.Summary
	}
	advice := a.advice(now, st)
	matches := advice != nil && st.Phase == engine.PhaseFocus && advice.Matches
	card.Lines = lines(widget.Line{ID: "overlay-now", Text: seen},
		widget.Line{ID: "overlay-plan", Text: widget.AdviceLine(advice, st.Phase), Strong: !matches})
	return card
}

func lines(list ...widget.Line) []widget.Line {
	var out []widget.Line
	for _, l := range list {
		if l.Text != "" {
			out = append(out, l)
		}
	}
	return out
}

func circleHeading(st engine.State) string {
	switch {
	case st.Phase == engine.PhaseFocus && widget.Topic(st) != "":
		return widget.Topic(st)
	case st.Phase == engine.PhaseFocus:
		return "Фокус без темы"
	case st.Phase == engine.PhaseLongBreak:
		return "Длинный перерыв"
	}
	return "Перерыв"
}

func circleControls(st engine.State) []widget.Button {
	out := []widget.Button{{ID: widget.ActPause, Icon: widget.IconPause, Label: "Пауза", Tone: widget.TonePrimary}}
	if st.Paused {
		out[0].Icon, out[0].Label = widget.IconPlay, "Продолжить"
	}
	if st.Phase == engine.PhaseFocus {
		out = append(out, widget.Button{ID: widget.ActComplete, Icon: widget.IconCheck, Label: "Завершить"})
	} else {
		out = append(out, widget.Button{ID: widget.ActSkipBreak, Icon: widget.IconSkip, Label: "К помидору"})
	}
	return append(out, widget.Button{ID: widget.ActStop, Icon: widget.IconStop, Label: "Стоп", Tone: widget.ToneDanger})
}
