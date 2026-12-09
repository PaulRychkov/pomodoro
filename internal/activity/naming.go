package activity

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

type share struct {
	key     string
	name    string
	binding engine.Binding
	seconds int
}

func bindingKey(task *models.TaskRef, label *string) string {
	switch {
	case task != nil && task.ExternalID != "":
		return "task\x00" + task.ExternalID
	case label != nil && normalize(*label) != "":
		return "label\x00" + normalize(*label)
	}
	return ""
}

func segmentShare(s models.ActivitySegment, b *engine.Binding) (share, bool) {
	if s.PausedSession || (s.Kind != models.ActivityUseful && s.Kind != models.ActivityRemote) {
		return share{}, false
	}
	name := strings.TrimSpace(s.Activity)
	var bind engine.Binding
	switch {
	case b != nil:
		bind = *b
	case s.TaskExternalID != nil && *s.TaskExternalID != "":
		bind = engine.Binding{Task: &models.TaskRef{Source: "tasks", ExternalID: *s.TaskExternalID, TitleSnapshot: name}}
	case name != "":
		bind = engine.Binding{Label: &name}
	}
	key := bindingKey(bind.Task, bind.Label)
	if key == "" {
		return share{}, false
	}
	return share{key: key, name: name, binding: bind, seconds: s.Seconds()}, true
}

func (t *Tracker) sessionShares(ctx context.Context, now time.Time, id uuid.UUID) (map[uuid.UUID]share, bool) {
	if t.shares != nil && t.shareSession == id {
		return t.shares, true
	}
	if t.deps.Store == nil {
		t.shareSession, t.shares = id, map[uuid.UUID]share{}
		return t.shares, true
	}
	if now.Before(t.sharesRetry) {
		return nil, false
	}
	segs, err := t.deps.Store.ListSessionSegments(ctx, id)
	if err != nil {
		t.deps.Log.Warn("активности помидора для названия", zap.Error(err))
		t.sharesRetry = now.Add(t.opt.HoldAfter)
		return nil, false
	}
	shares := map[uuid.UUID]share{}
	for _, s := range segs {
		if s.SessionID == nil || *s.SessionID != id || (t.seg != nil && s.ID == t.seg.ID) {
			continue
		}
		if sh, ok := segmentShare(s, nil); ok {
			shares[s.ID] = sh
		}
	}
	t.shareSession, t.shares = id, shares
	return shares, true
}

func (t *Tracker) noteClosed(prev *models.ActivitySegment, b *engine.Binding) {
	if t.shares == nil || prev.SessionID == nil || *prev.SessionID != t.shareSession {
		return
	}
	if sh, ok := segmentShare(*prev, b); ok {
		t.shares[prev.ID] = sh
		return
	}
	delete(t.shares, prev.ID)
}

func (t *Tracker) dominant(ctx context.Context, now time.Time, id uuid.UUID, current string) (share, int, bool) {
	shares, ok := t.sessionShares(ctx, now, id)
	if !ok {
		return share{}, 0, false
	}
	totals := map[string]*share{}
	add := func(sh share) {
		if totals[sh.key] == nil {
			copied := sh
			totals[sh.key] = &copied
			return
		}
		totals[sh.key].seconds += sh.seconds
	}
	for _, sh := range shares {
		add(sh)
	}
	if t.seg != nil && t.seg.SessionID != nil && *t.seg.SessionID == id {
		if sh, ok := segmentShare(*t.seg, t.segBinding); ok {
			add(sh)
		}
	}
	var best *share
	for _, sh := range totals {
		if best == nil || sh.seconds > best.seconds || sh.seconds == best.seconds && sh.key == current {
			best = sh
		}
	}
	if best == nil {
		return share{}, 0, false
	}
	held := 0
	if sh := totals[current]; sh != nil {
		held = sh.seconds
	}
	return *best, held, true
}

func (t *Tracker) retitle(ctx context.Context, now time.Time, id uuid.UUID, st engine.State) {
	current := bindingKey(st.Task, st.Label)
	best, held, ok := t.dominant(ctx, now, id, current)
	if !ok || best.key == current || time.Duration(best.seconds-held)*time.Second < t.opt.RetitleMargin {
		return
	}
	if err := t.deps.Control.Retitle(ctx, id, best.binding); err != nil {
		t.deps.Log.Warn("название помидора по активности", zap.Error(err))
		t.holdUntil = now.Add(t.opt.HoldAfter)
		return
	}
	t.deps.Log.Info("помидор назван по основной активности", zap.String("activity", best.name))
}
