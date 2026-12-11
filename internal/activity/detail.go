package activity

import (
	"strings"
	"unicode"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	remoteDetail = "Работа на удалённом рабочем столе"
	detailLimit  = 200
)

var titleSuffixes = map[string]bool{
	"google chrome": true, "microsoft edge": true, "mozilla firefox": true, "firefox": true, "opera": true,
	"brave": true, "vivaldi": true, "arc": true, "яндекс браузер": true, "yandex browser": true, "yandex": true,
	"youtube": true, "rutube": true, "vk видео": true, "personal": true, "личный": true, "работа": true,
	"visual studio code": true, "cursor": true, "telegram": true,
}

var videoSites = []struct{ marker, name string }{
	{"youtube", "YouTube"}, {"rutube", "Rutube"}, {"vk видео", "VK Видео"}, {"twitch", "Twitch"},
}

func cleanTitle(title string) string {
	s := stableTitle(title)
	for {
		cut := -1
		width := 0
		for _, sep := range []string{" - ", " — ", " – ", " | "} {
			if i := strings.LastIndex(s, sep); i > cut {
				cut, width = i, len(sep)
			}
		}
		if cut <= 0 || !titleSuffixes[strings.ToLower(strings.TrimSpace(s[cut+width:]))] {
			break
		}
		s = strings.TrimSpace(s[:cut])
	}
	if titleSuffixes[strings.ToLower(s)] {
		return ""
	}
	return s
}

func videoSite(title string) string {
	low := strings.ToLower(title)
	for _, v := range videoSites {
		if strings.Contains(low, v.marker) {
			return v.name
		}
	}
	return ""
}

func ruleDetail(w Window, v Verdict) string {
	if v.Kind == models.ActivityRemote {
		return remoteDetail
	}
	label := summaryFor(v.Category)
	if site := videoSite(w.Title); site != "" && browserApps[w.App] {
		label = "просмотр на " + site
		if v.Kind == models.ActivityUseful {
			label += " полезного видео"
		}
	}
	title := cleanTitle(w.Title)
	if title == "" {
		return capitalize(label)
	}
	return truncate(capitalize(label)+": "+title, detailLimit)
}

func callDetail(app string, remote bool) string {
	if remote {
		return "Созвон на удалённом рабочем столе"
	}
	if name := callAppNames[app]; name != "" {
		return "Созвон в " + name
	}
	if browserApps[app] {
		return "Созвон в браузере"
	}
	return "Созвон"
}

var callAppNames = map[string]string{
	"ms-teams": "Teams", "teams": "Teams", "msteamsvdi": "Teams", "msrdcwebrtcsvc": "Teams", "zoom": "Zoom", "telegram": "Telegram", "discord": "Discord",
	"slack": "Slack", "skype": "Skype", "whatsapp": "WhatsApp", "viber": "Viber", "webex": "Webex",
	"ciscocollabhost": "Webex", "atmgr": "Webex", "telemost": "Телемосте", "element": "Element",
	"mattermost": "Mattermost", "signal": "Signal",
}

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
