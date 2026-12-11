package activity

import (
	"sync"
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

const (
	humanBurstWindow = 4 * time.Second
	humanBurstInputs = 3
)

type HumanInput struct {
	mu     sync.Mutex
	raw    time.Time
	recent []time.Time
	human  time.Time
}

func (h *HumanInput) Observe(raw time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.raw.IsZero() {
		h.raw, h.human = raw, raw
		return
	}
	if !raw.After(h.raw) {
		return
	}
	h.raw = raw
	h.recent = append(h.recent, raw)
	drop := 0
	for drop < len(h.recent) && raw.Sub(h.recent[drop]) > humanBurstWindow {
		drop++
	}
	h.recent = h.recent[drop:]
	if len(h.recent) >= humanBurstInputs {
		h.human = raw
	}
}

func (h *HumanInput) Last() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.human
}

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
	if len(events) < periodSamples {
		return 0
	}
	var total time.Duration
	for i := 1; i < len(events); i++ {
		total += events[i].Sub(events[i-1])
	}
	mean := total / time.Duration(len(events)-1)
	if mean < minPeriod {
		return 0
	}
	for i := 1; i < len(events); i++ {
		if absDuration(events[i].Sub(events[i-1])-mean) > periodTolerance {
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
