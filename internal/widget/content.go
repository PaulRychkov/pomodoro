package widget

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
)

const (
	MaxParts       = 6
	MaxTodayParts  = 4
	maxLiveSeconds = 60
	slimSector     = 0.002
)

var (
	usefulShades = []color.NRGBA{rgb(0x007D9C), rgb(0x5DC9E2), rgb(0x005B73), rgb(0xA8E0EF), rgb(0x0096BD), rgb(0x7FD0E5)}
	otherShade   = rgb(0xDCF2F8)

	restNames = map[string]string{
		activity.CategoryNews:      "Новости",
		activity.CategoryGames:     "Игры",
		activity.CategoryVideo:     "Видео",
		activity.CategorySocial:    "Соцсети",
		activity.CategoryShopping:  "Покупки",
		activity.CategoryMessaging: "Переписка",
	}
)

type Part struct {
	Name    string
	Seconds int
	Shade   color.NRGBA
}

type Breakdown struct {
	Total int
	Parts []Part
}

type Sector struct {
	Shade    color.NRGBA
	From, To float64
}

func usefulKind(kind string) bool {
	return kind == models.ActivityUseful || kind == models.ActivityRemote
}

func WithLive(list []activity.ActivityTotal, live activity.Status, since time.Duration) []activity.ActivityTotal {
	extra := min(maxLiveSeconds, int(since/time.Second))
	if !live.Tracking || !usefulKind(live.Kind) || live.Activity == "" || extra <= 0 {
		return list
	}
	out := append([]activity.ActivityTotal(nil), list...)
	for i := range out {
		if out[i].Activity == live.Activity && usefulKind(out[i].Kind) {
			out[i].Seconds += extra
			return out
		}
	}
	return append(out, activity.ActivityTotal{Activity: live.Activity, Kind: live.Kind, Category: live.Category, Seconds: extra})
}

func UsefulParts(list []activity.ActivityTotal, limit int) Breakdown {
	byName := map[string]int{}
	total := 0
	for _, a := range list {
		if !usefulKind(a.Kind) || a.Seconds <= 0 {
			continue
		}
		name := a.Activity
		if name == "" {
			name = "Полезное"
		}
		byName[name] += a.Seconds
		total += a.Seconds
	}
	parts := make([]Part, 0, len(byName))
	for name, seconds := range byName {
		parts = append(parts, Part{Name: name, Seconds: seconds})
	}
	sort.Slice(parts, func(i, j int) bool {
		if parts[i].Seconds != parts[j].Seconds {
			return parts[i].Seconds > parts[j].Seconds
		}
		return parts[i].Name < parts[j].Name
	})
	if len(parts) > limit {
		rest := parts[limit-1:]
		other := Part{Name: fmt.Sprintf("Другое (%d)", len(rest)), Shade: otherShade}
		for _, p := range rest {
			other.Seconds += p.Seconds
		}
		parts = append(parts[:limit-1:limit-1], other)
	}
	for i := range parts {
		if parts[i].Shade == (color.NRGBA{}) {
			parts[i].Shade = usefulShades[i%len(usefulShades)]
		}
	}
	return Breakdown{Total: total, Parts: parts}
}

func SpentSectors(parts []Part, plannedSeconds int, remaining float64) []Sector {
	passed := 1 - clamp01(remaining)
	want := 0.0
	for _, p := range parts {
		want += float64(p.Seconds)
	}
	if plannedSeconds <= 0 || passed <= 0 || want <= 0 {
		return nil
	}
	want /= float64(plannedSeconds)
	squeeze := 1.0
	if want > passed {
		squeeze = passed / want
	}
	var out []Sector
	to := 1.0
	for _, p := range parts {
		span := float64(p.Seconds) / float64(plannedSeconds) * squeeze
		if span > slimSector {
			out = append(out, Sector{Shade: p.Shade, From: to - span, To: to})
		}
		to -= span
	}
	return out
}

func Spent(seconds int) string {
	switch {
	case seconds <= 0:
		return "0 мин"
	case seconds < 60:
		return "<1 мин"
	}
	m := int(math.Round(float64(seconds) / 60))
	if m < 60 {
		return fmt.Sprintf("%d мин", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d ч", m/60)
	}
	return fmt.Sprintf("%d ч %d мин", m/60, m%60)
}

func Countdown(seconds int) string {
	seconds = max(0, seconds)
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func Elapsed(d time.Duration) string {
	s := max(0, int(d/time.Second))
	if h := s / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func RestName(st activity.Status) string {
	if st.Kind == models.ActivityUnplanned {
		if st.Activity != "" {
			return st.Activity
		}
		return "Вне плана"
	}
	if name, ok := restNames[st.Category]; ok {
		return name
	}
	return "Отдых"
}

func AdviceLine(a *plan.Advice, phase engine.Phase) string {
	if a == nil {
		return ""
	}
	title := a.Title
	if title == "" {
		title = "свободный помидор"
	}
	switch {
	case phase == engine.PhaseFocus && a.Matches && a.Next != "":
		return "По плану · дальше: " + a.Next
	case phase == engine.PhaseFocus && a.Matches:
		return "По плану"
	case phase == engine.PhaseShortBreak || phase == engine.PhaseLongBreak:
		return "После перерыва: " + title
	}
	return "По плану сейчас: " + title
}

func Topic(st engine.State) string {
	if st.Task != nil {
		if title := strings.TrimSpace(st.Task.TitleSnapshot); title != "" {
			return title
		}
		return st.Task.ExternalID
	}
	if st.Label != nil {
		return strings.TrimSpace(*st.Label)
	}
	return ""
}

func clamp01(v float64) float64 { return max(0, min(1, v)) }

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xFF}
}

func alpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(math.Round(255 * clamp01(a)))
	return c
}
