package plan

import (
	"context"
	"strings"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type Advice struct {
	Idx          int    `json:"idx"`
	Title        string `json:"title"`
	StartMinutes *int   `json:"start_minutes"`
	Matches      bool   `json:"matches"`
	Next         string `json:"next"`
}

func (s *Service) Advice(ctx context.Context) (*Advice, error) {
	views, err := s.Day(ctx, false)
	if err != nil {
		return nil, err
	}
	var pending []SlotView
	for _, v := range views {
		if v.Done || v.Overflow || v.SessionState == SessionDone || v.SessionState == SessionStopped {
			continue
		}
		pending = append(pending, v)
	}
	if len(pending) == 0 {
		return nil, nil
	}
	cur := pending[0]
	a := &Advice{Idx: cur.Idx, Title: slotTopic(cur), StartMinutes: cur.StartMinutes}
	if active := s.activeSession(ctx); active != nil && active.Kind == models.KindFocus && active.EndedAt == nil {
		a.Matches = viewHolds(cur, active)
	}
	if len(pending) > 1 {
		a.Next = slotTopic(pending[1])
	}
	return a, nil
}

func slotTopic(v SlotView) string {
	switch {
	case v.Task != nil && strings.TrimSpace(v.Task.TitleSnapshot) != "":
		return strings.TrimSpace(v.Task.TitleSnapshot)
	case v.Label != nil && strings.TrimSpace(*v.Label) != "":
		return strings.TrimSpace(*v.Label)
	}
	return ""
}

func viewHolds(v SlotView, ses *models.Session) bool {
	if v.Task != nil || ses.TaskExternalID != nil {
		return v.Task != nil && ses.TaskExternalID != nil && v.Task.ExternalID == *ses.TaskExternalID
	}
	return v.Label != nil && ses.Label != nil && strings.EqualFold(strings.TrimSpace(*v.Label), strings.TrimSpace(*ses.Label))
}
