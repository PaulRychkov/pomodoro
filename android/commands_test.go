package android_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return string(raw)
}

func TestNotificationCommandsCallRoutesThatExist(t *testing.T) {
	commands := read(t, "app/src/main/java/dev/rychkov/pomodoro/TimerCommand.kt")
	routes := read(t, "../internal/handler/rpc.go")
	paths := regexp.MustCompile(`(?:send\(|Core\.RPC \+ )"([a-z-]+)"`).FindAllStringSubmatch(commands, -1)
	if len(paths) < 8 {
		t.Fatalf("found only %d calls in the notification commands", len(paths))
	}
	for _, path := range paths {
		method := "POST"
		if path[1] == "day-plan" {
			method = "GET"
		}
		if !strings.Contains(routes, "rpc."+method+`("/`+path[1]+`"`) {
			t.Errorf("no route %s /%s for a notification button", method, path[1])
		}
	}
}

func TestNotificationCommandsHaveTitles(t *testing.T) {
	commands := read(t, "app/src/main/java/dev/rychkov/pomodoro/TimerCommand.kt")
	strs := read(t, "app/src/main/res/values/strings.xml")
	for _, name := range regexp.MustCompile(`R\.string\.(\w+)`).FindAllStringSubmatch(commands, -1) {
		if !strings.Contains(strs, `name="`+name[1]+`"`) {
			t.Errorf("no title %s", name[1])
		}
	}
}
