package widget

import (
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/plan"
)

func TestUsefulPartsFoldTheTail(t *testing.T) {
	list := []activity.ActivityTotal{
		{Activity: "А", Kind: "useful", Seconds: 600}, {Activity: "Б", Kind: "remote", Seconds: 900}, {Activity: "А", Kind: "useful", Seconds: 400},
		{Activity: "Игры", Kind: "rest", Seconds: 5000}, {Activity: "", Kind: "useful", Seconds: 30}, {Activity: "В", Kind: "useful", Seconds: 10},
	}
	b := UsefulParts(list, 3)
	if b.Total != 1940 || len(b.Parts) != 3 {
		t.Fatalf("%+v", b)
	}
	if b.Parts[0].Name != "А" || b.Parts[0].Seconds != 1000 || b.Parts[1].Name != "Б" || b.Parts[2].Name != "Другое (2)" || b.Parts[2].Seconds != 40 {
		t.Fatalf("%+v", b.Parts)
	}
	if b.Parts[0].Shade != usefulShades[0] || b.Parts[2].Shade != otherShade {
		t.Fatalf("shades %+v", b.Parts)
	}
}

func TestLiveSecondsJoinTheCurrentActivity(t *testing.T) {
	list := []activity.ActivityTotal{{Activity: "А", Kind: "useful", Seconds: 100}}
	live := activity.Status{Tracking: true, Kind: "useful", Activity: "А"}
	if got := WithLive(list, live, 12*time.Second); got[0].Seconds != 112 || list[0].Seconds != 100 {
		t.Fatalf("%+v %+v", got, list)
	}
	live.Activity = "Б"
	if got := WithLive(list, live, 5*time.Minute); len(got) != 2 || got[1].Seconds != maxLiveSeconds {
		t.Fatalf("%+v", got)
	}
	live.Kind = "rest"
	if got := WithLive(list, live, time.Minute); len(got) != 1 || got[0].Seconds != 100 {
		t.Fatalf("%+v", got)
	}
}

func TestSpentSectorsFillThePassedPartFromTheEnd(t *testing.T) {
	parts := []Part{{Name: "А", Seconds: 300}, {Name: "Б", Seconds: 150}}
	s := SpentSectors(parts, 1500, 0.6)
	if len(s) != 2 || s[0].To != 1 || s[0].From < 0.799 || s[0].From > 0.801 || s[1].To != s[0].From || s[1].From < 0.699 || s[1].From > 0.701 {
		t.Fatalf("%+v", s)
	}
	squeezed := SpentSectors(parts, 1500, 0.9)
	if len(squeezed) != 2 || squeezed[1].From < 0.8999 {
		t.Fatalf("activities run over the time left: %+v", squeezed)
	}
	if SpentSectors(parts, 0, 0.5) != nil || SpentSectors(nil, 1500, 0.5) != nil || SpentSectors(parts, 1500, 1) != nil {
		t.Fatal("sectors out of nothing")
	}
}

func TestWordsOfTime(t *testing.T) {
	for seconds, want := range map[int]string{0: "0 мин", 20: "<1 мин", 89: "1 мин", 3540: "59 мин", 3600: "1 ч", 4500: "1 ч 15 мин"} {
		if got := Spent(seconds); got != want {
			t.Fatalf("%d: %q, want %q", seconds, got, want)
		}
	}
	if Countdown(1500) != "25:00" || Countdown(-4) != "0:00" || Countdown(5999) != "99:59" {
		t.Fatal("countdown")
	}
	if Elapsed(75*time.Second) != "1:15" || Elapsed(3723*time.Second) != "1:02:03" || Elapsed(-time.Second) != "0:00" {
		t.Fatal("elapsed")
	}
}

func TestAdviceLineSaysOnlyWhatHelps(t *testing.T) {
	a := &plan.Advice{Title: "Английский", Next: "Работа"}
	if got := AdviceLine(a, engine.PhaseFocus); got != "По плану сейчас: Английский" {
		t.Fatal(got)
	}
	a.Matches = true
	if got := AdviceLine(a, engine.PhaseFocus); got != "По плану · дальше: Работа" {
		t.Fatal(got)
	}
	if got := AdviceLine(a, engine.PhaseShortBreak); got != "После перерыва: Английский" {
		t.Fatal(got)
	}
	if AdviceLine(nil, engine.PhaseFocus) != "" || AdviceLine(&plan.Advice{}, engine.PhaseIdle) != "По плану сейчас: свободный помидор" {
		t.Fatal("empty advice")
	}
}
