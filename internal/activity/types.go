package activity

import (
	"strings"
	"time"
	"unicode"

	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	CategoryProgramming = "programming"
	CategoryAI          = "ai_projects"
	CategoryStudy       = "study"
	CategoryEducation   = "education_video"
	CategoryReading     = "reading"
	CategoryJobSearch   = "job_search"
	CategoryEnglish     = "english"
	CategoryTyping      = "typing"
	CategoryWork        = "work"
	CategoryNews        = "news"
	CategoryGames       = "games"
	CategoryVideo       = "entertainment_video"
	CategorySocial      = "social"
	CategoryShopping    = "shopping"
	CategoryMessaging   = "messaging"
	CategoryMail        = "mail"
	CategoryCall        = "call"
	CategoryScience     = "popular_science"
	CategorySystem      = "system"
	CategoryOther       = "other"

	DetectorAgent  = "agent"
	DetectorRules  = "rules"
	DetectorRemote = "remote"
)

type Window struct {
	Handle  uintptr
	PID     uint32
	App     string
	Path    string
	Title   string
	Class   string
	AIAgent string
}

type Sample struct {
	At            time.Time
	LastInput     time.Time
	Window        Window
	SecureDesktop bool
	Remote        bool
	Protected     bool
	Own           bool
	Locked        bool
	NoWindow      bool
	Call          string
	CallSeen      time.Time
}

type Node struct {
	ID         string
	ParentID   string
	Kind       string
	Name       string
	Path       string
	Source     string
	BindTaskID string
}

func (n Node) Binding() engine.Binding {
	if n.BindTaskID != "" {
		source := n.Source
		if source == "" {
			source = "tasks"
		}
		return engine.Binding{Task: &models.TaskRef{Source: source, ExternalID: n.BindTaskID, TitleSnapshot: n.Name}}
	}
	name := n.Name
	return engine.Binding{Label: &name}
}

type Verdict struct {
	Kind        string `json:"kind"`
	Category    string `json:"category"`
	NodeID      string `json:"node_id"`
	Activity    string `json:"activity"`
	NewActivity string `json:"new_activity"`
	Reading     bool   `json:"reading"`
	Media       bool   `json:"media"`
	Summary     string `json:"summary"`
	Topic       string `json:"topic"`
	Detail      string `json:"detail"`
	Detector    string `json:"detector"`

	binding *engine.Binding
	guess   bool
}

func (v Verdict) Binding() *engine.Binding {
	return v.binding
}

func (v Verdict) Productive() bool {
	return v.Kind == models.ActivityUseful || v.Kind == models.ActivityRemote
}

func (v Verdict) NotRest() bool {
	return v.Productive() || v.Kind == models.ActivityUnplanned
}

type Input struct {
	Window   Window
	Nodes    []Node
	Shot     []byte
	Previous string
}

type AgentStatus struct {
	Enabled    bool   `json:"enabled"`
	Model      string `json:"model"`
	CallsToday int    `json:"calls_today"`
	CallLimit  int    `json:"call_limit"`
	LastError  string `json:"last_error"`
	PausedTill string `json:"paused_till,omitempty"`
}

type Status struct {
	Tracking    bool        `json:"tracking"`
	Kind        string      `json:"kind"`
	Activity    string      `json:"activity"`
	Category    string      `json:"category"`
	App         string      `json:"app"`
	Title       string      `json:"title"`
	Summary     string      `json:"summary"`
	Topic       string      `json:"topic"`
	Detail      string      `json:"detail"`
	Call        string      `json:"call"`
	Detector    string      `json:"detector"`
	Since       *time.Time  `json:"since"`
	RestSince   *time.Time  `json:"rest_since"`
	IdleSeconds int         `json:"idle_seconds"`
	IdleLimit   int         `json:"idle_limit_seconds"`
	Agent       AgentStatus `json:"agent"`
}

func Flatten(tree []Tree) []Node {
	var out []Node
	var walk func(items []Tree, parent Node)
	walk = func(items []Tree, parent Node) {
		for _, t := range items {
			path := t.Name
			if parent.Path != "" {
				path = parent.Path + " / " + t.Name
			}
			n := Node{ID: t.ID, ParentID: parent.ID, Kind: t.Kind, Name: t.Name, Path: path, Source: t.Source, BindTaskID: t.BindTaskID}
			out = append(out, n)
			walk(t.Children, n)
		}
	}
	walk(tree, Node{})
	return out
}

type Tree struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source,omitempty"`
	BindTaskID string `json:"bind_task_id,omitempty"`
	Children   []Tree `json:"children,omitempty"`
}

func normalize(s string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
			continue
		}
		if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func findNode(nodes []Node, id string) (Node, bool) {
	for _, n := range nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

func findByName(nodes []Node, name string) (Node, bool) {
	want := normalize(name)
	if want == "" {
		return Node{}, false
	}
	for _, n := range nodes {
		if normalize(n.Name) == want {
			return n, true
		}
	}
	return Node{}, false
}

func (v *Verdict) resolve(nodes []Node) {
	v.bind(nodes)
	switch {
	case v.Kind != models.ActivityUseful || v.binding != nil:
	case v.Category == CategoryOther && v.Activity == "":
		v.Kind = models.ActivityUnknown
	case len(nodes) > 0:
		v.Kind = models.ActivityUnplanned
	}
}

func systemVerdict(detail string) Verdict {
	return Verdict{
		Kind: models.ActivityUnknown, Category: CategorySystem, Summary: summaryFor(CategorySystem),
		Detail: detail, Detector: DetectorRules,
	}
}

func (v *Verdict) bind(nodes []Node) {
	v.binding = nil
	if v.Category == CategoryOther {
		v.NodeID, v.Activity = "", v.NewActivity
		return
	}
	if v.Detector == DetectorAgent {
		v.alignWithCategory(nodes)
	}
	if v.NodeID != "" {
		if n, ok := findNode(nodes, v.NodeID); ok {
			v.attach(n)
			return
		}
		v.NodeID = ""
	}
	if v.NewActivity != "" {
		if n, ok := findByName(nodes, v.NewActivity); ok {
			v.attach(n)
			return
		}
		v.Activity = v.NewActivity
	}
}

func (v *Verdict) attach(n Node) {
	v.NodeID = n.ID
	v.Activity = n.Name
	v.NewActivity = ""
	if v.Topic == "" {
		v.Topic = n.Path
	}
	b := n.Binding()
	v.binding = &b
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
