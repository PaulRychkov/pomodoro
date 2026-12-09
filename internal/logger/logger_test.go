package logger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestDailyFileSwitchesAtMidnightAndKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	day := time.Date(2026, 12, 1, 23, 59, 0, 0, time.Local)
	clock := func() time.Time { return day }
	f, err := NewDailyFile(dir, "pomodoro", 3, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	write := func(s string) {
		if _, err := f.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	write("first\n")
	day = day.Add(30 * time.Second)
	write("second\n")
	data, err := os.ReadFile(filepath.Join(dir, "pomodoro-20261201.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first\nsecond\n" {
		t.Fatalf("same day appends to one file, got %q", data)
	}
	for i := 0; i < 5; i++ {
		day = day.Add(24 * time.Hour)
		write("line\n")
	}
	files, err := filepath.Glob(filepath.Join(dir, "pomodoro-*.log"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("keeps 3 newest daily files, got %v", files)
	}
	for _, name := range []string{"20261201", "20261202", "20261203"} {
		if _, err := os.Stat(filepath.Join(dir, "pomodoro-"+name+".log")); !os.IsNotExist(err) {
			t.Fatalf("old file %s must be removed", name)
		}
	}
}

func TestLoggerWritesJSONLinesToTheFile(t *testing.T) {
	dir := t.TempDir()
	log, closeFile, err := NewWithFile("info", dir, "pomodoro")
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hello", zap.String("k", "v"))
	log.Debug("hidden")
	_ = log.Sync()
	closeFile()
	files, _ := filepath.Glob(filepath.Join(dir, "pomodoro-*.log"))
	if len(files) != 1 {
		t.Fatalf("one log file expected, got %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `"message":"hello"`) || !strings.Contains(text, `"k":"v"`) || strings.Contains(text, "hidden") {
		t.Fatalf("unexpected log content: %s", text)
	}
}
