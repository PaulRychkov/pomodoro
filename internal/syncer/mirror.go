package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	segmentsPushed   = "segments_pushed"
	segmentsPulled   = "segments_pulled"
	segmentsPullPage = "segments_pull_page"
	visitsPushed     = "visits_pushed"

	mirrorBatch = 200
)

var errStuck = errors.New("the exchange does not move forward")

type Mirror struct {
	Local *Service
	Hub   ActivityHub
	Log   *zap.Logger

	pages   pager
	patient time.Duration
}

func (m *Mirror) Once(ctx context.Context) error {
	ctx, done := context.WithTimeout(ctx, exchangeTimeout)
	defer done()
	if err := m.pullSegments(ctx); err != nil {
		return fmt.Errorf("activity from the hub: %w", err)
	}
	var segments, visits error
	if err := m.pushSegments(ctx); err != nil {
		segments = fmt.Errorf("activity to the hub: %w", err)
	}
	if err := m.pushVisits(ctx); err != nil {
		visits = fmt.Errorf("browser history to the hub: %w", err)
	}
	return errors.Join(segments, visits)
}

func (m *Mirror) pace() *pager {
	m.pages.largest, m.pages.patient = mirrorBatch, m.patient
	return &m.pages
}

type segmentPass struct {
	Since   time.Time `json:"since"`
	After   *Position `json:"after,omitempty"`
	Started time.Time `json:"started"`
}

func (m *Mirror) resumedPass(ctx context.Context) segmentPass {
	var pass segmentPass
	if raw := m.Local.getText(ctx, segmentsPullPage); raw != "" && json.Unmarshal([]byte(raw), &pass) == nil && pass.After != nil {
		return pass
	}
	pass = segmentPass{Since: m.Local.GetState(ctx, segmentsPulled)}
	if !pass.Since.IsZero() {
		pass.Since = pass.Since.Add(-pullOverlap)
	}
	return pass
}

func (m *Mirror) pullSegments(ctx context.Context) error {
	pass := m.resumedPass(ctx)
	first, taken := pass.Since.IsZero(), 0
	for {
		var page SegmentPage
		again, err := m.pace().deliver(ctx, m.Log, func(one context.Context) error {
			var err error
			page, err = m.Hub.Segments(one, SegmentQuery{Since: pass.Since, After: pass.After, Limit: m.pace().limit()})
			return err
		})
		if err != nil {
			return err
		}
		if again {
			continue
		}
		if err := m.Local.KeepSegments(ctx, page.Segments); err != nil {
			return err
		}
		taken += len(page.Segments)
		if pass.Started.IsZero() {
			pass.Started = page.ServerTime
		}
		if page.Next == nil {
			break
		}
		if pass.After != nil && pass.After.ID == page.Next.ID && pass.After.At.Equal(page.Next.At) {
			return fmt.Errorf("%w: %s at %s", errStuck, segmentsPulled, page.Next.At)
		}
		pass.After = page.Next
		raw, err := json.Marshal(pass)
		if err != nil {
			return err
		}
		m.Local.setText(ctx, segmentsPullPage, string(raw))
	}
	m.Local.SetState(ctx, segmentsPulled, pass.Started)
	m.Local.setText(ctx, segmentsPullPage, "")
	if first {
		m.Log.Info("активность за прошлые дни взята с сервера", zap.Int("segments", taken))
	}
	return nil
}

func (m *Mirror) pushSegments(ctx context.Context) error {
	return pushPages(ctx, m, pages[models.ActivitySegment]{
		cursor: segmentsPushed, by: "updated_at",
		scope:  func(q *gorm.DB) *gorm.DB { return q.Where("source = ?", ownSegments) },
		at:     func(s models.ActivitySegment) time.Time { return s.UpdatedAt },
		newest: m.Hub.NewestSegment,
		send:   m.Hub.KeepSegments,
	})
}

func (m *Mirror) pushVisits(ctx context.Context) error {
	return pushPages(ctx, m, pages[models.BrowserVisit]{
		cursor: visitsPushed, by: "created_at",
		scope:  func(q *gorm.DB) *gorm.DB { return q },
		at:     func(v models.BrowserVisit) time.Time { return v.CreatedAt },
		newest: m.Hub.NewestVisit,
		send:   m.Hub.KeepVisits,
	})
}

type pages[T any] struct {
	cursor, by string
	scope      func(*gorm.DB) *gorm.DB
	at         func(T) time.Time
	newest     func(context.Context) (time.Time, error)
	send       func(context.Context, []T) error
}

func pushPages[T any](ctx context.Context, m *Mirror, p pages[T]) error {
	asked := false
	for {
		cursor, size := m.Local.GetState(ctx, p.cursor), m.pace().limit()
		read := func() *gorm.DB { return p.scope(m.Local.DB.WithContext(ctx)) }
		var rows []T
		if err := read().Where(p.by+" > ?", cursor).Order(p.by).Limit(size).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		full := len(rows) == size
		if full && !asked {
			one, done := context.WithTimeout(ctx, m.pace().patience())
			newest, err := p.newest(one)
			done()
			if err != nil {
				return err
			}
			asked = true
			if newest.After(cursor) {
				m.Local.SetState(ctx, p.cursor, newest)
				continue
			}
		}
		at := p.at
		last := at(rows[len(rows)-1])
		if full {
			var ties []T
			if err := read().Where(p.by+" = ?", last).Find(&ties).Error; err != nil {
				return err
			}
			for len(rows) > 0 && at(rows[len(rows)-1]).Equal(last) {
				rows = rows[:len(rows)-1]
			}
			rows = append(rows, ties...)
		}
		if !last.After(cursor) {
			return fmt.Errorf("%w: %s at %s", errStuck, p.cursor, last)
		}
		again, err := m.pace().deliver(ctx, m.Log, func(one context.Context) error { return p.send(one, rows) })
		if err != nil {
			return err
		}
		if again {
			continue
		}
		m.Local.SetState(ctx, p.cursor, last)
		if !full {
			return nil
		}
	}
}
