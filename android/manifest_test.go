package android_test

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

func TestScreenSurvivesConfigurationChanges(t *testing.T) {
	raw, err := os.ReadFile("app/src/main/AndroidManifest.xml")
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	var manifest struct {
		Activities []struct {
			Name    string `xml:"name,attr"`
			Changes string `xml:"configChanges,attr"`
		} `xml:"application>activity"`
	}
	if err := xml.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("manifest xml: %v", err)
	}
	for _, activity := range manifest.Activities {
		if activity.Name != ".MainActivity" {
			continue
		}
		handled := map[string]bool{}
		for _, change := range strings.Split(activity.Changes, "|") {
			handled[change] = true
		}
		for _, change := range []string{"orientation", "screenSize", "screenLayout", "smallestScreenSize", "keyboardHidden", "uiMode", "fontScale"} {
			if !handled[change] {
				t.Errorf("a %s change recreates the screen and loses what the person was typing", change)
			}
		}
		return
	}
	t.Fatal("MainActivity is not in the manifest")
}

func TestARefusedForegroundStartDoesNotCrashAndWakesAgain(t *testing.T) {
	service := read(t, "app/src/main/java/dev/rychkov/pomodoro/TimerService.kt")
	keeper := read(t, "app/src/main/java/dev/rychkov/pomodoro/Keeper.kt")
	if strings.Contains(service, " startForeground(") || strings.Contains(service, "\tstartForeground(") {
		t.Error("the service calls startForeground directly, a refusal by the system kills the process")
	}
	if !strings.Contains(service, "Keeper.foreground(this, NOTIF_ID,") {
		t.Error("the service does not go through the guarded foreground start")
	}
	if !strings.Contains(keeper, "runCatching { service.startForeground(id, notification) }") {
		t.Error("the foreground start is not guarded")
	}
	if !strings.Contains(keeper, "setExactAndAllowWhileIdle(") || !strings.Contains(keeper, "wakeIn(service,") {
		t.Error("after a refusal nothing wakes the service with an alarm that may start it again")
	}
	manifest := read(t, "app/src/main/AndroidManifest.xml")
	if !strings.Contains(manifest, "android.permission.USE_EXACT_ALARM") {
		t.Error("without USE_EXACT_ALARM the wake alarm has no right to start the service")
	}
}
