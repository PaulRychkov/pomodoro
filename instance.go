package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	stoppedMark = "stopped"
	leftMark    = "left"
)

func instanceID(port int) string {
	return fmt.Sprintf("activization-pomodoro-%d", port)
}

func (l launchArgs) redundant(running, stopped bool) bool {
	switch {
	case l.exit:
		return !running
	case l.keepAlive:
		return running || stopped
	case l.login:
		return stopped
	default:
		return false
	}
}

func (l launchArgs) byUser() bool {
	return !l.exit && !l.keepAlive && !l.login && l.afterPID == 0
}

func (l launchArgs) quiet() bool {
	return l.keepAlive || l.afterPID > 0
}

func appDataFile(name string) string {
	prefs := windowPrefsPath()
	if prefs == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(prefs), name)
}

func stoppedByUser() bool {
	path := appDataFile(stoppedMark)
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func markStopped(stopped bool) error {
	path := appDataFile(stoppedMark)
	if path == "" {
		return nil
	}
	if !stopped {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove the stopped mark: %w", err)
		}
		return nil
	}
	return writeMark(path, "")
}

func writeMark(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("directory of the mark %s: %w", filepath.Base(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write the mark: %w", err)
	}
	return nil
}

func markLeft(at time.Time) error {
	path := appDataFile(leftMark)
	if path == "" {
		return nil
	}
	return writeMark(path, at.UTC().Format(time.RFC3339Nano))
}

func takeLeft() time.Time {
	path := appDataFile(leftMark)
	if path == "" {
		return time.Time{}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	_ = os.Remove(path)
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(raw)))
	if err != nil || at.After(time.Now()) {
		return time.Time{}
	}
	return at
}
