package activity

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type AgentConfig struct {
	URL         string
	Key         string
	Model       string
	CallLimit   int
	MinInterval time.Duration
	Timeout     time.Duration
	Screenshots bool
}

var ErrAgentUnavailable = errors.New("activity agent unavailable")

type Agent struct {
	cfg  AgentConfig
	http *http.Client
	now  func() time.Time

	mu        sync.Mutex
	day       string
	calls     int
	lastCall  time.Time
	pausedTil time.Time
	lastError string
}

func NewAgent(cfg AgentConfig) *Agent {
	if cfg.URL == "" {
		cfg.URL = "https://ai-gateway.vercel.sh/v1"
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if cfg.Model == "" {
		cfg.Model = "alibaba/qwen3.8-flash"
	}
	if cfg.CallLimit <= 0 {
		cfg.CallLimit = 1000
	}
	if cfg.MinInterval <= 0 {
		cfg.MinInterval = 3 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 45 * time.Second
	}
	return &Agent{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}, now: time.Now}
}

func (a *Agent) WantsScreenshot() bool {
	return a.cfg.Screenshots
}

func (a *Agent) Ready() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.readyLocked(a.now())
}

func (a *Agent) readyLocked(now time.Time) bool {
	if a.cfg.Key == "" {
		return false
	}
	if day := now.Format("2006-01-02"); day != a.day {
		a.day = day
		a.calls = 0
	}
	if now.Before(a.pausedTil) || a.calls >= a.cfg.CallLimit {
		return false
	}
	return now.Sub(a.lastCall) >= a.cfg.MinInterval
}

func (a *Agent) Status() AgentStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := AgentStatus{
		Enabled:    a.cfg.Key != "",
		Model:      a.cfg.Model,
		CallsToday: a.calls,
		CallLimit:  a.cfg.CallLimit,
		LastError:  a.lastError,
	}
	if a.cfg.Key == "" {
		st.LastError = "ключ агента не задан (POMO_AGENT_KEY)"
	}
	if a.now().Before(a.pausedTil) {
		st.PausedTill = a.pausedTil.Format(time.RFC3339)
	}
	return st
}

func (a *Agent) Classify(ctx context.Context, in Input) (Verdict, error) {
	a.mu.Lock()
	now := a.now()
	if !a.readyLocked(now) {
		a.mu.Unlock()
		return Verdict{}, ErrAgentUnavailable
	}
	a.calls++
	a.lastCall = now
	a.mu.Unlock()

	v, status, err := a.call(ctx, in)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.lastError = err.Error()
		a.pausedTil = a.now().Add(backoffFor(status))
		return Verdict{}, err
	}
	a.lastError = ""
	return v, nil
}

func backoffFor(status int) time.Duration {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return 30 * time.Minute
	case http.StatusPaymentRequired:
		return time.Hour
	case http.StatusTooManyRequests:
		return 5 * time.Minute
	default:
		return time.Minute
	}
}

const agentPrompt = `Ты — наблюдатель активности за ноутбуком. По снимку активного окна, имени процесса и заголовку окна определи, чем пользователь занят прямо сейчас, и верни строго один JSON-объект без пояснений.

Полезные активности (useful=true): работа, программирование, чат с ИИ-агентом над проектом (Claude Code, Cursor, Copilot), учёба, чтение профессиональных и образовательных статей (Medium, Хабр, документация, arXiv), образовательные видео (лекции, туториалы, курсы, доклады, разборы), английский, тренировка слепой печати, поиск работы.
Неполезные (useful=false): новости, игры, развлекательные видео и стримы, музыкальные клипы, соцсети и мемы, покупки, переписка не по делу.
YouTube и подобные — смотри на содержание видео: обучающее — полезно, развлекательное — нет.
Системные и служебные программы (настройки Windows и питания, драйверы, мониторинг железа, диспетчер задач, проводник, установщики) — вспомогательные действия, а не отдых: useful=true; если указано, чем пользователь занимался до этого окна, выбери тот же узел.

Дерево активностей пользователя (id | путь):
%s

Правила выбора узла:
- Сначала ищи подходящий узел в дереве по смыслу. Например, работа с ИИ-агентом над пет-проектами относится к узлу про ИИ, если он есть.
- new_activity заполняй только для полезной активности, если ни один узел не подходит; дай короткое русское название вида занятия (не названия сайта или файла), а в new_parent_id — id самого близкого по смыслу узла-темы или пустую строку.
- Для неполезной активности node_id и new_activity оставь пустыми.

Поля ответа:
{"useful": bool, "category": одно из [programming, ai_projects, study, education_video, reading, job_search, english, typing, work, news, games, entertainment_video, social, shopping, messaging, other], "node_id": "id узла или пустая строка", "new_activity": "", "new_parent_id": "", "reading": bool — на экране длинный текст, который читают, "media": bool — основное содержимое окна сейчас видео, "summary": "до 8 слов по-русски, что происходит"}`

type chatContent struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type chatRequest struct {
	Model          string            `json:"model"`
	Messages       []chatMessage     `json:"messages"`
	Temperature    float64           `json:"temperature"`
	MaxTokens      int               `json:"max_tokens"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type agentAnswer struct {
	Useful      bool   `json:"useful"`
	Category    string `json:"category"`
	NodeID      string `json:"node_id"`
	NewActivity string `json:"new_activity"`
	NewParentID string `json:"new_parent_id"`
	Reading     bool   `json:"reading"`
	Media       bool   `json:"media"`
	Summary     string `json:"summary"`
}

func treeListing(nodes []Node) string {
	var b strings.Builder
	for i, n := range nodes {
		if i >= 200 {
			break
		}
		fmt.Fprintf(&b, "%s | %s\n", n.ID, n.Path)
	}
	if b.Len() == 0 {
		return "(дерево пусто)\n"
	}
	return b.String()
}

func (a *Agent) call(ctx context.Context, in Input) (Verdict, int, error) {
	text := fmt.Sprintf("Процесс: %s\nЗаголовок окна: %s", in.Window.App, truncate(in.Window.Title, 300))
	if in.Window.AIAgent != "" {
		text += fmt.Sprintf("\nВ этом приложении запущен ИИ-агент: %s", in.Window.AIAgent)
	}
	if in.Previous != "" {
		text += fmt.Sprintf("\nДо этого окна пользователь занимался: %s", in.Previous)
	}
	user := []chatContent{{Type: "text", Text: text}}
	if len(in.Shot) > 0 {
		user = append(user, chatContent{Type: "image_url", ImageURL: &imageURL{URL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(in.Shot)}})
	}
	body, err := json.Marshal(chatRequest{
		Model: a.cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: fmt.Sprintf(agentPrompt, treeListing(in.Nodes))},
			{Role: "user", Content: user},
		},
		Temperature:    0.1,
		MaxTokens:      2000,
		ResponseFormat: map[string]string{"type": "json_object"},
	})
	if err != nil {
		return Verdict{}, 0, fmt.Errorf("encode agent request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.URL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Verdict{}, 0, fmt.Errorf("build agent request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.Key)
	req.Header.Set("X-Title", "pomodoro activity agent")
	resp, err := a.http.Do(req)
	if err != nil {
		return Verdict{}, 0, fmt.Errorf("agent request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Verdict{}, resp.StatusCode, fmt.Errorf("read agent response: %w", err)
	}
	var out chatResponse
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return Verdict{}, resp.StatusCode, fmt.Errorf("agent status %d: %s", resp.StatusCode, truncate(msg, 160))
	}
	if len(out.Choices) == 0 {
		return Verdict{}, resp.StatusCode, errors.New("agent returned no choices")
	}
	v, err := parseAnswer(out.Choices[0].Message.Content)
	return v, resp.StatusCode, err
}

func parseAnswer(content string) (Verdict, error) {
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return Verdict{}, fmt.Errorf("agent answer is not json: %s", truncate(content, 120))
	}
	var ans agentAnswer
	if err := json.Unmarshal([]byte(content[start:end+1]), &ans); err != nil {
		return Verdict{}, fmt.Errorf("decode agent answer: %w", err)
	}
	v := Verdict{
		Kind:        models.ActivityRest,
		Category:    strings.TrimSpace(ans.Category),
		NodeID:      strings.TrimSpace(ans.NodeID),
		NewActivity: strings.TrimSpace(ans.NewActivity),
		NewParentID: strings.TrimSpace(ans.NewParentID),
		Reading:     ans.Reading,
		Media:       ans.Media,
		Summary:     truncate(strings.TrimSpace(ans.Summary), 120),
		Detector:    DetectorAgent,
	}
	if ans.Useful {
		v.Kind = models.ActivityUseful
	} else {
		v.NodeID, v.NewActivity, v.NewParentID = "", "", ""
	}
	if v.Category == "" {
		v.Category = CategoryOther
	}
	v.NewActivity = truncate(v.NewActivity, 60)
	return v, nil
}
