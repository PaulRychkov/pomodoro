//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type REST struct {
	base string
	http *http.Client
}

func NewREST(port int) *REST {
	return &REST{base: fmt.Sprintf("http://127.0.0.1:%d", port), http: &http.Client{Timeout: 15 * time.Second}}
}

type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("api %d: %s", e.Status, e.Body) }

func (r *REST) do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, r.base+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

type TaskRef struct {
	Source        string `json:"source"`
	ExternalID    string `json:"external_id"`
	TitleSnapshot string `json:"title_snapshot"`
}

type State struct {
	Phase              string   `json:"phase"`
	NextPhase          string   `json:"next_phase"`
	Paused             bool     `json:"paused"`
	SessionID          *string  `json:"session_id"`
	PlannedSeconds     int      `json:"planned_seconds"`
	RemainingSeconds   int      `json:"remaining_seconds"`
	PausedTotalSeconds int      `json:"paused_total_seconds"`
	Label              *string  `json:"label"`
	Task               *TaskRef `json:"task"`
	NextPlannedSeconds int      `json:"next_planned_seconds"`
	CompletedToday     int      `json:"completed_today"`
	CreditToday        float64  `json:"credit_today"`
	DayTotal           int      `json:"day_total"`
	ResumesFocus       bool     `json:"resumes_focus"`
	AwaitsReturn       bool     `json:"awaits_return"`
	SettingsStamp      string   `json:"settings_stamp"`
}

func (s State) Session() string {
	if s.SessionID == nil {
		return ""
	}
	return *s.SessionID
}

func (s State) Title() string {
	if s.Task != nil {
		return s.Task.TitleSnapshot
	}
	if s.Label != nil {
		return *s.Label
	}
	return ""
}

func (s State) Break() bool { return s.Phase == "short_break" || s.Phase == "long_break" }

func (r *REST) State() (State, error) {
	var st State
	return st, r.do(http.MethodGet, "/api/v1/rpc/state", nil, &st)
}

func (r *REST) rpc(path string, body any) (State, error) {
	var st State
	if body == nil {
		body = map[string]any{}
	}
	return st, r.do(http.MethodPost, "/api/v1/rpc/"+path, body, &st)
}

func (r *REST) StartFocus(label string) (State, error) {
	return r.rpc("start-focus", map[string]any{"label": label})
}

func (r *REST) StartBreak() (State, error) { return r.rpc("start-break", nil) }
func (r *REST) Pause() (State, error)      { return r.rpc("pause", nil) }
func (r *REST) Resume() (State, error)     { return r.rpc("resume", nil) }
func (r *REST) SkipBreak() (State, error)  { return r.rpc("skip-break", nil) }
func (r *REST) StartSlot(idx int) (State, error) {
	return r.rpc("start-slot", map[string]any{"idx": idx})
}
func (r *REST) Stop(outcome string) (State, error) {
	return r.rpc("stop", map[string]any{"outcome": outcome})
}

type Settings map[string]any

func (r *REST) Settings() (Settings, error) {
	var s Settings
	return s, r.do(http.MethodGet, "/api/v1/settings", nil, &s)
}

func (r *REST) PutSettings(s Settings) (Settings, error) {
	var out Settings
	return out, r.do(http.MethodPut, "/api/v1/settings", s, &out)
}

func (r *REST) Patch(change func(Settings)) (Settings, error) {
	s, err := r.Settings()
	if err != nil {
		return nil, err
	}
	change(s)
	return r.PutSettings(s)
}

func sub(s Settings, key string) map[string]any {
	m, _ := s[key].(map[string]any)
	if m == nil {
		m = map[string]any{}
		s[key] = m
	}
	return m
}

type Session struct {
	ID                 string  `json:"id"`
	Kind               string  `json:"kind"`
	Outcome            *string `json:"outcome"`
	Label              *string `json:"label"`
	TaskExternalID     *string `json:"task_external_id"`
	TaskTitle          *string `json:"task_title_snapshot"`
	CreditTwelfths     *int    `json:"credit_twelfths"`
	FocusSeconds       *int    `json:"focus_seconds"`
	PausedTotalSeconds int     `json:"paused_total_seconds"`
	StartedAt          string  `json:"started_at"`
	EndedAt            *string `json:"ended_at"`
}

func (s Session) Title() string {
	if s.TaskTitle != nil {
		return *s.TaskTitle
	}
	if s.Label != nil {
		return *s.Label
	}
	return ""
}

func (s Session) OutcomeValue() string {
	if s.Outcome == nil {
		return ""
	}
	return *s.Outcome
}

func (r *REST) SessionsToday() ([]Session, error) {
	var out []Session
	return out, r.do(http.MethodGet, "/api/v1/rpc/sessions-today", nil, &out)
}

type ActivityStatus struct {
	Tracking    bool    `json:"tracking"`
	Kind        string  `json:"kind"`
	Activity    string  `json:"activity"`
	Category    string  `json:"category"`
	App         string  `json:"app"`
	Title       string  `json:"title"`
	Summary     string  `json:"summary"`
	Topic       string  `json:"topic"`
	Detail      string  `json:"detail"`
	Call        string  `json:"call"`
	Detector    string  `json:"detector"`
	RestSince   *string `json:"rest_since"`
	IdleSeconds int     `json:"idle_seconds"`
	IdleLimit   int     `json:"idle_limit_seconds"`
}

func (r *REST) ActivityStatus() (ActivityStatus, error) {
	var out ActivityStatus
	return out, r.do(http.MethodGet, "/api/v1/activity/status", nil, &out)
}

type ActivityTotal struct {
	Activity string `json:"activity"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Seconds  int    `json:"seconds"`
}

type Totals struct {
	Useful    int `json:"useful_seconds"`
	Unplanned int `json:"unplanned_seconds"`
	Remote    int `json:"remote_seconds"`
	Rest      int `json:"rest_seconds"`
	Idle      int `json:"inactive_screen_seconds"`
	Unknown   int `json:"unknown_seconds"`
}

type Inactive struct {
	From          string  `json:"from"`
	To            string  `json:"to"`
	Seconds       int     `json:"seconds"`
	SessionID     *string `json:"session_id"`
	PausedSession bool    `json:"paused_session"`
}

type TimelineEntry struct {
	Start     string   `json:"start"`
	End       string   `json:"end"`
	Kind      string   `json:"kind"`
	Category  string   `json:"category"`
	Activity  string   `json:"activity"`
	Topics    []string `json:"topics"`
	Details   []string `json:"details"`
	App       string   `json:"app"`
	SessionID string   `json:"session_id"`
}

type Visit struct {
	URL    string `json:"url"`
	Title  string `json:"title"`
	Domain string `json:"domain"`
	Origin string `json:"origin"`
}

type Report struct {
	Totals         Totals          `json:"totals"`
	Activities     []ActivityTotal `json:"activities"`
	InactiveScreen []Inactive      `json:"inactive_screen"`
	PausedByIdle   int             `json:"pomodoros_paused_by_inactivity"`
	PausedByRest   int             `json:"pomodoros_paused_by_rest"`
	Segments       int             `json:"segments"`
	Timeline       []TimelineEntry `json:"timeline"`
	Browser        struct {
		Visits  []Visit           `json:"visits"`
		YouTube []json.RawMessage `json:"youtube"`
	} `json:"browser"`
	Raw json.RawMessage `json:"-"`
}

func (r *REST) Report() (Report, error) { return r.ReportOf("") }

func (r *REST) ReportOf(date string) (Report, error) {
	var raw json.RawMessage
	if err := r.do(http.MethodGet, "/api/v1/activity/report?date="+url.QueryEscape(date), nil, &raw); err != nil {
		return Report{}, err
	}
	var out Report
	err := json.Unmarshal(raw, &out)
	out.Raw = raw
	return out, err
}

type SessionActivity struct {
	SessionID  string          `json:"session_id"`
	Activities []ActivityTotal `json:"activities"`
}

func (r *REST) SessionActivity(id string) (SessionActivity, error) {
	var out SessionActivity
	return out, r.do(http.MethodGet, "/api/v1/rpc/session-activity?id="+url.QueryEscape(id), nil, &out)
}

type PlanSlot struct {
	Idx          int      `json:"idx"`
	Label        *string  `json:"label"`
	Task         *TaskRef `json:"task"`
	Done         bool     `json:"done"`
	Overflow     bool     `json:"overflow"`
	SessionState string   `json:"session_state"`
	StartMinutes *int     `json:"start_minutes"`
	FocusMinutes *int     `json:"focus_minutes"`
	BreakMinutes *int     `json:"break_minutes"`
}

func (p PlanSlot) Title() string {
	if p.Task != nil {
		return p.Task.TitleSnapshot
	}
	if p.Label != nil {
		return *p.Label
	}
	return ""
}

func (r *REST) Plan() ([]PlanSlot, error) {
	var out []PlanSlot
	return out, r.do(http.MethodGet, "/api/v1/rpc/day-plan", nil, &out)
}

type Advice struct {
	Idx     int    `json:"idx"`
	Title   string `json:"title"`
	Matches bool   `json:"matches"`
	Next    string `json:"next"`
}

func (r *REST) Advice() (*Advice, error) {
	var out *Advice
	return out, r.do(http.MethodGet, "/api/v1/rpc/plan-advice", nil, &out)
}

func (r *REST) Healthy() bool {
	_, err := r.State()
	return err == nil
}
