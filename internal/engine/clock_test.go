package engine

import "testing"

func TestSystemClockKeepsCountingWhileThePhoneSleeps(t *testing.T) {
	now := SystemClock().Now()
	if now != now.Round(0) {
		t.Fatal("a monotonic reading stops during sleep, the pomodoro would fall behind the wall clock")
	}
}
