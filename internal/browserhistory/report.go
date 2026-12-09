package browserhistory

import (
	"sort"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const youTubeRepeatWindow = 10 * time.Minute

type Report struct {
	Visits   []VisitEntry   `json:"visits"`
	YouTube  []YouTubeEntry `json:"youtube"`
	ByDomain []DomainTotal  `json:"by_domain"`
}

type VisitEntry struct {
	Time            string `json:"time"`
	URL             string `json:"url"`
	Title           string `json:"title"`
	Domain          string `json:"domain"`
	Origin          string `json:"origin"`
	OriginDevice    string `json:"origin_device"`
	DurationSeconds int    `json:"duration_seconds"`
	Browser         string `json:"browser"`
	DeviceID        string `json:"device_id"`
}

type YouTubeEntry struct {
	Time         string `json:"time"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	Origin       string `json:"origin"`
	OriginDevice string `json:"origin_device"`
}

type DomainTotal struct {
	Domain  string `json:"domain"`
	Visits  int    `json:"visits"`
	Seconds int    `json:"seconds"`
}

func EmptyReport() Report {
	return Report{Visits: []VisitEntry{}, YouTube: []YouTubeEntry{}, ByDomain: []DomainTotal{}}
}

func BuildReport(visits []models.BrowserVisit, loc *time.Location) Report {
	if loc == nil {
		loc = time.Local
	}
	r := EmptyReport()
	ordered := append([]models.BrowserVisit(nil), visits...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].VisitedAt.Before(ordered[j].VisitedAt) })
	domains := map[string]*DomainTotal{}
	var lastVideo string
	var lastVideoAt time.Time
	for _, v := range ordered {
		at := v.VisitedAt.In(loc).Format(time.RFC3339)
		r.Visits = append(r.Visits, VisitEntry{
			Time: at, URL: v.URL, Title: v.Title, Domain: v.Domain, Origin: v.Origin, OriginDevice: v.OriginDevice,
			DurationSeconds: v.DurationSeconds, Browser: v.Browser, DeviceID: v.DeviceID,
		})
		if v.Domain != "" {
			if domains[v.Domain] == nil {
				domains[v.Domain] = &DomainTotal{Domain: v.Domain}
			}
			domains[v.Domain].Visits++
			domains[v.Domain].Seconds += v.DurationSeconds
		}
		video, ok := YouTubeVideoID(v.URL)
		if !ok {
			continue
		}
		repeated := video == lastVideo && v.VisitedAt.Sub(lastVideoAt) < youTubeRepeatWindow
		lastVideo, lastVideoAt = video, v.VisitedAt
		if repeated {
			continue
		}
		r.YouTube = append(r.YouTube, YouTubeEntry{
			Time: at, Title: CleanYouTubeTitle(v.Title), URL: v.URL, Origin: v.Origin, OriginDevice: v.OriginDevice,
		})
	}
	for _, d := range domains {
		r.ByDomain = append(r.ByDomain, *d)
	}
	sort.Slice(r.ByDomain, func(i, j int) bool {
		a, b := r.ByDomain[i], r.ByDomain[j]
		if a.Seconds != b.Seconds {
			return a.Seconds > b.Seconds
		}
		if a.Visits != b.Visits {
			return a.Visits > b.Visits
		}
		return a.Domain < b.Domain
	})
	return r
}
