package activity

import (
	"testing"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestCleanTitleDropsBrowserAndSiteSuffixes(t *testing.T) {
	cases := map[string]string{
		"Реабилитация после травмы плеча - YouTube - Google Chrome":          "Реабилитация после травмы плеча",
		"How I structure Go services | by Someone | Medium - Microsoft Edge": "How I structure Go services | by Someone | Medium",
		"Title and 5 more pages - Personal - Microsoft Edge":                 "Title and 5 more pages",
		"a.go - pomodoro - Visual Studio Code":                               "a.go - pomodoro",
		"(3) Telegram":                                                       "",
		"Google Chrome":                                                      "",
	}
	for in, want := range cases {
		if got := cleanTitle(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestRuleDetailNamesWhatIsGoingOn(t *testing.T) {
	nodes := Flatten(liveTree())
	cases := []struct {
		app, title, want string
	}{
		{"chrome", "Top 10 funny fails - YouTube - Google Chrome", "Просмотр на YouTube: Top 10 funny fails"},
		{"chrome", "Golang lecture: channels explained - YouTube - Google Chrome", "Просмотр на YouTube полезного видео: Golang lecture: channels explained"},
		{"outlook", "Входящие - pavel@example.com - Outlook", "Почта: Входящие - pavel@example.com - Outlook"},
		{"telegram", "Telegram", "Переписка"},
		{"msrdc", "Desktop (Personal)", "Работа на удалённом рабочем столе"},
		{"code", "a.go - pomodoro - Visual Studio Code", "Работа с ИИ-агентом над проектом: a.go - pomodoro"},
	}
	for _, c := range cases {
		w := Window{App: c.app, Title: c.title}
		if c.app == "code" {
			w.AIAgent = "claude"
		}
		got := Rules{}.Classify(Input{Window: w, Nodes: nodes}).Detail
		if got != c.want {
			t.Errorf("%s %q: got %q want %q", c.app, c.title, got, c.want)
		}
	}
}

func TestPlannedOnlyWithANode(t *testing.T) {
	nodes := Flatten(liveTree())
	planned := Verdict{Kind: models.ActivityUseful, NodeID: "topic-typing", Detector: DetectorRules}
	planned.resolve(nodes)
	if planned.Kind != models.ActivityUseful || planned.Topic != "Слепая печать" || planned.Binding() == nil {
		t.Fatalf("a node makes planned work: %+v", planned)
	}
	unplanned := Verdict{Kind: models.ActivityUseful, NewActivity: "Почта", Detector: DetectorRules}
	unplanned.resolve(nodes)
	if unplanned.Kind != models.ActivityUnplanned || unplanned.Activity != "Почта" || unplanned.Binding() != nil {
		t.Fatalf("useful work without a node is unplanned: %+v", unplanned)
	}
	noTree := Verdict{Kind: models.ActivityUseful, NewActivity: "Почта", Detector: DetectorRules}
	noTree.resolve(nil)
	if noTree.Kind != models.ActivityUseful {
		t.Fatalf("without a task tree there is no plan to compare with: %+v", noTree)
	}
}

func TestAgentAnswerCarriesTopicAndDetail(t *testing.T) {
	v, err := parseAnswer(`{"useful":true,"category":"popular_science","node_id":"","new_activity":"Научпоп","topic":"Спортивная медицина / Реабилитация плеча","detail":"Просмотр на YouTube полезного видео: Плечо"}`)
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != models.ActivityUseful || v.Topic != "Спортивная медицина / Реабилитация плеча" || v.Detail != "Просмотр на YouTube полезного видео: Плечо" || v.Category != CategoryScience {
		t.Fatalf("%+v", v)
	}
}

func TestReportSplitsUnplannedAndTopics(t *testing.T) {
	from, to := timelineDay()
	planned := localSegment("2026-12-10 09:00:00", "2026-12-10 09:30:00", models.ActivityUseful, "Слепая печать")
	planned.Topic = "Слепая печать"
	science := localSegment("2026-12-10 10:00:00", "2026-12-10 10:20:00", models.ActivityUnplanned, "Научпоп")
	science.Category, science.Topic = CategoryScience, "Спортивная медицина / Реабилитация плеча"
	mail := localSegment("2026-12-10 11:00:00", "2026-12-10 11:05:00", models.ActivityUnplanned, "Почта")
	mail.Category = CategoryMail
	r := BuildReport("2026-12-10", from, to, []models.ActivitySegment{planned, science, mail})
	if r.Totals.Useful != 1800 || r.Totals.Unplanned != 1500 || r.Totals.Rest != 0 {
		t.Fatalf("totals %+v", r.Totals)
	}
	if len(r.Topics) != 2 || r.Topics[0].Topic != "Слепая печать" || r.Topics[1].Topic != science.Topic || r.Topics[1].Seconds != 1200 || r.Topics[1].Kind != models.ActivityUnplanned {
		t.Fatalf("topics %+v", r.Topics)
	}
}
