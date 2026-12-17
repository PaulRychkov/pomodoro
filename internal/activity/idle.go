package activity

import (
	"time"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

type Thresholds struct {
	Idle        time.Duration
	Media       time.Duration
	Present     time.Duration
	ScreenFresh time.Duration
}

func DefaultThresholds() Thresholds {
	return Thresholds{
		Idle:        30 * time.Second,
		Media:       10 * time.Minute,
		Present:     2 * time.Minute,
		ScreenFresh: 30 * time.Second,
	}
}

func (t Thresholds) For(v Verdict, screenChanging bool) time.Duration {
	if v.Media && screenChanging && v.Kind != models.ActivityRemote {
		return t.Media
	}
	return t.Idle
}

const (
	burstGap        = 8 * time.Second
	periodTolerance = 3 * time.Second
	minPeriod       = 20 * time.Second
	periodSamples   = 4
)

type InputFilter struct {
	raw       time.Time
	effective time.Time
	isolated  []time.Time
	period    time.Duration
}

func (f *InputFilter) Observe(rawLast time.Time) time.Time {
	if f.raw.IsZero() {
		f.raw = rawLast
		f.effective = rawLast
		return f.effective
	}
	if !rawLast.After(f.raw) {
		return f.effective
	}
	gap := rawLast.Sub(f.raw)
	f.raw = rawLast
	if gap <= burstGap {
		f.effective = rawLast
		return f.effective
	}
	f.isolated = append(f.isolated, rawLast)
	if len(f.isolated) > periodSamples {
		f.isolated = f.isolated[len(f.isolated)-periodSamples:]
	}
	if f.period > 0 && absDuration(gap-f.period) <= periodTolerance {
		return f.effective
	}
	if p := detectPeriod(f.isolated); p > 0 {
		f.period = p
		return f.effective
	}
	f.effective = rawLast
	return f.effective
}

func (f *InputFilter) Period() time.Duration {
	return f.period
}

func detectPeriod(events []time.Time) time.Duration {
	return regular(events, periodSamples, periodTolerance)
}

func regular(events []time.Time, samples int, tolerance time.Duration) time.Duration {
	if len(events) < samples {
		return 0
	}
	mean := events[len(events)-1].Sub(events[0]) / time.Duration(len(events)-1)
	if mean < minPeriod {
		return 0
	}
	for i := 1; i < len(events); i++ {
		if absDuration(events[i].Sub(events[i-1])-mean) > tolerance {
			return 0
		}
	}
	return mean
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

type ScreenWatch struct {
	prev       []byte
	lastChange time.Time
}

const (
	pixelDelta    = 12
	changedPixels = 0.003
)

func (w *ScreenWatch) Observe(thumb []byte, now time.Time) bool {
	if len(thumb) == 0 {
		return false
	}
	changed := len(w.prev) == len(thumb) && thumbChanged(w.prev, thumb)
	if changed {
		w.lastChange = now
	}
	w.prev = thumb
	return changed
}

func (w *ScreenWatch) Reset() {
	w.prev = nil
	w.lastChange = time.Time{}
}

func (w *ScreenWatch) Changing(now time.Time, fresh time.Duration) bool {
	return !w.lastChange.IsZero() && now.Sub(w.lastChange) <= fresh
}

func thumbChanged(a, b []byte) bool {
	changed := 0
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		if d >= pixelDelta {
			changed++
		}
	}
	return float64(changed) >= changedPixels*float64(len(a))
}
