package activity

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type AudioSession struct {
	PID     uint32
	App     string
	Capture bool
	Active  bool
	Peak    float32
}

const (
	micHold         = 15 * time.Second
	voiceHold       = 90 * time.Second
	voiceWindow     = 6 * time.Second
	voiceMinSpan    = 4 * time.Second
	voiceFloor      = 0.01
	voiceQuietRatio = 0.2
	voiceLoudRatio  = 0.5
	voiceMinPause   = 200 * time.Millisecond
	voicePauses     = 3
	voiceQuietShare = 0.1
	voiceQuietMax   = 0.85
	voiceLoudShare  = 0.2
)

var callApps = map[string]bool{
	"msrdc": true, "mstsc": true, "msrdcw": true, "windows365": true, "windowsapp": true, "msteamsvdi": true,
	"msrdcwebrtcsvc": true, "ms-teams": true, "teams": true, "zoom": true, "telegram": true, "discord": true, "slack": true,
	"skype": true, "whatsapp": true, "viber": true, "webex": true, "ciscocollabhost": true, "atmgr": true,
	"telemost": true, "element": true, "mattermost": true, "signal": true,
}

var micIgnored = map[string]bool{
	"audiodg": true, "voicemeeter": true, "voicemeeterpro": true, "voicemeeter8": true, "voicemeeter8x64": true,
	"voicemeeterpro_x64": true, "nvidia broadcast": true, "nvbroadcast": true,
}

func IsCallApp(app string) bool {
	return callApps[app]
}

var meetingMarkers = []string{
	"meet", "zoom", "teams", "телемост", "telemost", "jitsi", "созвон", "звонок", "видеозвон", "call", "webex", "толк",
}

func withCall(lastInput time.Time, s Sample, now time.Time) time.Time {
	presence := s.CallSeen
	if s.Call != "" {
		presence = now
	}
	if presence.After(lastInput) && !presence.After(now) {
		return presence
	}
	return lastInput
}

func callVerdict(v Verdict, s Sample) Verdict {
	if s.Call == "" {
		return v
	}
	switch {
	case s.Remote:
		v.Detail = callDetail(s.Call, IsRemoteClient(s.Call, ""))
	case s.Window.App == s.Call && (!browserApps[s.Call] || hasAny(strings.ToLower(s.Window.Title), meetingMarkers)):
		v.Detail = callDetail(s.Call, false)
		if v.Kind != models.ActivityUseful || v.Binding() == nil {
			v.Kind, v.Activity, v.NodeID, v.binding = models.ActivityUnplanned, categoryNewActivity[CategoryCall], "", nil
		}
	default:
		return v
	}
	v.Category, v.Summary = CategoryCall, summaryFor(CategoryCall)
	return v
}

type voiceFrame struct {
	at   time.Time
	peak float32
}

type voiceTrack struct {
	app    string
	frames []voiceFrame
	last   time.Time
}

type CallDetector struct {
	mu        sync.Mutex
	own       uint32
	tracks    map[uint32]*voiceTrack
	micApp    string
	micSeen   time.Time
	voiceApp  string
	voiceSeen time.Time
}

func NewCallDetector(own uint32) *CallDetector {
	return &CallDetector{own: own, tracks: map[uint32]*voiceTrack{}}
}

func (d *CallDetector) Observe(at time.Time, sessions []AudioSession) {
	d.mu.Lock()
	defer d.mu.Unlock()
	peaks := map[uint32]float32{}
	apps := map[uint32]string{}
	for _, s := range sessions {
		if s.PID == 0 || s.PID == d.own || !s.Active || IsOwnApp(s.App) {
			continue
		}
		if s.Capture {
			if !micIgnored[s.App] {
				d.micApp, d.micSeen = s.App, at
			}
			continue
		}
		if !callApps[s.App] {
			continue
		}
		if p, ok := peaks[s.PID]; !ok || s.Peak > p {
			peaks[s.PID] = s.Peak
		}
		apps[s.PID] = s.App
	}
	for pid, peak := range peaks {
		tr := d.tracks[pid]
		if tr == nil {
			tr = &voiceTrack{}
			d.tracks[pid] = tr
		}
		tr.app = apps[pid]
		tr.add(at, peak)
		if speechLike(tr.frames) {
			d.voiceApp, d.voiceSeen = tr.app, at
		}
	}
	for pid, tr := range d.tracks {
		if at.Sub(tr.last) > voiceWindow {
			delete(d.tracks, pid)
		}
	}
}

func (tr *voiceTrack) add(at time.Time, peak float32) {
	tr.frames = append(tr.frames, voiceFrame{at: at, peak: peak})
	tr.last = at
	drop := 0
	for drop < len(tr.frames) && at.Sub(tr.frames[drop].at) > voiceWindow {
		drop++
	}
	if drop > 0 {
		tr.frames = append(tr.frames[:0], tr.frames[drop:]...)
	}
}

func (d *CallDetector) State(now time.Time) (string, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	seen := d.micSeen
	if d.voiceSeen.After(seen) {
		seen = d.voiceSeen
	}
	switch {
	case !d.micSeen.IsZero() && now.Sub(d.micSeen) < micHold:
		return d.micApp, seen
	case !d.voiceSeen.IsZero() && now.Sub(d.voiceSeen) < voiceHold:
		return d.voiceApp, seen
	}
	return "", seen
}

func speechLike(frames []voiceFrame) bool {
	n := len(frames)
	if n < 2 || frames[n-1].at.Sub(frames[0].at) < voiceMinSpan {
		return false
	}
	sorted := make([]float64, n)
	for i, f := range frames {
		sorted[i] = float64(f.peak)
	}
	sort.Float64s(sorted)
	ref := sorted[n*9/10]
	if ref < voiceFloor {
		return false
	}
	quiet := max(ref*voiceQuietRatio, voiceFloor/2)
	loud := ref * voiceLoudRatio
	loudCount, quietCount, pauses := 0, 0, 0
	inPause := false
	var soundAt time.Time
	for _, f := range frames {
		p := float64(f.peak)
		if p < quiet {
			quietCount++
			inPause = !soundAt.IsZero()
			continue
		}
		if p >= loud {
			loudCount++
		}
		if inPause && f.at.Sub(soundAt) >= voiceMinPause {
			pauses++
		}
		inPause, soundAt = false, f.at
	}
	quietShare := float64(quietCount) / float64(n)
	loudShare := float64(loudCount) / float64(n)
	return pauses >= voicePauses && quietShare >= voiceQuietShare && quietShare <= voiceQuietMax && loudShare >= voiceLoudShare
}
