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
	"regexp"
	"strconv"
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

var (
	ErrAgentUnavailable = errors.New("activity agent unavailable")
	errUnusableAnswer   = errors.New("agent answer is not json")
)

const (
	answerTokens    = 4000
	answerTokensMax = 8000
)

type Agent struct {
	cfg  AgentConfig
	http *http.Client
	now  func() time.Time

	mu        sync.Mutex
	day       string
	calls     int
	asked     []time.Time
	perMinute int
	pausedTil time.Time
	lastError string
}

type agentRefusal struct {
	status int
	retry  time.Duration
	text   string
}

func (e *agentRefusal) Error() string {
	return fmt.Sprintf("agent status %d: %s", e.status, e.text)
}

func (e *agentRefusal) Is(target error) bool {
	return target == ErrAgentUnavailable && e.paced()
}

func (e *agentRefusal) paced() bool {
	return e.status == http.StatusTooManyRequests && e.retry > 0 && e.retry <= paceWindow
}

const (
	paceWindow  = time.Minute
	paceReserve = time.Second
)

func NewAgent(cfg AgentConfig) *Agent {
	if cfg.URL == "" {
		cfg.URL = "https://ai-gateway.vercel.sh/v1"
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if cfg.Model == "" {
		cfg.Model = "zai/glm-5.3-flash"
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
		a.perMinute = 0
	}
	if now.Before(a.pausedTil) || a.calls >= a.cfg.CallLimit {
		return false
	}
	recent := a.recentLocked(now)
	if a.perMinute > 0 && recent >= a.perMinute {
		return false
	}
	return recent == 0 || now.Sub(a.asked[recent-1]) >= a.cfg.MinInterval
}

func (a *Agent) recentLocked(now time.Time) int {
	fresh := 0
	for fresh < len(a.asked) && now.Sub(a.asked[fresh]) >= paceWindow+paceReserve {
		fresh++
	}
	a.asked = a.asked[fresh:]
	return len(a.asked)
}

func (a *Agent) countLocked(now time.Time) {
	a.calls++
	a.asked = append(a.asked, now)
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
	a.countLocked(now)
	a.mu.Unlock()

	v, err := a.call(ctx, in, answerTokens)
	if errors.Is(err, errUnusableAnswer) {
		a.mu.Lock()
		a.countLocked(a.now())
		a.mu.Unlock()
		v, err = a.call(ctx, in, answerTokensMax)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.lastError = err.Error()
		if !errors.Is(err, errUnusableAnswer) {
			a.pauseLocked(a.now(), err)
		}
		return Verdict{}, err
	}
	a.lastError = ""
	return v, nil
}

func (a *Agent) pauseLocked(now time.Time, err error) {
	var refusal *agentRefusal
	if !errors.As(err, &refusal) {
		a.pausedTil = now.Add(time.Minute)
		return
	}
	if !refusal.paced() {
		a.pausedTil = now.Add(max(refusal.retry, backoffFor(refusal.status)))
		return
	}
	a.pausedTil = now.Add(refusal.retry + paceReserve)
	a.perMinute = max(a.recentLocked(now)-1, 1)
}

var retryAfterText = regexp.MustCompile(`(?i)(?:retry|try again) (?:after|in) (\d+(?:\.\d+)?) ?s`)

func retryAfter(header, text string) time.Duration {
	for _, value := range []string{strings.TrimSpace(header), firstGroup(retryAfterText, text)} {
		if sec, err := strconv.ParseFloat(value, 64); err == nil && sec > 0 {
			return time.Duration(sec * float64(time.Second))
		}
	}
	return 0
}

func firstGroup(re *regexp.Regexp, text string) string {
	if m := re.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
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

Полезное (useful=true) — всё, что не отдых: работа, программирование, чат с ИИ-агентом над проектом (Claude Code, Cursor, Copilot), учёба, чтение профессиональных, образовательных и научно-популярных материалов (Medium, Хабр, документация, arXiv), образовательные и научно-популярные видео (лекции, туториалы, курсы, доклады, разборы), английский, тренировка слепой печати, поиск работы, почта, созвоны и встречи, переписка в мессенджерах и чтение каналов в Telegram.
Отдых (useful=false) — только очевидный отдых: развлекательные видео и стримы, шортсы, рилсы и TikTok, мемы, игры, соцсети ради развлечения, музыкальные клипы, покупки, новостные сайты.
YouTube и подобные — смотри на содержание видео: обучающее и научно-популярное — полезно, развлекательное — отдых.
Системное (category="system", useful=false) — служебные окна, по которым нельзя сказать, чем занят человек: настройки Windows и питания, рабочий стол и обои, драйверы, мониторинг железа, диспетчер задач, проводник, установщики, VPN, пустое или не загрузившееся окно. Это ни польза, ни отдых.

Дерево запланированных активностей и задач пользователя (id | путь):
%s

Правила выбора узла:
- Ищи в дереве узел, к которому занятие относится по смыслу (есть что-то близкое в задачах). Например, работа с ИИ-агентом над пет-проектами относится к узлу про ИИ, если он есть.
- Если близкого узла нет, node_id оставь пустым, а в new_activity дай короткое русское название вида занятия (не сайта и не файла), например «Почта», «Переписка», «Научпоп», «Созвон». Такое занятие полезно, но вне плана.
- Узлы о том, что делают не за ноутбуком (тренировка, еда, дорога, сон, уборка), не выбирай никогда: видео или статья о таком занятии — это обучающий или научно-популярный материал, а не само занятие.
- Не подгоняй занятие под узел: если по окну непонятно, что это за занятие, ставь category="other", оставь node_id пустым и назови занятие в new_activity.
- Для отдыха и системных окон node_id и new_activity оставь пустыми.

Поля ответа:
{"useful": bool, "category": одно из [programming, ai_projects, study, education_video, popular_science, reading, job_search, english, typing, work, mail, call, messaging, news, games, entertainment_video, social, shopping, system, other], "node_id": "id узла или пустая строка", "new_activity": "", "reading": bool — на экране длинный текст, который читают, "media": bool — основное содержимое окна сейчас видео, "summary": "до 8 слов по-русски, что происходит", "topic": "тема и подтема по смыслу через « / », например «Спортивная медицина / Реабилитация плеча» или «Go / Конкурентность»", "detail": "что конкретно происходит: действие, площадка и точное название материала, задачи или собеседника, например «Просмотр на YouTube полезного видео: Реабилитация после травмы плеча»"}`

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
	Reasoning      map[string]string `json:"reasoning,omitempty"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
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
	Reading     bool   `json:"reading"`
	Media       bool   `json:"media"`
	Summary     string `json:"summary"`
	Topic       string `json:"topic"`
	Detail      string `json:"detail"`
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

func (a *Agent) call(ctx context.Context, in Input, maxTokens int) (Verdict, error) {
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
		MaxTokens:      maxTokens,
		Reasoning:      map[string]string{"effort": "low"},
		ResponseFormat: map[string]string{"type": "json_object"},
	})
	if err != nil {
		return Verdict{}, fmt.Errorf("encode agent request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.URL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Verdict{}, fmt.Errorf("build agent request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.Key)
	req.Header.Set("X-Title", "pomodoro activity agent")
	resp, err := a.http.Do(req)
	if err != nil {
		return Verdict{}, fmt.Errorf("agent request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Verdict{}, fmt.Errorf("read agent response: %w", err)
	}
	var out chatResponse
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return Verdict{}, &agentRefusal{
			status: resp.StatusCode,
			retry:  retryAfter(resp.Header.Get("Retry-After"), msg),
			text:   truncate(msg, 160),
		}
	}
	if len(out.Choices) == 0 {
		return Verdict{}, errors.New("agent returned no choices")
	}
	v, err := parseAnswer(out.Choices[0].Message.Content)
	if err != nil {
		err = fmt.Errorf("%w (finish_reason %q)", err, out.Choices[0].FinishReason)
	}
	return v, err
}

func parseAnswer(content string) (Verdict, error) {
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return Verdict{}, fmt.Errorf("%w: %s", errUnusableAnswer, truncate(content, 120))
	}
	var ans agentAnswer
	if err := json.Unmarshal([]byte(content[start:end+1]), &ans); err != nil {
		return Verdict{}, fmt.Errorf("%w: %v", errUnusableAnswer, err)
	}
	v := Verdict{
		Kind:        models.ActivityRest,
		Category:    strings.TrimSpace(ans.Category),
		NodeID:      strings.TrimSpace(ans.NodeID),
		NewActivity: strings.TrimSpace(ans.NewActivity),
		Reading:     ans.Reading,
		Media:       ans.Media,
		Summary:     truncate(strings.TrimSpace(ans.Summary), 120),
		Topic:       truncate(strings.TrimSpace(ans.Topic), 120),
		Detail:      truncate(strings.TrimSpace(ans.Detail), 200),
		Detector:    DetectorAgent,
	}
	if v.Category == "" {
		v.Category = CategoryOther
	}
	switch {
	case v.Category == CategorySystem:
		v.Kind = models.ActivityUnknown
		v.NodeID, v.NewActivity, v.Topic = "", "", ""
	case ans.Useful:
		v.Kind = models.ActivityUseful
	case v.Category == CategoryOther:
		v.Kind = models.ActivityUnknown
		v.NodeID, v.NewActivity = "", ""
	default:
		v.NodeID, v.NewActivity = "", ""
	}
	v.NewActivity = truncate(v.NewActivity, 60)
	return v, nil
}
