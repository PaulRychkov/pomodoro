package mobile

import (
	"testing"
	"time"

	"github.com/PaulRychkov/pomodoro/internal/days"
)

func TestThePhoneTimeZoneReachesTheCore(t *testing.T) {
	kept := time.Local
	defer func() { time.Local = kept }()
	at := time.Date(2026, 12, 23, 20, 30, 0, 0, time.UTC)
	for _, tt := range []struct {
		name   string
		offset int64
		day    string
		minute int
	}{
		{"Asia/Qyzylorda", 5 * 3600, "2026-12-24", 90},
		{"No/Such_Zone", 5 * 3600, "2026-12-24", 90},
		{"UTC", 0, "2026-12-23", 1230},
	} {
		t.Run(tt.name, func(t *testing.T) {
			SetTimeZone(tt.name, tt.offset)
			day := days.Midnight{}.Of(at)
			if local := at.Local(); day.Key != tt.day || local.Hour()*60+local.Minute() != tt.minute {
				t.Errorf("day %s at %s, want %s and minute %d", day.Key, local.Format("15:04"), tt.day, tt.minute)
			}
		})
	}
}

func TestTheTimeZoneStaysWhileTheCoreRuns(t *testing.T) {
	kept := time.Local
	defer func() { time.Local = kept }()
	SetTimeZone("Asia/Qyzylorda", 5*3600)
	if msg := Start(t.TempDir(), "", "", ""); msg != "" {
		t.Fatal(msg)
	}
	getState(t)
	SetTimeZone("UTC", 0)
	if name := time.Local.String(); name != "Asia/Qyzylorda" {
		t.Errorf("zone %s changed under the running core", name)
	}
	Stop()
	SetTimeZone("UTC", 0)
	if name := time.Local.String(); name != "UTC" {
		t.Errorf("zone %s after the core stopped, want UTC", name)
	}
}
