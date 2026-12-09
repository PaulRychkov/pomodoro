package browserhistory

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

var droppedHostPrefixes = []string{"www.", "m."}

var youTubeCounterPrefix = regexp.MustCompile(`^\(\d[\d\s\x{00A0}\x{202F}]*\)\s*`)

func Normalize(v models.BrowserVisit) (models.BrowserVisit, bool) {
	v.URL = cleanText(v.URL)
	if !isWebURL(v.URL) || v.VisitedAt.IsZero() {
		return models.BrowserVisit{}, false
	}
	v.VisitedAt = v.VisitedAt.UTC().Truncate(time.Microsecond)
	v.URLHash = HashURL(v.URL)
	v.Title = cleanText(v.Title)
	v.Domain = DomainOf(v.URL)
	v.OriginDevice = cleanText(v.OriginDevice)
	v.Origin = models.BrowserVisitLocal
	if v.OriginDevice != "" {
		v.Origin = models.BrowserVisitSynced
	}
	if v.DurationSeconds < 0 {
		v.DurationSeconds = 0
	}
	return v, true
}

func HashURL(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return hex.EncodeToString(sum[:])
}

func DomainOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, prefix := range droppedHostPrefixes {
		rest, found := strings.CutPrefix(host, prefix)
		if found && strings.Contains(rest, ".") {
			host = rest
		}
	}
	return host
}

func YouTubeVideoID(rawURL string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	var id string
	switch {
	case host == "youtu.be" || host == "www.youtu.be":
		id = firstPathSegment(u.Path)
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com"):
		switch {
		case strings.TrimSuffix(u.Path, "/") == "/watch":
			id = u.Query().Get("v")
		case strings.HasPrefix(u.Path, "/shorts/"):
			id = firstPathSegment(strings.TrimPrefix(u.Path, "/shorts/"))
		}
	}
	id = strings.TrimSpace(id)
	return id, id != ""
}

func CleanYouTubeTitle(title string) string {
	cleaned := youTubeCounterPrefix.ReplaceAllString(strings.TrimSpace(title), "")
	cleaned = strings.TrimSpace(strings.TrimSuffix(cleaned, "- YouTube"))
	if strings.EqualFold(cleaned, "YouTube") {
		return ""
	}
	return cleaned
}

func firstPathSegment(path string) string {
	path = strings.TrimPrefix(path, "/")
	if i := strings.IndexByte(path, '/'); i >= 0 {
		path = path[:i]
	}
	return path
}

func isWebURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

func cleanText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", ""))
}
