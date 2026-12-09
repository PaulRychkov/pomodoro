package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBrowserHistoryIsOnWhenTheFlagIsMissing(t *testing.T) {
	var fromOldJSON ActivityConfig
	if err := json.Unmarshal([]byte(`{"track":true,"auto_focus":false,"auto_break":true}`), &fromOldJSON); err != nil {
		t.Fatal(err)
	}
	if !fromOldJSON.BrowserHistory || !fromOldJSON.Track || !fromOldJSON.AutoBreak || fromOldJSON.AutoFocus {
		t.Fatalf("old json without browser_history: %+v", fromOldJSON)
	}

	var switchedOff ActivityConfig
	if err := json.Unmarshal([]byte(`{"browser_history":false}`), &switchedOff); err != nil || switchedOff.BrowserHistory {
		t.Fatalf("explicit false must stay false: %+v %v", switchedOff, err)
	}

	var settings Settings
	if err := json.Unmarshal([]byte(`{"focus_duration_seconds":1500,"activity":{"track":false}}`), &settings); err != nil || !settings.Activity.BrowserHistory {
		t.Fatalf("settings body without the flag: %+v %v", settings.Activity, err)
	}

	for _, stored := range []any{nil, "{}", []byte(`{"track":true}`), `{"track":false,"auto_focus":false,"auto_break":false}`} {
		var scanned ActivityConfig
		if err := scanned.Scan(stored); err != nil || !scanned.BrowserHistory {
			t.Fatalf("stored %v must read as browser_history=true: %+v %v", stored, scanned, err)
		}
	}
	var scannedOff ActivityConfig
	if err := scannedOff.Scan(`{"browser_history":false}`); err != nil || scannedOff.BrowserHistory {
		t.Fatalf("stored false must stay false: %+v %v", scannedOff, err)
	}

	if !DefaultSettings().Activity.BrowserHistory || !DefaultActivityConfig().BrowserHistory {
		t.Fatal("default settings must collect browser history")
	}
	value, err := DefaultActivityConfig().Value()
	if err != nil || !strings.Contains(value.(string), `"browser_history":true`) {
		t.Fatalf("stored value must carry the flag: %v %v", value, err)
	}
}
