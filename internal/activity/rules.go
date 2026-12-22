package activity

import (
	"strings"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

var remoteApps = map[string]bool{
	"msrdc": true, "mstsc": true, "msrdcw": true, "windows365": true, "windowsapp": true,
}

var protectedApps = map[string]bool{
	"moonlight": true, "rustdesk": true, "anydesk": true, "teamviewer": true, "vmconnect": true,
}

var remoteClasses = map[string]bool{
	"TscShellContainerClass": true, "RAIL_WINDOW": true,
}

func IsRemoteClient(app, class string) bool {
	return remoteApps[app] || remoteClasses[class]
}

func IsProtected(app string) bool {
	return protectedApps[app]
}

var ownApps = map[string]bool{"pomodoro": true, "pomodoro-new": true, "tasks-desktop": true}

func IsOwnApp(app string) bool {
	return ownApps[app]
}

var utilityApps = map[string]bool{
	"explorer": true, "systemsettings": true, "taskmgr": true, "control": true, "mmc": true, "regedit": true,
	"msiexec": true, "powermode": true, "throttlestop": true, "hwinfo64": true, "hwinfo": true, "cpuz": true,
	"cpuz_x64": true, "gpu-z": true, "msiafterburner": true, "nvcplui": true, "searchhost": true,
	"startmenuexperiencehost": true, "shellexperiencehost": true, "searchapp": true, "lockapp": true,
	frameHost: true, "textinputhost": true, "widgets": true, "widgetboard": true, "sihost": true, "dwm": true,
	"shellhost": true, "consent": true, "credentialuibroker": true, "securityhealthhost": true, "securityhealthsystray": true,
	"snippingtool": true, "screenclippinghost": true, "perfmon": true, "resmon": true, "winver": true, "dxdiag": true,
	"rundll32": true, "dllhost": true, "werfault": true, "useroobebroker": true, "pickerhost": true, "openwith": true,
	"adguard": true, "adguardvpn": true, "tailscale-ipn": true, "nvidia app": true, "nvidia overlay": true,
}

const frameHost = "applicationframehost"

var utilityFamilies = []string{"lively", "powertoys", "logioptionsplus", "steelseries", "razer"}

func IsUtility(app string) bool {
	if utilityApps[app] {
		return true
	}
	for _, family := range utilityFamilies {
		if strings.HasPrefix(app, family) {
			return true
		}
	}
	return false
}

var devApps = map[string]bool{
	"code": true, "code - insiders": true, "cursor": true, "windsurf": true, "zed": true,
	"idea64": true, "goland64": true, "pycharm64": true, "webstorm64": true, "rider64": true, "clion64": true,
	"studio64": true, "devenv": true, "sublime_text": true, "notepad++": true, "nvim-qt": true,
	"windowsterminal": true, "wt": true, "powershell": true, "pwsh": true, "cmd": true, "mintty": true,
	"alacritty": true, "wezterm-gui": true, "claude": true, "postman": true, "dbeaver": true,
	"docker desktop": true, "githubdesktop": true,
}

var readingApps = map[string]bool{
	"obsidian": true, "notion": true, "winword": true, "excel": true, "powerpnt": true, "onenote": true,
	"acrord32": true, "acrobat": true, "sumatrapdf": true, "foxitpdfreader": true, "anki": true,
}

var studyApps = map[string]bool{"study-app": true}

var browserApps = map[string]bool{
	"chrome": true, "msedge": true, "firefox": true, "opera": true, "brave": true, "browser": true,
	"vivaldi": true, "arc": true, "yandex": true,
}

var gameApps = map[string]bool{
	"steam": true, "epicgameslauncher": true, "battle.net": true, "riotclientservices": true,
	"leagueclient": true, "robloxplayerbeta": true, "minecraft": true, "javaw": true, "gog galaxy": true,
}

var mediaApps = map[string]bool{
	"vlc": true, "mpc-hc64": true, "mpc-be64": true, "potplayermini64": true, "spotify": true,
	"music.ui": true, "video.ui": true, "netflix": true,
}

var messagingApps = map[string]bool{
	"telegram": true, "whatsapp": true, "discord": true, "viber": true, "slack": true, "ms-teams": true,
	"teams": true, "zoom": true,
}

var mailApps = map[string]bool{
	"outlook": true, "olk": true, "thunderbird": true, "hxoutlook": true, "mailspring": true, "mailclient": true, "betterbird": true,
}

var aiAgentApps = map[string]bool{
	"claude": true, "codex": true, "aider": true, "gemini": true, "opencode": true, "cursor-agent": true, "goose": true,
}

var aiMarkers = []string{"claude", "chatgpt", "openrouter", "copilot", "anthropic", "gemini", "perplexity"}

var devMarkers = []string{
	"github", "gitlab", "stack overflow", "stackoverflow", "pkg.go.dev", "go.dev", "documentation",
	"документация", "docs", "habr", "хабр", "medium", "dev.to", "leetcode", "kaggle", "arxiv", "localhost",
}

var studyMarkers = []string{"coursera", "stepik", "udemy", "skillbox", "яндекс практикум", "practicum", "wikipedia", "википедия"}

var jobMarkers = []string{"hh.ru", "headhunter", "хедхантер", "linkedin", "ваканси", "резюме", "getmatch", "habr career", "хабр карьера"}

var mailMarkers = []string{"gmail", "входящие", "inbox", "почта", "mail.ru", "outlook", "proton mail", "protonmail"}

var chatMarkers = []string{"telegram", "whatsapp", "discord", "slack", "mattermost"}

var englishMarkers = []string{"duolingo", "puzzle-english", "puzzle english", "lingualeo", "cambridge dictionary", "английск", "english"}

var typingMarkers = []string{"monkeytype", "keybr", "ratatype", "10fastfingers", "клавогонк", "соло на клавиатуре", "слепая печать", "typing"}

var educationMarkers = []string{
	"урок", "лекци", "курс", "tutorial", "lecture", "course", "how to", "разбор", "обучени", "programming",
	"программирован", "golang", " go ", "python", "javascript", "typescript", "kubernetes", "docker", "english",
	"английск", "interview", "собеседован", "system design", "алгоритм", "algorithm", "конференци", "conference",
	"доклад", "talk", "explained", "объяснени", "lesson", "learn",
}

var scienceMarkers = []string{"научпоп", "научно-популяр", "popular science", "документальн", "documentary", "postnauka", "постнаука"}

var newsMarkers = []string{
	"news", "новост", "lenta", "лента.ру", "рбк", "rbc", "риа", "ria.ru", "meduza", "медуза", "тасс", "tass",
	"bbc", "cnn", "reuters", "tengrinews", "коммерсант", "kommersant", "дзен", "dzen", "interfax", "интерфакс",
}

var socialMarkers = []string{
	"вконтакте", "vk.com", " vk", "instagram", "facebook", "twitter", "/ x", "reddit", "tiktok", "pikabu", "пикабу",
	"twitch", "9gag", "joyreactor", "одноклассники", "threads",
}

var shoppingMarkers = []string{"ozon", "озон", "wildberries", "aliexpress", "kaspi", "маркет", "market", "avito", "авито"}

var gameMarkers = []string{"steam", "игра онлайн", "play online", "chess.com", "lichess"}

type Rules struct{}

func (Rules) Classify(in Input) Verdict {
	w := in.Window
	title := " " + strings.ToLower(w.Title) + " "
	app := w.App
	v := Verdict{Kind: models.ActivityUnknown, Category: CategoryOther, Detector: DetectorRules}
	switch {
	case IsRemoteClient(app, w.Class):
		v.Kind, v.Category = models.ActivityRemote, CategoryWork
	case IsUtility(app):
		v.Category = CategorySystem
	case gameApps[app] || strings.Contains(strings.ToLower(w.Path), `\steamapps\`):
		v.Kind, v.Category = models.ActivityRest, CategoryGames
	case devApps[app]:
		v.Kind, v.Category = models.ActivityUseful, CategoryProgramming
		if hasAny(title, aiMarkers) || aiAgentApps[app] || w.AIAgent != "" {
			v.Category = CategoryAI
		}
	case readingApps[app]:
		v.Kind, v.Category, v.Reading = models.ActivityUseful, CategoryReading, true
	case studyApps[app]:
		v.Kind, v.Category, v.Reading = models.ActivityUseful, CategoryStudy, true
	case mediaApps[app]:
		classifyVideo(&v, title)
	case mailApps[app]:
		v.Kind, v.Category, v.Reading = models.ActivityUseful, CategoryMail, true
	case messagingApps[app]:
		v.Kind, v.Category = models.ActivityUseful, CategoryMessaging
	case browserApps[app]:
		classifyPage(&v, title)
	}
	if v.Kind == models.ActivityUseful {
		matchCategory(&v, in.Nodes, title)
	}
	v.Summary = summaryFor(v.Category)
	v.Detail = ruleDetail(w, v)
	return v
}

func classifyVideo(v *Verdict, title string) {
	v.Media = true
	switch {
	case hasAny(title, educationMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryEducation
	case hasAny(title, scienceMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryScience
	default:
		v.Kind, v.Category, v.guess = models.ActivityRest, CategoryVideo, true
	}
}

func classifyPage(v *Verdict, title string) {
	switch {
	case strings.Contains(title, "youtube") || strings.Contains(title, "vk видео") || strings.Contains(title, "rutube"):
		classifyVideo(v, title)
	case hasAny(title, mailMarkers):
		v.Kind, v.Category, v.Reading = models.ActivityUseful, CategoryMail, true
	case hasAny(title, chatMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryMessaging
	case hasAny(title, typingMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryTyping
	case hasAny(title, englishMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryEnglish
	case hasAny(title, jobMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryJobSearch
	case hasAny(title, aiMarkers):
		v.Kind, v.Category = models.ActivityUseful, CategoryAI
	case hasAny(title, devMarkers):
		v.Kind, v.Category, v.Reading = models.ActivityUseful, CategoryReading, true
	case hasAny(title, studyMarkers):
		v.Kind, v.Category, v.Reading = models.ActivityUseful, CategoryStudy, true
	case hasAny(title, newsMarkers):
		v.Kind, v.Category, v.Reading = models.ActivityRest, CategoryNews, true
	case hasAny(title, socialMarkers):
		v.Kind, v.Category = models.ActivityRest, CategorySocial
	case hasAny(title, shoppingMarkers):
		v.Kind, v.Category = models.ActivityRest, CategoryShopping
	case hasAny(title, gameMarkers):
		v.Kind, v.Category = models.ActivityRest, CategoryGames
	}
}

var categoryNodeHints = map[string][]string{
	CategoryAI:          {"ии", "ai", "пет", "проект"},
	CategoryProgramming: {"ии", "ai", "пет", "проект", "программ", "разработ"},
	CategoryJobSearch:   {"поиск работы", "ваканс", "резюме", "собеседован"},
	CategoryEnglish:     {"англ", "english"},
	CategoryTyping:      {"печат", "typing"},
	CategoryWork:        {"работа"},
}

var categoryNewActivity = map[string]string{
	CategoryEducation:   "Обучение",
	CategoryStudy:       "Обучение",
	CategoryReading:     "Чтение статей и документации",
	CategoryProgramming: "Программирование",
	CategoryAI:          "Работа над пет-проектами с ИИ",
	CategoryJobSearch:   "Поиск работы",
	CategoryEnglish:     "Английский",
	CategoryTyping:      "Слепая печать",
	CategoryMail:        "Почта",
	CategoryMessaging:   "Переписка",
	CategoryCall:        "Созвон",
	CategoryScience:     "Научпоп",
}

var wordMatchedCategories = map[string]bool{CategoryEducation: true, CategoryReading: true, CategoryStudy: true}

func matchCategory(v *Verdict, nodes []Node, title string) {
	if wordMatchedCategories[v.Category] {
		if n, ok := bestByWords(nodes, title, 2); ok {
			v.NodeID = n.ID
			return
		}
	}
	if n, ok := hintedNode(nodes, v.Category); ok {
		v.NodeID = n.ID
		return
	}
	if name, ok := categoryNewActivity[v.Category]; ok {
		v.NewActivity = name
	}
}

func hintedNode(nodes []Node, category string) (Node, bool) {
	hints := categoryNodeHints[category]
	for _, hint := range hints {
		for _, n := range nodes {
			if normalize(n.Name) == hint {
				return n, true
			}
		}
	}
	for _, hint := range hints {
		for _, n := range nodes {
			if strings.Contains(" "+normalize(n.Name)+" ", " "+hint) {
				return n, true
			}
		}
	}
	return Node{}, false
}

func fitsCategory(n Node, category string) bool {
	hints := categoryNodeHints[category]
	if len(hints) == 0 {
		return true
	}
	path := n.Path
	if path == "" {
		path = n.Name
	}
	path = " " + normalize(path) + " "
	for _, hint := range hints {
		if strings.Contains(path, " "+hint) {
			return true
		}
	}
	return false
}

func (v *Verdict) alignWithCategory(nodes []Node) {
	if v.Kind != models.ActivityUseful || len(categoryNodeHints[v.Category]) == 0 {
		return
	}
	if n, ok := findNode(nodes, v.NodeID); ok && fitsCategory(n, v.Category) {
		return
	}
	if n, ok := hintedNode(nodes, v.Category); ok {
		v.NodeID, v.NewActivity = n.ID, ""
		return
	}
	v.NodeID = ""
	if v.NewActivity == "" {
		v.NewActivity = categoryNewActivity[v.Category]
	}
}

var stopWords = map[string]bool{
	"google": true, "chrome": true, "microsoft": true, "edge": true, "visual": true, "studio": true, "code": true,
	"youtube": true, "mozilla": true, "firefox": true, "работа": true, "работы": true, "other": true, "другое": true, "новая": true,
	"вкладка": true, "главная": true,
}

func stems(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(normalize(s)) {
		r := []rune(w)
		if len(r) < 4 || stopWords[w] {
			continue
		}
		if len(r) > 6 {
			r = r[:6]
		}
		out[string(r)] = true
	}
	return out
}

func bestByWords(nodes []Node, title string, minScore int) (Node, bool) {
	ts := stems(title)
	if len(ts) == 0 {
		return Node{}, false
	}
	best, bestScore := Node{}, 0
	for _, n := range nodes {
		score := 0
		for s := range stems(n.Name) {
			if ts[s] {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = n, score
		}
	}
	return best, bestScore >= minScore
}

func hasAny(text string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

var categorySummary = map[string]string{
	CategoryProgramming: "программирование",
	CategoryAI:          "работа с ИИ-агентом над проектом",
	CategoryStudy:       "учёба",
	CategoryEducation:   "образовательное видео",
	CategoryReading:     "чтение статей и документации",
	CategoryJobSearch:   "поиск работы",
	CategoryEnglish:     "английский",
	CategoryTyping:      "тренировка слепой печати",
	CategoryWork:        "работа на удалённом рабочем столе",
	CategoryNews:        "новости",
	CategoryGames:       "игра",
	CategoryVideo:       "развлекательное видео",
	CategorySocial:      "соцсети",
	CategoryShopping:    "покупки",
	CategoryMessaging:   "переписка",
	CategoryMail:        "почта",
	CategoryCall:        "созвон",
	CategoryScience:     "научно-популярный контент",
	CategorySystem:      "система",
	CategoryOther:       "не определено",
}

func summaryFor(category string) string {
	if s, ok := categorySummary[category]; ok {
		return s
	}
	return category
}
