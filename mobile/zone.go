package mobile

import "time"

func SetTimeZone(name string, offsetSeconds int64) {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		return
	}
	time.Local = zoneOf(name, offsetSeconds)
}

func zoneOf(name string, offsetSeconds int64) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone(name, int(offsetSeconds))
	}
	if _, offset := time.Now().In(loc).Zone(); int64(offset) != offsetSeconds {
		return time.FixedZone(name, int(offsetSeconds))
	}
	return loc
}
