package activity

import (
	"math"
	"testing"
	"time"
)

const frameStep = 40 * time.Millisecond

var callT0 = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

func envelope(pattern []float32, d time.Duration) []float32 {
	n := int(d / frameStep)
	out := make([]float32, n)
	for i := range out {
		out[i] = pattern[i%len(pattern)]
	}
	return out
}

func repeat(level float32, frames int) []float32 {
	out := make([]float32, frames)
	for i := range out {
		out[i] = level
	}
	return out
}

func joined(parts ...[]float32) []float32 {
	var out []float32
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func speechPattern(scale float32) []float32 {
	return joined(repeat(0.5*scale, 8), repeat(0.3*scale, 3), repeat(0.05*scale, 2), repeat(0.45*scale, 6), repeat(0.003*scale, 10))
}

func musicPattern() []float32 {
	out := make([]float32, 50)
	for i := range out {
		out[i] = float32(0.55 + 0.15*math.Sin(float64(i)/3))
		if i%12 == 0 {
			out[i] = 0.3
		}
	}
	return out
}

func framesOf(levels []float32) []voiceFrame {
	out := make([]voiceFrame, len(levels))
	for i, l := range levels {
		out[i] = voiceFrame{at: callT0.Add(time.Duration(i) * frameStep), peak: l}
	}
	return out
}

func TestSpeechIsToldFromMusicAndSilence(t *testing.T) {
	cases := []struct {
		name   string
		levels []float32
		want   bool
	}{
		{"speech", envelope(speechPattern(1), voiceWindow), true},
		{"quiet speech", envelope(speechPattern(0.05), voiceWindow), true},
		{"music", envelope(musicPattern(), voiceWindow), false},
		{"pumping beat", envelope(joined(repeat(0.8, 10), repeat(0.25, 2)), voiceWindow), false},
		{"silence", envelope([]float32{0}, voiceWindow), false},
		{"hiss", envelope([]float32{0.004, 0.006}, voiceWindow), false},
		{"ringtone", envelope(joined(repeat(0.6, 25), repeat(0, 50)), voiceWindow), false},
		{"too short", envelope(speechPattern(1), 2*time.Second), false},
	}
	for _, c := range cases {
		if got := speechLike(framesOf(c.levels)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func feed(d *CallDetector, from time.Time, levels []float32, session AudioSession) time.Time {
	at := from
	for _, l := range levels {
		s := session
		s.Peak = l
		d.Observe(at, []AudioSession{s})
		at = at.Add(frameStep)
	}
	return at
}

func TestMicrophoneInUseIsACall(t *testing.T) {
	d := NewCallDetector(7)
	end := feed(d, callT0, repeat(0, 10), AudioSession{PID: 50, App: "chrome", Capture: true, Active: true})
	app, seen := d.State(end)
	if app != "chrome" || !seen.Equal(end.Add(-frameStep)) {
		t.Fatalf("an open microphone is a call: %q %v", app, seen)
	}
	later := end.Add(micHold)
	if app, seen := d.State(later); app != "" || !seen.Equal(end.Add(-frameStep)) {
		t.Fatalf("the call ends after the hold and keeps its last moment: %q %v", app, seen)
	}
}

func TestMicrophoneOfIgnoredOrOwnOrIdleSessionsIsNoCall(t *testing.T) {
	d := NewCallDetector(7)
	for _, s := range []AudioSession{
		{PID: 7, App: "someapp", Capture: true, Active: true},
		{PID: 8, App: "pomodoro", Capture: true, Active: true},
		{PID: 9, App: "voicemeeter8x64", Capture: true, Active: true},
		{PID: 10, App: "chrome", Capture: true, Active: false},
	} {
		feed(d, callT0, repeat(0.5, 5), s)
	}
	if app, seen := d.State(callT0.Add(time.Second)); app != "" || !seen.IsZero() {
		t.Fatalf("no call expected: %q %v", app, seen)
	}
}

func TestSpeechFromRemoteDesktopIsACallButMusicIsNot(t *testing.T) {
	d := NewCallDetector(7)
	end := feed(d, callT0, envelope(musicPattern(), 20*time.Second), AudioSession{PID: 60, App: "msrdc", Active: true})
	if app, _ := d.State(end); app != "" {
		t.Fatalf("music on the remote desktop is no call: %q", app)
	}
	end = feed(d, end, envelope(speechPattern(1), 10*time.Second), AudioSession{PID: 60, App: "msrdc", Active: true})
	if app, _ := d.State(end); app != "msrdc" {
		t.Fatalf("speech on the remote desktop is a call: %q", app)
	}
	end = feed(d, end, repeat(0, int(time.Minute/frameStep)), AudioSession{PID: 60, App: "msrdc", Active: true})
	if app, _ := d.State(end); app != "msrdc" {
		t.Fatalf("a short silence keeps the call: %q", app)
	}
	if app, _ := d.State(end.Add(voiceHold)); app != "" {
		t.Fatalf("a long silence ends the call: %q", app)
	}
}

func TestSpeechFromABrowserTabIsNoCall(t *testing.T) {
	d := NewCallDetector(7)
	end := feed(d, callT0, envelope(speechPattern(1), 10*time.Second), AudioSession{PID: 61, App: "chrome", Active: true})
	if app, _ := d.State(end); app != "" {
		t.Fatalf("a talking video is no call without a microphone: %q", app)
	}
}

func TestCallPresence(t *testing.T) {
	input := callT0
	now := callT0.Add(5 * time.Minute)
	if got := withCall(input, Sample{Call: "msrdc"}, now); !got.Equal(now) {
		t.Fatalf("an active call is presence now: %v", got)
	}
	seen := callT0.Add(3 * time.Minute)
	if got := withCall(input, Sample{CallSeen: seen}, now); !got.Equal(seen) {
		t.Fatalf("a finished call is presence until its last moment: %v", got)
	}
	if got := withCall(now, Sample{CallSeen: seen}, now); !got.Equal(now) {
		t.Fatalf("newer input wins: %v", got)
	}
}
