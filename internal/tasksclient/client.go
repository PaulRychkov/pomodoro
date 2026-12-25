package tasksclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type TaskOption struct {
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	Title      string `json:"title"`
	TopicPath  string `json:"topic_path"`
}

type Topic struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
}

type Client struct {
	source string
	pool   *endpoints
	http   *http.Client
	kept   *memory

	attempt, patience, grace time.Duration

	mu      sync.Mutex
	flights map[string]*flight
}

func New(addresses, source string) *Client {
	return &Client{
		source:   source,
		pool:     parseEndpoints(addresses),
		http:     newHTTPClient(),
		kept:     newMemory(),
		attempt:  attemptWait,
		patience: firstWait,
		grace:    freshWait,
		flights:  map[string]*flight{},
	}
}

func (c *Client) Remember(path string) *Client {
	c.kept.load(path)
	return c
}

type rawTask struct {
	ID               string  `json:"id"`
	Title            string  `json:"title"`
	TopicID          *string `json:"topic_id"`
	Progress         string  `json:"progress"`
	IsActive         *bool   `json:"is_active"`
	StartTimeMin     *int    `json:"start_time_minutes"`
	DurationMin      *int    `json:"estimated_duration_minutes"`
	EffortMinutes    *int    `json:"effort_minutes"`
	Priority         int     `json:"priority"`
	RequiresPomodoro *bool   `json:"requires_pomodoro"`
}

type DueTask struct {
	Option       TaskOption
	TopicID      *string
	EffortMin    *int
	Priority     int
	StartTimeMin *int
	DurationMin  *int
	Blocked      bool
	Closed       bool
}

func Open(planned []DueTask) []DueTask {
	var out []DueTask
	for _, t := range planned {
		if !t.Closed {
			out = append(out, t)
		}
	}
	return out
}

func (c *Client) Topics(ctx context.Context) ([]Topic, error) {
	body, err := c.read(ctx, "/api/v1/topics")
	if err != nil {
		return nil, fmt.Errorf("fetch topics: %w", err)
	}
	var out []Topic
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode topics response: %w", err)
	}
	return out, nil
}

func (c *Client) CreateTopic(ctx context.Context, name, parentID string) (Topic, error) {
	payload := map[string]any{"name": name}
	if parentID != "" {
		payload["parent_id"] = parentID
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Topic{}, fmt.Errorf("encode topic: %w", err)
	}
	var out Topic
	err = c.onOne(ctx, func(base string) error {
		raw, status, err := c.post(ctx, base, "/api/v1/topics", string(body))
		if err != nil {
			return fmt.Errorf("create topic: %w", err)
		}
		if status != http.StatusCreated && status != http.StatusOK {
			return fmt.Errorf("create topic: unexpected status %d", status)
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("decode topic response: %w", err)
		}
		return nil
	})
	return out, err
}

const (
	occurrencePending   = "pending"
	occurrenceCompleted = "completed"
	occurrenceMissed    = "missed"
)

type rawOccurrence struct {
	ID     string   `json:"id"`
	TaskID string   `json:"task_id"`
	Status string   `json:"status"`
	Task   *rawTask `json:"task"`
}

func (c *Client) openTasks(ctx context.Context) ([]rawTask, error) {
	body, err := c.read(ctx, "/api/v1/tasks")
	if err != nil {
		return nil, fmt.Errorf("fetch tasks: %w", err)
	}
	all, err := decodeTasks(body)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, t := range all {
		if t.ID == "" || t.Title == "" || t.IsActive != nil && !*t.IsActive {
			continue
		}
		if t.Progress == "completed" || t.Progress == "cancelled" {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func (c *Client) Search(ctx context.Context, query string, limit int) ([]TaskOption, error) {
	if limit <= 0 {
		limit = 20
	}
	raw, err := c.openTasks(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	out := make([]TaskOption, 0, limit)
	for _, t := range raw {
		if needle != "" && !strings.Contains(strings.ToLower(t.Title), needle) {
			continue
		}
		out = append(out, TaskOption{Source: c.source, ExternalID: t.ID, Title: t.Title})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (c *Client) Pickable(ctx context.Context) ([]DueTask, error) {
	raw, err := c.openTasks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DueTask, 0, len(raw))
	for _, t := range raw {
		if t.StartTimeMin != nil {
			continue
		}
		out = append(out, DueTask{
			Option:    TaskOption{Source: c.source, ExternalID: t.ID, Title: t.Title},
			TopicID:   t.TopicID,
			EffortMin: t.EffortMinutes,
			Priority:  t.Priority,
		})
	}
	return out, nil
}

func pendingOn(now time.Time) string {
	day := now.Format("2006-01-02")
	return fmt.Sprintf("%s?from=%s&to=%s&status=pending", occurrencesPrefix, day, day)
}

func plannedOn(now time.Time) string {
	day := now.Format("2006-01-02")
	return fmt.Sprintf("%s?from=%s&to=%s", occurrencesPrefix, day, day)
}

func (c *Client) DueToday(ctx context.Context, now time.Time) ([]DueTask, error) {
	planned, err := c.PlannedToday(ctx, now)
	return Open(planned), err
}

func (c *Client) PlannedToday(ctx context.Context, now time.Time) ([]DueTask, error) {
	return c.planned(c.read(ctx, plannedOn(now)))
}

func (c *Client) RefreshPlanned(ctx context.Context, now time.Time) ([]DueTask, error) {
	return c.planned(c.live(ctx, plannedOn(now)))
}

func openFirst(occs []rawOccurrence) (ordered []rawOccurrence, open int) {
	var closed []rawOccurrence
	for _, o := range occs {
		switch o.Status {
		case "", occurrencePending:
			ordered = append(ordered, o)
		case occurrenceCompleted, occurrenceMissed:
			closed = append(closed, o)
		}
	}
	return append(ordered, closed...), len(ordered)
}

func (c *Client) planned(body []byte, err error) ([]DueTask, error) {
	if err != nil {
		return nil, fmt.Errorf("fetch occurrences: %w", err)
	}
	occs, err := decodeOccurrences(body)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []DueTask
	ordered, open := openFirst(occs)
	for i, o := range ordered {
		t, closed := o.Task, i >= open
		if t == nil || t.ID == "" || t.Title == "" || seen[t.ID] {
			continue
		}
		if t.IsActive != nil && !*t.IsActive {
			continue
		}
		if t.Progress == "cancelled" || t.Progress == "completed" && !closed {
			continue
		}
		fixedTime := t.StartTimeMin != nil
		wantsPomodoro := t.RequiresPomodoro == nil || *t.RequiresPomodoro
		if !fixedTime && !wantsPomodoro {
			continue
		}
		seen[t.ID] = true
		out = append(out, DueTask{
			Option:       TaskOption{Source: c.source, ExternalID: t.ID, Title: t.Title},
			TopicID:      t.TopicID,
			EffortMin:    t.EffortMinutes,
			Priority:     t.Priority,
			StartTimeMin: t.StartTimeMin,
			DurationMin:  t.DurationMin,
			Blocked:      fixedTime && !wantsPomodoro,
			Closed:       closed,
		})
	}
	return out, nil
}

func (c *Client) onTodayOccurrence(ctx context.Context, taskID string, now time.Time, act func(base, id string) error) (bool, error) {
	found := false
	err := c.onOne(ctx, func(base string) error {
		body, err := c.get(ctx, base, pendingOn(now), c.attempt)
		if err != nil {
			return unsent{fmt.Errorf("fetch occurrences: %w", err)}
		}
		occs, err := decodeOccurrences(body)
		if err != nil {
			return err
		}
		for _, o := range occs {
			if o.TaskID == taskID && o.ID != "" {
				if err := act(base, o.ID); err != nil {
					return err
				}
				found = true
				return nil
			}
		}
		return nil
	})
	return found, err
}

func (c *Client) occurrenceAction(ctx context.Context, base, id, action, body string) error {
	_, status, err := c.post(ctx, base, occurrencesPrefix+"/"+id+"/"+action, body)
	if err != nil {
		return fmt.Errorf("%s occurrence: %w", action, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("%s occurrence: unexpected status %d", action, status)
	}
	return nil
}

func (c *Client) LogProgress(ctx context.Context, taskID string, minutes int, now time.Time) error {
	_, err := c.onTodayOccurrence(ctx, taskID, now, func(base, id string) error {
		return c.occurrenceAction(ctx, base, id, "progress", fmt.Sprintf(`{"minutes":%d}`, minutes))
	})
	return err
}

func (c *Client) CompleteTodayOccurrence(ctx context.Context, taskID string, now time.Time) (bool, error) {
	return c.onTodayOccurrence(ctx, taskID, now, func(base, id string) error {
		return c.occurrenceAction(ctx, base, id, "complete", "{}")
	})
}

func decodeOccurrences(body []byte) ([]rawOccurrence, error) {
	var list []rawOccurrence
	if err := json.Unmarshal(body, &list); err == nil {
		return list, nil
	}
	var wrapped struct {
		Occurrences []rawOccurrence `json:"occurrences"`
		Items       []rawOccurrence `json:"items"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode occurrences response: %w", err)
	}
	if wrapped.Occurrences != nil {
		return wrapped.Occurrences, nil
	}
	return wrapped.Items, nil
}

func decodeTasks(body []byte) ([]rawTask, error) {
	var list []rawTask
	if err := json.Unmarshal(body, &list); err == nil {
		return list, nil
	}
	var wrapped struct {
		Tasks []rawTask `json:"tasks"`
		Items []rawTask `json:"items"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode tasks response: %w", err)
	}
	if wrapped.Tasks != nil {
		return wrapped.Tasks, nil
	}
	return wrapped.Items, nil
}
